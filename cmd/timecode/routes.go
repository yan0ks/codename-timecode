package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/yan0ks/codename-timecode/internal/annotations"
	"github.com/yan0ks/codename-timecode/internal/apidocs"
	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
	"github.com/yan0ks/codename-timecode/internal/playback"
	"github.com/yan0ks/codename-timecode/internal/site"
	"github.com/yan0ks/codename-timecode/internal/webapi"
)

const demoVideoID = "1"
const videoURL = "/videos/" + demoVideoID + "/media"
const maxUploadBytes = 100 << 20
const uploadTimeout = 3 * time.Minute

var errUploadBody = errors.New("read upload body")

func newDemoCatalog(path string) (*fragments.Catalog, error) {
	videos, seed := demoCatalogData()
	return fragments.OpenCatalog(videos, seed, path)
}

func newPostgresDemoCatalog(ctx context.Context, db *sql.DB, legacyPath string) (*fragments.Catalog, error) {
	videos, seed := demoCatalogData()
	return fragments.OpenPostgresCatalog(ctx, db, videos, seed, legacyPath)
}

func demoCatalogData() ([]fragments.Video, []fragments.Fragment) {
	video := fragments.Video{
		ID:              demoVideoID,
		Title:           "Атланты",
		URL:             videoURL,
		DurationSeconds: 60,
	}
	return []fragments.Video{video}, []fragments.Fragment{
		{
			ID:           "1",
			VideoID:      video.ID,
			StartSeconds: 0,
			EndSeconds:   10,
			Title:        "Начало ролика",
			Status:       fragments.StatusPublished,
		},
	}
}

func newMux(videoFile, videoDir string, catalog *fragments.Catalog, sessions *auth.Service, bookmarks *annotations.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	fragments.RegisterRoutes(mux, catalog)
	sessions.RegisterRoutes(mux)
	if bookmarks != nil {
		bookmarks.RegisterRoutes(mux)
	}
	site.RegisterRoutes(mux)
	apidocs.RegisterRoutes(mux)
	files := playback.VideoFileStore{VideoID: demoVideoID, Path: videoFile, Dir: videoDir}
	media := mediaHandler{playback: playback.New(catalog, files)}
	mux.HandleFunc("GET /videos/{id}/media", media.streamVideo)
	mux.HandleFunc("POST /videos", media.uploadVideo)
	routes := webapi.WithRoutingErrors(mux)
	privateRoutes := sessions.Middleware(routes)
	handler := webapi.WithRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bookmarks != nil && strings.HasPrefix(r.URL.Path, "/shared-bookmarks/") {
			lookup := *r
			lookup.Method = http.MethodGet
			_, pattern := mux.Handler(&lookup)
			if pattern == "GET /shared-bookmarks/{token}" {
				routes.ServeHTTP(w, r)
				return
			}
		}
		privateRoutes.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		timeout := 5 * time.Second
		if r.Method == http.MethodPost && r.URL.Path == "/videos" {
			timeout = uploadTimeout
			controller := http.NewResponseController(w)
			now := time.Now()
			controller.SetReadDeadline(now.Add(timeout))
			controller.SetWriteDeadline(now.Add(timeout + 5*time.Second))
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		handler.ServeHTTP(w, r.WithContext(ctx))
	})
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Write([]byte("ok\n"))
}

type mediaHandler struct {
	playback *playback.Playback
}

func (h mediaHandler) streamVideo(w http.ResponseWriter, r *http.Request) {
	media, err := h.playback.Open(r.Context(), r.PathValue("id"))
	if err != nil {
		switch {
		case errors.Is(err, fragments.ErrVideoNotFound):
			webapi.Error(w, http.StatusNotFound, "video_not_found", "Видео не найдено")
		case errors.Is(err, playback.ErrMediaNotFound):
			webapi.Error(w, http.StatusNotFound, "media_not_found", "Файл видео недоступен")
		default:
			webapi.InternalError(w, r, err)
		}
		return
	}
	defer media.Content.Close()

	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, media.Name, media.Modified, media.Content)
}

func (h mediaHandler) uploadVideo(w http.ResponseWriter, r *http.Request) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "video/mp4" {
		webapi.Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Ожидается Content-Type: video/mp4")
		return
	}
	if r.ContentLength > maxUploadBytes {
		webapi.Error(w, http.StatusRequestEntityTooLarge, "body_too_large", "Файл превышает 100 МиБ")
		return
	}
	user, _ := auth.CurrentUser(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	video, err := h.playback.Upload(r.Context(), user, r.URL.Query().Get("title"), uploadBodyReader{r.Body})
	var limit *http.MaxBytesError
	switch {
	case errors.Is(err, playback.ErrLoginRequired):
		webapi.Error(w, http.StatusUnauthorized, "login_required", err.Error())
	case errors.Is(err, playback.ErrEditorRequired):
		webapi.Error(w, http.StatusForbidden, "editor_required", err.Error())
	case errors.Is(err, playback.ErrVideoTitle):
		webapi.Error(w, http.StatusBadRequest, "invalid_title", err.Error())
	case errors.Is(err, playback.ErrInvalidMP4):
		webapi.Error(w, http.StatusBadRequest, "invalid_mp4", err.Error())
	case errors.As(err, &limit):
		webapi.Error(w, http.StatusRequestEntityTooLarge, "body_too_large", "Файл превышает 100 МиБ")
	case errors.Is(err, errUploadBody) && r.Context().Err() == nil &&
		!errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled):
		webapi.Error(w, http.StatusBadRequest, "invalid_upload_body", "Не удалось дочитать файл")
	case err != nil:
		webapi.InternalError(w, r, err)
	default:
		w.Header().Set("Location", "/videos/"+video.ID)
		webapi.JSON(w, http.StatusCreated, video)
	}
}

type uploadBodyReader struct{ io.Reader }

func (r uploadBodyReader) Read(buffer []byte) (int, error) {
	n, err := r.Reader.Read(buffer)
	if err == nil || err == io.EOF {
		return n, err
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return n, fmt.Errorf("%w: %w", context.DeadlineExceeded, err)
	}
	return n, fmt.Errorf("%w: %w", errUploadBody, err)
}
