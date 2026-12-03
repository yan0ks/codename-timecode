package annotations

import (
	"errors"
	"net/http"
	"strings"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
	"github.com/yan0ks/codename-timecode/internal/webapi"
)

type accountHandler func(http.ResponseWriter, *http.Request, auth.Principal)

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	personal := func(next accountHandler) http.HandlerFunc {
		return requireAccount(auth.IsPersonal, errPersonalRequired, next)
	}
	ownedBookmark := func(next accountHandler) http.HandlerFunc {
		return personal(requireID(errBookmarkNotFound, next))
	}
	editor := func(next accountHandler) http.HandlerFunc {
		return requireAccount(func(user auth.Principal) bool { return user.Role == auth.RoleEditor }, errEditorRequired, next)
	}

	mux.HandleFunc("GET /videos/{id}/bookmarks", personal(s.listBookmarks))
	mux.HandleFunc("POST /videos/{id}/bookmarks", personal(s.createBookmark))
	mux.HandleFunc("PUT /bookmarks/{id}", ownedBookmark(s.updateBookmark))
	mux.HandleFunc("DELETE /bookmarks/{id}", ownedBookmark(s.deleteBookmark))
	mux.HandleFunc("POST /bookmarks/{id}/share", ownedBookmark(s.shareBookmark))
	mux.HandleFunc("DELETE /bookmarks/{id}/share", ownedBookmark(s.revokeShare))
	mux.HandleFunc("GET /shared-bookmarks/{token}", s.sharedBookmark)
	mux.HandleFunc("POST /bookmarks/{id}/question", ownedBookmark(s.submitQuestion))
	mux.HandleFunc("DELETE /bookmarks/{id}/question", ownedBookmark(s.withdrawQuestion))
	mux.HandleFunc("GET /videos/{id}/bookmark-questions", editor(s.listQuestions))
	mux.HandleFunc("PUT /bookmark-questions/{id}/answer", editor(requireID(errQuestionNotFound, s.answerQuestion)))
}

func requireAccount(allowed func(auth.Principal) bool, denied error, next accountHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, signedIn := auth.CurrentUser(r.Context())
		switch {
		case !signedIn:
			writeError(w, r, errLoginRequired)
		case !allowed(user):
			writeError(w, r, denied)
		default:
			next(w, r, user)
		}
	}
}

func requireID(notFound error, next accountHandler) accountHandler {
	return func(w http.ResponseWriter, r *http.Request, user auth.Principal) {
		if !bookmarkIDPattern.MatchString(r.PathValue("id")) {
			writeError(w, r, notFound)
			return
		}
		next(w, r, user)
	}
}

