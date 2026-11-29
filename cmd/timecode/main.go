package main

import (
	"log"
	"net/http"
	"os"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
)

func main() {
	addr := "localhost:8080"
	log.Printf("Timecode: http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, newMux(os.Getenv("TIMECODE_VIDEO_FILE"))))
}

func newMux(videoFile string) *http.ServeMux {
	mux := http.NewServeMux()
	authService := auth.NewService(auth.NewMemoryRepo())
	authHandler := auth.NewHandler(authService)
	mux.HandleFunc("POST /login", authHandler.Login)
	mux.HandleFunc("POST /logout", authHandler.Logout)
	mux.HandleFunc("GET /health", health)
	mux.Handle("GET /me", authService.Middleware(http.HandlerFunc(authHandler.Me)))

	video := fragments.Video{
		ID:              "1",
		Title:           "Атланты",
		URL:             "/videos/1/media",
		DurationSeconds: 60,
	}
	catalog := fragments.NewCatalog([]fragments.Video{video}, []fragments.Fragment{
		{
			ID:           "1",
			VideoID:      video.ID,
			StartSeconds: 0,
			EndSeconds:   10,
			Title:        "Начало ролика",
			Status:       fragments.StatusPublished,
		},
	})
	fragments.RegisterRoutes(mux, catalog)
	mux.HandleFunc("GET "+video.URL, func(w http.ResponseWriter, r *http.Request) {
		serveDemoVideo(w, r, videoFile)
	})
	return mux
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Write([]byte("ok\n"))
}

func serveDemoVideo(w http.ResponseWriter, r *http.Request, path string) {
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}
