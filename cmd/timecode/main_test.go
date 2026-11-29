package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDemoVideoRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Атланты.mp4")
	if err := os.WriteFile(path, []byte("abcdefgh"), 0600); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/videos/1/media", nil)
	req.Header.Set("Range", "bytes=2-4")
	rec := httptest.NewRecorder()
	newMux(path).ServeHTTP(rec, req)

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
	newMux("").ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}
