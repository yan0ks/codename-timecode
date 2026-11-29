package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/yan0ks/codename-timecode/internal/apidocs"
	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
	"github.com/yan0ks/codename-timecode/internal/playback"
	"github.com/yan0ks/codename-timecode/internal/site"
	"github.com/yan0ks/codename-timecode/internal/webapi"
)

const demoVideoID = "1"
const videoURL = "/videos/" + demoVideoID + "/media"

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

func newMux(videoFile string, catalog *fragments.Catalog, sessions *auth.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	fragments.RegisterRoutes(mux, catalog)
	sessions.RegisterRoutes(mux)
	site.RegisterRoutes(mux)
	apidocs.RegisterRoutes(mux)
	media := mediaHandler{playback: playback.New(catalog, playback.VideoFileStore{VideoID: demoVideoID, Path: videoFile})}
	mux.HandleFunc("GET "+videoURL, media.streamVideo)
	handler := webapi.WithRequestID(sessions.Middleware(webapi.WithRoutingErrors(mux)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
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
	media, err := h.playback.Open(r.Context(), demoVideoID)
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
