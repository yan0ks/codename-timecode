package fragments

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCatalogRoutes(t *testing.T) {
	catalog, err := OpenCatalog(
		[]Video{
			{ID: "1", Title: "Demo", URL: "/videos/1/media", DurationSeconds: 60},
			{ID: "2", Title: "Empty"},
		},
		[]Fragment{
			{ID: "later", VideoID: "1", StartSeconds: 20, EndSeconds: 25, Title: "Later", Status: "published"},
			{ID: "pending", VideoID: "1", StartSeconds: 0, EndSeconds: 5, Status: "pending"},
			{ID: "earlier", VideoID: "1", StartSeconds: 10, EndSeconds: 15, Title: "Earlier", Status: "published"},
			{ID: "other", VideoID: "3", StartSeconds: 0, EndSeconds: 5, Status: "published"},
		},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterRoutes(mux, catalog)

	const published = `[` +
		`{"id":"earlier","video_id":"1","start_seconds":10,"end_seconds":15,"title":"Earlier","status":"published"},` +
		`{"id":"later","video_id":"1","start_seconds":20,"end_seconds":25,"title":"Later","status":"published"}` +
		`]`

	cases := []struct {
		name   string
		path   string
		status int
		body   string
	}{
		{"video metadata", "/videos/1", http.StatusOK, `{"id":"1","title":"Demo","url":"/videos/1/media","duration_seconds":60}`},
		{"unknown video", "/videos/99", http.StatusNotFound, "Видео не найдено"},
		{"published only in order", "/videos/1/fragments?status=published", http.StatusOK, published},
		{"empty list", "/videos/2/fragments?status=published", http.StatusOK, `[]`},
		{"unknown video fragments", "/videos/99/fragments?status=published", http.StatusNotFound, "Видео не найдено"},
		{"unsupported status", "/videos/1/fragments?status=unknown", http.StatusBadRequest, "Допустимые статусы: published, pending, mine"},
		{"guest queue", "/videos/1/fragments?status=pending", http.StatusUnauthorized, "Войдите в аккаунт"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if got := rec.Result().Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			if tc.status >= http.StatusBadRequest {
				var response struct {
					Error struct {
						Message string `json:"message"`
					} `json:"error"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if response.Error.Message != tc.body {
					t.Errorf("message = %q, want %q", response.Error.Message, tc.body)
				}
			} else if got := rec.Body.String(); got != tc.body+"\n" {
				t.Errorf("body = %q, want %q", got, tc.body)
			}
		})
	}
}
