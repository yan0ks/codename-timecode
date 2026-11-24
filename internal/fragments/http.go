package fragments

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/webapi"
)

type handler struct {
	catalog *Catalog
}

type fragmentInput struct {
	Start *int   `json:"start_seconds"`
	End   *int   `json:"end_seconds"`
	Title string `json:"title"`
}

func RegisterRoutes(mux *http.ServeMux, catalog *Catalog) {
	h := handler{catalog: catalog}
	mux.HandleFunc("GET /videos/{id}", h.getVideo)
	mux.HandleFunc("GET /videos/{id}/fragments", h.listFragments)
	mux.HandleFunc("POST /videos/{id}/fragments", h.submitFragment)
	mux.HandleFunc("PATCH /fragments/{id}/review", h.reviewFragment)
	mux.HandleFunc("PATCH /fragments/{id}", h.editFragment)
	mux.HandleFunc("DELETE /fragments/{id}", h.withdrawFragment)
}

func (h handler) getVideo(w http.ResponseWriter, r *http.Request) {
	video, exists := h.catalog.Video(r.PathValue("id"))
	if !exists {
		writeError(w, errVideoNotFound)
		return
	}
	webapi.JSON(w, http.StatusOK, video)
}

func (h handler) listFragments(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	items, err := h.catalog.List(r.Context(), r.PathValue("id"), r.URL.Query().Get("status"), user)
	if err != nil {
		writeError(w, err)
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
		writeError(w, errLoginRequired)
		return
	}
	input, ok := readFragmentInput(w, r)
	if !ok {
		return
	}
	item, err := h.catalog.Submit(r.Context(), r.PathValue("id"), user, *input.Start, *input.End, input.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	item.AuthorID = ""
	webapi.JSON(w, http.StatusCreated, item)
}

func (h handler) reviewFragment(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	if err := requireEditor(user); err != nil {
		writeError(w, err)
		return
	}
	var input struct {
		Decision string `json:"decision"`
	}
	if err := webapi.Decode(w, r, &input); err != nil {
		webapi.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := h.catalog.Review(r.Context(), r.PathValue("id"), user, input.Decision)
	if err != nil {
		writeError(w, err)
		return
	}
	item.AuthorID = ""
	webapi.JSON(w, http.StatusOK, item)
}

func (h handler) editFragment(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	if err := requireEditor(user); err != nil {
		writeError(w, err)
		return
	}
	input, ok := readFragmentInput(w, r)
	if !ok {
		return
	}
	item, err := h.catalog.EditPublished(r.Context(), r.PathValue("id"), user, *input.Start, *input.End, input.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	item.AuthorID = ""
	webapi.JSON(w, http.StatusOK, item)
}

func (h handler) withdrawFragment(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.CurrentUser(r.Context())
	if err := h.catalog.WithdrawPublished(r.Context(), r.PathValue("id"), user); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readFragmentInput(w http.ResponseWriter, r *http.Request) (fragmentInput, bool) {
	var input fragmentInput
	if err := webapi.Decode(w, r, &input); err != nil {
		webapi.Error(w, http.StatusBadRequest, err.Error())
		return fragmentInput{}, false
	}
	if input.Start == nil || input.End == nil {
		writeError(w, errInvalidBounds)
		return fragmentInput{}, false
	}
	return input, true
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errLoginRequired):
		webapi.Error(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, errEditorRequired):
		webapi.Error(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errVideoNotFound), errors.Is(err, errFragmentNotFound):
		webapi.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errInvalidStatus), errors.Is(err, errInvalidBounds),
		errors.Is(err, errInvalidTitle), errors.Is(err, errInvalidDecision):
		webapi.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errAlreadyReviewed), errors.Is(err, errNotPublished), errors.Is(err, errOverlap):
		webapi.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		webapi.Error(w, http.StatusRequestTimeout, "Время ожидания истекло")
	default:
		log.Printf("fragment operation: %v", err)
		webapi.Error(w, http.StatusInternalServerError, "Не удалось обработать запрос")
	}
}
