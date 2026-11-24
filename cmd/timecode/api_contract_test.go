package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/fragments"
)

func TestAPIErrorFormat(t *testing.T) {
	app := testApp(t, "")
	viewer := logIn(t, app, "viewer")
	editor := logIn(t, app, "editor")
	cases := []struct {
		name, method, path, mediaType, body string
		cookie                              *http.Cookie
		status                              int
		code                                string
	}{
		{"no session", "DELETE", "/fragments/1", "", "", nil, 401, "login_required"},
		{"viewer", "DELETE", "/fragments/1", "", "", viewer, 403, "editor_required"},
		{"missing video", "GET", "/videos/missing", "", "", nil, 404, "video_not_found"},
		{"missing route", "GET", "/missing", "", "", nil, 404, "route_not_found"},
		{"wrong method", "PUT", "/fragments/1", "", "", editor, 405, "method_not_allowed"},
		{"wrong media", "PATCH", "/fragments/1", "text/plain", "hello", editor, 415, "unsupported_media_type"},
		{"large JSON", "POST", "/login", "application/json", strings.Repeat(" ", 8193), nil, 413, "body_too_large"},
		{"malformed JSON", "PATCH", "/fragments/1", "application/json", `{"title":`, editor, 400, "invalid_json"},
		{"null JSON", "POST", "/login", "application/json", "null", nil, 400, "invalid_json"},
		{"empty patch", "PATCH", "/fragments/1", "application/json", "{}", editor, 400, "empty_patch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.mediaType)
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			assertStatus(t, rec, tc.status)
			var response struct {
				Error struct {
					Code      string `json:"code"`
					Message   string `json:"message"`
					RequestID string `json:"request_id"`
				} `json:"error"`
			}
			decode(t, rec, &response)
			got := response.Error
			if got.Code != tc.code || got.Message == "" || got.RequestID == "" || got.RequestID != rec.Header().Get("X-Request-ID") {
				t.Fatalf("unexpected error response: %+v, headers: %v", got, rec.Header())
			}
			if tc.status == 405 && !strings.Contains(rec.Header().Get("Allow"), "PATCH") {
				t.Fatalf("Allow header = %q", rec.Header().Get("Allow"))
			}
		})
	}
}

func TestFragmentLocationAndPartialPatch(t *testing.T) {
	app := testApp(t, "")
	viewer := logIn(t, app, "viewer")
	editor := logIn(t, app, "editor")
	rec := request(app, "POST", "/videos/1/fragments", `{"start_seconds":10,"end_seconds":15,"title":"Заявка"}`, viewer)
	assertStatus(t, rec, 201)
	var created fragments.Fragment
	decode(t, rec, &created)
	location := rec.Header().Get("Location")
	if location != "/fragments/"+created.ID {
		t.Fatalf("unexpected Location header: %q", location)
	}
	assertStatus(t, request(app, "GET", location, "", nil), 401)
	assertStatus(t, request(app, "GET", location, "", viewer), 200)
	assertStatus(t, request(app, "PATCH", location+"/review", `{"decision":"approve"}`, editor), 200)
	assertStatus(t, request(app, "PATCH", location, `{"title":"Новая подпись"}`, editor), 200)
	get := request(app, "GET", location, "", nil)
	assertStatus(t, get, 200)
	var updated fragments.Fragment
	decode(t, get, &updated)
	if updated.StartSeconds != 10 || updated.EndSeconds != 15 || updated.Title != "Новая подпись" {
		t.Fatalf("unexpected partial update: %+v", updated)
	}
}

func TestSwaggerDocumentIsServed(t *testing.T) {
	app := testApp(t, "")
	ui := request(app, "GET", "/docs", "", nil)
	assertStatus(t, ui, 200)
	if !strings.Contains(ui.Body.String(), "swagger-ui") {
		t.Fatal("Swagger UI markup missing")
	}
	spec := request(app, "GET", "/docs/openapi.json", "", nil)
	assertStatus(t, spec, 200)
	var document struct {
		Version string                                `json:"openapi"`
		Paths   map[string]map[string]json.RawMessage `json:"paths"`
	}
	decode(t, spec, &document)
	if document.Version != "3.0.4" || len(document.Paths["/fragments/{id}"]["delete"]) == 0 {
		t.Fatalf("missing the OpenAPI operation for withdrawal")
	}
}
