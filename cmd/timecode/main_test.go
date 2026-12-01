package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
)

func TestDemoVideoRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Атланты.mp4")
	if err := os.WriteFile(path, []byte("abcdefgh"), 0600); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/videos/1/media", nil)
	req.Header.Set("Range", "bytes=2-4")
	rec := httptest.NewRecorder()
	mediaTestApp(t, path).ServeHTTP(rec, req)

	if rec.Code != http.StatusPartialContent || rec.Body.String() != "cde" {
		t.Fatalf("response = %d %q, want 206 cde", rec.Code, rec.Body.String())
	}
	if got := rec.Result().Header.Get("Content-Type"); got != "video/mp4" {
		t.Errorf("Content-Type = %q, want video/mp4", got)
	}
}

func TestDemoVideoWithoutConfiguredFile(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/videos/1/media", nil)
	rec := httptest.NewRecorder()
	mediaTestApp(t, "").ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestDemoMediaRequiresCatalogVideo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "video.mp4")
	if err := os.WriteFile(path, []byte("abcdefgh"), 0600); err != nil {
		t.Fatal(err)
	}
	catalog, err := fragments.OpenCatalog(nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := auth.New("", "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	rec := request(newMux(path, "", catalog, sessions), http.MethodGet, "/videos/1/media", "", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"video_not_found"`) {
		t.Fatalf("response = %d %q, want video_not_found", rec.Code, rec.Body.String())
	}
}

func mediaTestApp(t *testing.T, path string) http.Handler {
	t.Helper()
	catalog, err := newDemoCatalog("")
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := auth.New("", "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	return newMux(path, "", catalog, sessions)
}
