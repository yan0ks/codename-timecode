package main

import (
	"io"
	"mime"
	"mime/multipart"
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

func TestDemoVideoConditionalRequests(t *testing.T) {
	path := filepath.Join(t.TempDir(), "video.mp4")
	if err := os.WriteFile(path, []byte("abcdefgh"), 0600); err != nil {
		t.Fatal(err)
	}
	app := mediaTestApp(t, path)
	entire := request(app, "GET", "/videos/1/media", "", nil)
	assertStatus(t, entire, 200)
	lastModified := entire.Header().Get("Last-Modified")
	if lastModified == "" || entire.Body.String() != "abcdefgh" {
		t.Fatalf("unexpected media response: %q, Last-Modified %q", entire.Body, lastModified)
	}
	for _, tc := range []struct {
		header, value string
		status        int
	}{
		{"If-Modified-Since", lastModified, 304},
		{"If-Unmodified-Since", "Sat, 01 Jan 2000 00:00:00 GMT", 412},
		{"Range", "bytes=10-20", 416},
	} {
		req := httptest.NewRequest("GET", "/videos/1/media", nil)
		req.Header.Set(tc.header, tc.value)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		assertStatus(t, rec, tc.status)
		if tc.status == 416 {
			kind, _, _ := mime.ParseMediaType(rec.Header().Get("Content-Type"))
			if kind != "text/plain" || rec.Header().Get("Content-Range") != "bytes */8" {
				t.Fatalf("invalid range response headers: %v", rec.Header())
			}
		} else if rec.Body.Len() != 0 {
			t.Fatalf("status %d returned unexpected body: %q", tc.status, rec.Body)
		}
	}

	req := httptest.NewRequest("GET", "/videos/1/media", nil)
	req.Header.Set("Range", "bytes=0-1,4-5")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		if rec.Body.String() != entire.Body.String() ||
			rec.Header().Get("Content-Type") != "video/mp4" || rec.Header().Get("Content-Range") != "" {
			t.Fatalf("unexpected full response: headers %v, body %q", rec.Header(), rec.Body)
		}
		return
	}
	assertStatus(t, rec, 206)
	kind, params, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))
	if err != nil || kind != "multipart/byteranges" || params["boundary"] == "" {
		t.Fatalf("unexpected multipart Content-Type: %q (%v)", rec.Header().Get("Content-Type"), err)
	}
	parts := multipart.NewReader(rec.Body, params["boundary"])
	for _, expected := range []struct{ contentRange, data string }{{"bytes 0-1/8", "ab"}, {"bytes 4-5/8", "ef"}} {
		part, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil || part.Header.Get("Content-Range") != expected.contentRange || string(data) != expected.data {
			t.Fatalf("unexpected range %q with body %q: %v", part.Header.Get("Content-Range"), data, err)
		}
	}
	if _, err := parts.NextPart(); err != io.EOF {
		t.Fatalf("unexpected extra response part: %v", err)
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
	rec := request(newMux(path, "", catalog, sessions, nil), http.MethodGet, "/videos/1/media", "", nil)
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
	return newMux(path, "", catalog, sessions, nil)
}
