package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidAPIInputs(t *testing.T) {
	check := func(t *testing.T, app http.Handler) {
		editor := logIn(t, app, "editor")
		for _, tc := range []struct {
			method, path, body, code string
			status                   int
		}{
			{"POST", "/login", `{"login":"bad\u0000login","password":"example-password"}`, "invalid_credentials", 401},
			{"POST", "/videos/1/fragments", `{"start_seconds":10,"end_seconds":15,"title":"bad\u0000title"}`, "invalid_title", 400},
			{"PATCH", "/fragments/1", `{"title":"bad\u0000title"}`, "invalid_title", 400},
			{"GET", "/videos/1%00", "", "video_not_found", 404},
			{"GET", "/videos/%FF/media", "", "video_not_found", 404},
			{"GET", "/videos/1%00/fragments?status=published", "", "video_not_found", 404},
			{"POST", "/videos/1%00/fragments", `{"start_seconds":10,"end_seconds":15,"title":"Demo"}`, "video_not_found", 404},
			{"GET", "/fragments/1%00", "", "fragment_not_found", 404},
			{"PATCH", "/fragments/%FF", `{"title":"Demo"}`, "fragment_not_found", 404},
			{"PATCH", "/fragments/1%00/review", `{"decision":"approve"}`, "fragment_not_found", 404},
			{"DELETE", "/fragments/1%00", "", "fragment_not_found", 404},
		} {
			t.Run(tc.method+" "+tc.path, func(t *testing.T) {
				assertAPIError(t, request(app, tc.method, tc.path, tc.body, editor), tc.status, tc.code)
			})
		}
	}
	t.Run("JSON", func(t *testing.T) {
		check(t, testApp(t, filepath.Join(t.TempDir(), "fragments.json")))
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		db := postgresTestDB(t, postgresTestURL(t))
		ctx := context.Background()
		catalog, err := openDemoCatalog(ctx, db, "")
		if err != nil {
			t.Fatal(err)
		}
		sessions, err := openAuth(ctx, db, "", "viewer-test-password", "editor-test-password", false)
		if err != nil {
			t.Fatal(err)
		}
		check(t, newMux("", t.TempDir(), catalog, sessions, nil))
	})
}

func TestUploadRequestReadErrors(t *testing.T) {
	root := t.TempDir()
	app := testApp(t, filepath.Join(root, "fragments.json"))
	editor := logIn(t, app, "editor")
	upload := func(body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/videos?title=Demo", body)
		req.Header.Set("Content-Type", "video/mp4")
		req.AddCookie(editor)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	t.Run("incomplete body", func(t *testing.T) {
		body := io.MultiReader(strings.NewReader("partial"), failedReader{io.ErrUnexpectedEOF})
		assertAPIError(t, upload(body), 400, "invalid_upload_body")
	})
	t.Run("read deadline", func(t *testing.T) {
		assertAPIError(t, upload(failedReader{os.ErrDeadlineExceeded}), 503, "operation_timeout")
	})
	t.Run("unknown length over limit", func(t *testing.T) {
		assertAPIError(t, upload(io.LimitReader(zeroReader{}, maxUploadBytes+1)), 413, "body_too_large")
	})

	videoDir := filepath.Join(root, "videos")
	files, err := os.ReadDir(videoDir)
	if err != nil || len(files) != 0 {
		t.Fatalf("leftover upload files: %v, error: %v", files, err)
	}
	if err := os.Remove(videoDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(videoDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	assertAPIError(t, upload(strings.NewReader("data")), 500, "internal_error")
}

type failedReader struct{ err error }

func (r failedReader) Read([]byte) (int, error) { return 0, r.err }

type zeroReader struct{}

func (zeroReader) Read(buf []byte) (int, error) {
	clear(buf)
	return len(buf), nil
}
