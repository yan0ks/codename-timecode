package site

import (
	"embed"
	"net/http"
)

//go:embed index.html assets
var files embed.FS

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, files, "index.html")
	})
	mux.Handle("GET /assets/", http.FileServerFS(files))
}
