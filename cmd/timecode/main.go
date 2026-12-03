package main

import (
	"context"
	"database/sql"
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

	"github.com/yan0ks/codename-timecode/internal/annotations"
	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
	"github.com/yan0ks/codename-timecode/internal/storage"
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
	videoDir := env("TIMECODE_VIDEO_DIR", filepath.Join(dataDir, "videos"))
	startup, cancelStartup := context.WithTimeout(ctx, 15*time.Second)
	defer cancelStartup()
	var db *sql.DB
	if connection := os.Getenv("TIMECODE_DATABASE_URL"); connection != "" {
		var err error
		db, err = storage.OpenPostgres(startup, connection)
		if err != nil {
			return fmt.Errorf("open PostgreSQL: %w", err)
		}
		defer db.Close()
		if err := storage.MigratePostgres(startup, db); err != nil {
			return fmt.Errorf("migrate PostgreSQL: %w", err)
		}
	}
	catalog, err := openDemoCatalog(startup, db, filepath.Join(dataDir, "fragments.json"))
	if err != nil {
		return fmt.Errorf("open fragments: %w", err)
	}
	sessions, err := openAuth(startup, db,
		filepath.Join(dataDir, "sessions.json"),
		os.Getenv("TIMECODE_VIEWER_PASSWORD"),
		os.Getenv("TIMECODE_EDITOR_PASSWORD"),
		os.Getenv("TIMECODE_SECURE_COOKIES") == "1",
	)
	if err != nil {
		return fmt.Errorf("open accounts and sessions: %w", err)
	}
	bookmarks, err := openBookmarks(db, filepath.Join(dataDir, "bookmarks.json"), catalog)
	if err != nil {
		return fmt.Errorf("open bookmarks: %w", err)
	}
	cancelStartup()
	server := &http.Server{
		Addr:              env("TIMECODE_ADDR", "localhost:8080"),
		Handler:           newMux(os.Getenv("TIMECODE_VIDEO_FILE"), videoDir, catalog, sessions, bookmarks),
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

func openDemoCatalog(ctx context.Context, db *sql.DB, path string) (*fragments.Catalog, error) {
	if db != nil {
		return newPostgresDemoCatalog(ctx, db, path)
	}
	return newDemoCatalog(path)
}

func openBookmarks(db *sql.DB, path string, catalog *fragments.Catalog) (*annotations.Service, error) {
	if db != nil {
		return annotations.NewPostgres(db, catalog), nil
	}
	return annotations.NewJSON(path, catalog)
}

func openAuth(ctx context.Context, db *sql.DB, path, viewerPassword, editorPassword string, secureCookies bool) (*auth.Service, error) {
	var sessions *auth.Service
	var err error
	if db != nil {
		sessions, err = auth.NewPostgres(ctx, db, path, viewerPassword, editorPassword, secureCookies)
	} else {
		sessions, err = auth.New(path, viewerPassword, editorPassword, secureCookies)
	}
	if err != nil {
		return nil, err
	}
	if os.Getenv("TIMECODE_ALLOW_PASSWORD_CHANGE") == "1" {
		sessions.EnablePasswordChange()
	}
	return sessions, nil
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
