package fragments

import (
	"encoding/json"
	"log"
	"net/http"
)

type handler struct {
	catalog *Catalog
}

func RegisterRoutes(mux *http.ServeMux, catalog *Catalog) {
	h := handler{catalog: catalog}
	mux.HandleFunc("GET /videos/{id}", h.getVideo)
	mux.HandleFunc("GET /videos/{id}/fragments", h.listFragments)
}

func (h handler) getVideo(w http.ResponseWriter, r *http.Request) {
	video, exists := h.catalog.Video(r.PathValue("id"))
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Видео не найдено"})
		return
	}
	writeJSON(w, http.StatusOK, video)
}

func (h handler) listFragments(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("status") != StatusPublished {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Допустимый статус: published"})
		return
	}

	fragments, exists := h.catalog.Published(r.PathValue("id"))
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Видео не найдено"})
		return
	}
	writeJSON(w, http.StatusOK, fragments)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}