func (s *Service) listBookmarks(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	video, err := s.catalog.Video(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, err := s.repo.bookmarks(r.Context(), video.ID, user.ID)
	writeResult(w, r, http.StatusOK, items, err)
}

func (s *Service) createBookmark(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	video, err := s.catalog.Video(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	item, ok := readSnapshot(w, r, video)
	if !ok {
		return
	}
	id, err := randomHex(16)
	if err != nil {
		writeError(w, r, err)
		return
	}
	err = s.repo.create(r.Context(), id, user.ID, item)
	writeResult(w, r, http.StatusCreated, Bookmark{ID: id, Snapshot: item}, err)
}

func (s *Service) updateBookmark(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	id := r.PathValue("id")
	bookmark, err := s.repo.bookmark(r.Context(), id, user.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	video, err := s.catalog.Video(r.Context(), bookmark.VideoID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	snapshot, ok := readSnapshot(w, r, video)
	if !ok {
		return
	}
	item, err := s.repo.update(r.Context(), id, user.ID, snapshot)
	writeResult(w, r, http.StatusOK, item, err)
}

func (s *Service) deleteBookmark(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	err := s.repo.remove(r.Context(), r.PathValue("id"), user.ID)
	writeResult(w, r, http.StatusNoContent, nil, err)
}

func (s *Service) shareBookmark(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	token, err := randomHex(32)
	if err != nil {
		writeError(w, r, err)
		return
	}
	err = s.repo.setShare(r.Context(), r.PathValue("id"), user.ID, shareKey(token))
	result := struct {
		URL string `json:"url"`
	}{URL: "/#bookmark=" + token}
	writeResult(w, r, http.StatusCreated, result, err)
}

func (s *Service) revokeShare(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	err := s.repo.setShare(r.Context(), r.PathValue("id"), user.ID, "")
	writeResult(w, r, http.StatusNoContent, nil, err)
}

func (s *Service) sharedBookmark(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !bookmarkTokenPattern.MatchString(token) {
		writeError(w, r, errSharedNotFound)
		return
	}
	item, err := s.repo.shared(r.Context(), shareKey(token))
	if err != nil {
		requestURL := *r.URL
		requestURL.Path = "/shared-bookmarks/{token}"
		requestURL.RawPath = ""
		safeRequest := *r
		safeRequest.URL = &requestURL
		writeError(w, &safeRequest, err)
		return
	}
	webapi.JSON(w, http.StatusOK, item)
}

func (s *Service) submitQuestion(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	id := r.PathValue("id")
	if _, err := s.repo.bookmark(r.Context(), id, user.ID); err != nil {
		writeError(w, r, err)
		return
	}
	text, ok := readText(w, r, 500, errInvalidQuestion)
	if !ok {
		return
	}
	item, err := s.repo.createQuestion(r.Context(), id, user.ID, text)
	writeResult(w, r, http.StatusCreated, item, err)
}

func (s *Service) withdrawQuestion(w http.ResponseWriter, r *http.Request, user auth.Principal) {
	err := s.repo.removeQuestion(r.Context(), r.PathValue("id"), user.ID)
	writeResult(w, r, http.StatusNoContent, nil, err)
}

func (s *Service) listQuestions(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	video, err := s.catalog.Video(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, err := s.repo.questions(r.Context(), video.ID)
	writeResult(w, r, http.StatusOK, items, err)
}

func (s *Service) answerQuestion(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	text, ok := readText(w, r, 1000, errInvalidAnswer)
	if !ok {
		return
	}
	item, err := s.repo.answer(r.Context(), r.PathValue("id"), text)
	writeResult(w, r, http.StatusOK, item, err)
}

func readSnapshot(w http.ResponseWriter, r *http.Request, video fragments.Video) (Snapshot, bool) {
	var input struct {
		StartSeconds *int   `json:"start_seconds"`
		EndSeconds   *int   `json:"end_seconds"`
		Title        string `json:"title"`
		Text         string `json:"text"`
	}
	if !webapi.Decode(w, r, &input) {
		return Snapshot{}, false
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Text = strings.TrimSpace(input.Text)
	switch {
	case input.StartSeconds == nil || input.EndSeconds == nil || *input.StartSeconds < 0 ||
		*input.StartSeconds >= *input.EndSeconds || *input.EndSeconds > video.DurationSeconds:
		writeError(w, r, errInvalidBounds)
	case !validText(input.Title, 1, 160):
		writeError(w, r, errInvalidTitle)
	case !validText(input.Text, 0, 1000):
		writeError(w, r, errInvalidNote)
	default:
		return Snapshot{
			timeRange: timeRange{VideoID: video.ID, StartSeconds: *input.StartSeconds, EndSeconds: *input.EndSeconds},
			Title:     input.Title,
			Text:      input.Text,
		}, true
	}
	return Snapshot{}, false
}

func readText(w http.ResponseWriter, r *http.Request, max int, invalid error) (string, bool) {
	var input struct {
		Text string `json:"text"`
	}
	if !webapi.Decode(w, r, &input) {
		return "", false
	}
	text := strings.TrimSpace(input.Text)
	if !validText(text, 1, max) {
		writeError(w, r, invalid)
		return "", false
	}
	return text, true
}

func writeResult(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	switch {
	case err != nil:
		writeError(w, r, err)
	case status == http.StatusNoContent:
		w.WriteHeader(status)
	default:
		webapi.JSON(w, status, body)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var client *annotationError
	switch {
	case errors.As(err, &client):
		webapi.Error(w, client.status, client.code, client.message)
	case errors.Is(err, fragments.ErrVideoNotFound):
		webapi.Error(w, http.StatusNotFound, "video_not_found", err.Error())
	default:
		webapi.InternalError(w, r, err)
	}
}
