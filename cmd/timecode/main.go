package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/yan0ks/codename-timecode/internal/auth"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	dataDir := env("TIMECODE_DATA_DIR", "data")
	catalog, err := newDemoCatalog(filepath.Join(dataDir, "fragments.json"))
	if err != nil {
		return fmt.Errorf("open fragments: %w", err)
	}
	sessions, err := auth.New(
		filepath.Join(dataDir, "sessions.json"),
		os.Getenv("TIMECODE_VIEWER_PASSWORD"),
		os.Getenv("TIMECODE_EDITOR_PASSWORD"),
		os.Getenv("TIMECODE_SECURE_COOKIES") == "1",
	)
	if err != nil {
		return fmt.Errorf("open accounts and sessions: %w", err)
	}
	server := &http.Server{
		Addr:              env("TIMECODE_ADDR", "localhost:8080"),
		Handler:           newMux(os.Getenv("TIMECODE_VIDEO_FILE"), catalog, sessions),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	log.Printf("Timecode: http://%s", server.Addr)
	return serve(ctx, listener, server)
}

func serve(ctx context.Context, listener net.Listener, server *http.Server) error {
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			<-done
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
