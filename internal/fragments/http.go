package fragments

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/webapi"
)

type handler struct {
	catalog *Catalog
}

type fragmentInput struct {
	Start *int    `json:"start_seconds"`
	End   *int    `json:"end_seconds"`
	Title *string `json:"title"`
}

func RegisterRoutes(mux *http.ServeMux, catalog *Catalog) {
	h := handler{catalog: catalog}
	mux.HandleFunc("GET /videos", h.listVideos)
	mux.HandleFunc("GET /videos/{id}", h.getVideo)
	mux.HandleFunc("GET /videos/{id}/fragments", h.listFragments)
	mux.HandleFunc("POST /videos/{id}/fragments", h.submitFragment)
	mux.HandleFunc("GET /fragments/{id}", h.getFragment)
	mux.HandleFunc("PATCH /fragments/{id}/review", h.reviewFragment)
	mux.HandleFunc("PATCH /fragments/{id}", h.editFragment)
	mux.HandleFunc("DELETE /fragments/{id}", h.withdrawFragment)
}

func (h handler) listVideos(w http.ResponseWriter, r *http.Request) {
	videos, err := h.catalog.Videos(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	webapi.JSON(w, http.StatusOK, videos)
}

func (h handler) getVideo(w http.ResponseWriter, r *http.Request) {
	video, err := h.catalog.Video(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	webapi.JSON(w, http.StatusOK, video)
}

func (h handler) listFragments(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	items, err := h.catalog.List(r.Context(), r.PathValue("id"), r.URL.Query().Get("status"), user)
	if err != nil {
		writeError(w, r, err)
		return
	}
	for i := range items {
		items[i].AuthorID = ""
	}
	webapi.JSON(w, http.StatusOK, items)
}

func (h handler) submitFragment(w http.ResponseWriter, r *http.Request) {
	user, loggedIn := auth.CurrentUser(r.Context())
	if !loggedIn {
		writeError(w, r, errLoginRequired)
		return
	}
	var input fragmentInput
	if !webapi.Decode(w, r, &input) {
		return
	}
	if input.Start == nil || input.End == nil {
		writeError(w, r, errInvalidBounds)
		return
	}
	if input.Title == nil {
		writeError(w, r, errInvalidTitle)
		return
	}
	item, err := h.catalog.Submit(r.Context(), r.PathValue("id"), user, *input.Start, *input.End, *input.Title)
	if err != nil {
		writeError(w, r, err)
		return
	}
	item.AuthorID = ""
	w.Header().Set("Location", "/fragments/"+url.PathEscape(item.ID))
	webapi.JSON(w, http.StatusCreated, item)
}

func (h handler) getFragment(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	item, err := h.catalog.Fragment(r.Context(), r.PathValue("id"), user)
	if err != nil {
		writeError(w, r, err)
		return
	}
	item.AuthorID = ""
	webapi.JSON(w, http.StatusOK, item)
}

func (h handler) reviewFragment(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	if err := requireEditor(user); err != nil {
		writeError(w, r, err)
		return
	}
	var input struct {
		Decision string `json:"decision"`
	}
	if !webapi.Decode(w, r, &input) {
		return
	}
	item, err := h.catalog.Review(r.Context(), r.PathValue("id"), user, input.Decision)
	if err != nil {
		writeError(w, r, err)
		return
	}
	item.AuthorID = ""
	webapi.JSON(w, http.StatusOK, item)
}

func (h handler) editFragment(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	if err := requireEditor(user); err != nil {
		writeError(w, r, err)
		return
	}
	var input fragmentInput
	if !webapi.Decode(w, r, &input) {
		return
	}
	item, err := h.catalog.EditPublished(r.Context(), r.PathValue("id"), user, input.Start, input.End, input.Title)
	if err != nil {
		writeError(w, r, err)
		return
	}
	item.AuthorID = ""
	webapi.JSON(w, http.StatusOK, item)
}

func (h handler) withdrawFragment(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	if err := h.catalog.WithdrawPublished(r.Context(), r.PathValue("id"), user); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var status int
	var code string
	message := err.Error()
	switch {
	case errors.Is(err, errLoginRequired):
		status, code = http.StatusUnauthorized, "login_required"
	case errors.Is(err, errEditorRequired):
		status, code = http.StatusForbidden, "editor_required"
	case errors.Is(err, errFragmentForbidden):
		status, code = http.StatusForbidden, "fragment_forbidden"
	case errors.Is(err, ErrVideoNotFound):
		status, code = http.StatusNotFound, "video_not_found"
	case errors.Is(err, errFragmentNotFound):
		status, code = http.StatusNotFound, "fragment_not_found"
	case errors.Is(err, errInvalidStatus):
		status, code = http.StatusBadRequest, "invalid_status"
	case errors.Is(err, errInvalidBounds):
		status, code = http.StatusBadRequest, "invalid_bounds"
	case errors.Is(err, errInvalidTitle):
		status, code = http.StatusBadRequest, "invalid_title"
	case errors.Is(err, errInvalidDecision):
		status, code = http.StatusBadRequest, "invalid_decision"
	case errors.Is(err, errEmptyPatch):
		status, code = http.StatusBadRequest, "empty_patch"
	case errors.Is(err, errAlreadyReviewed):
		status, code = http.StatusConflict, "already_reviewed"
	case errors.Is(err, errNotPublished):
		status, code = http.StatusConflict, "not_published"
	case errors.Is(err, errOverlap):
		status, code = http.StatusConflict, "fragment_overlap"
	default:
		webapi.InternalError(w, r, err)
		return
	}
	webapi.Error(w, status, code, message)
}
