package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudentRegistration(t *testing.T) {
	for _, mode := range []string{"JSON", "PostgreSQL"} {
		t.Run(mode, func(t *testing.T) {
			var db *sql.DB
			if mode == "PostgreSQL" {
				db = postgresTestDB(t, postgresTestURL(t))
			}
			dir := t.TempDir()
			open := func() http.Handler {
				t.Helper()
				catalog, err := openDemoCatalog(t.Context(), db, filepath.Join(dir, "fragments.json"))
				if err != nil {
					t.Fatal(err)
				}
				sessions, err := openAuth(t.Context(), db, filepath.Join(dir, "sessions.json"), "viewer-test-password", "editor-test-password", false)
				if err != nil {
					t.Fatal(err)
				}
				bookmarks, err := openBookmarks(db, filepath.Join(dir, "bookmarks.json"), catalog)
				if err != nil {
					t.Fatal(err)
				}
				return newMux("", "", catalog, sessions, bookmarks)
			}
			app := open()
			const credentials = `{"login":"new-student","password":"Testing-password-17"}`
			registered := request(app, "POST", "/register", credentials, nil)
			assertStatus(t, registered, 201)
			if strings.Contains(registered.Body.String(), "Testing-password-17") ||
				registered.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("registration must not return or cache the student's password")
			}
			for _, body := range []string{
				`{"login":"viewer","password":"Testing-password-17"}`,
				`{"login":"editor","password":"Testing-password-17"}`,
				`{"login":"NEW!","password":"Testing-password-17"}`,
				`{"login":"another-student","password":"short"}`,
				`{"login":"another-student","password":"Testing-password-17","role":"editor"}`,
				`{"login":"no-uppercase","password":"testing-password-17"}`,
				`{"login":"no-lowercase","password":"TESTING-PASSWORD-17"}`,
				`{"login":"no-number","password":"Testing-password-ab"}`,
				`{"login":"no-symbol","password":"TestingPassword17"}`,
				`{"login":"has-cyrillic","password":"Testing-пароль-17"}`,
				`{"login":"has-space","password":"Testing password-17"}`,
				`{"login":"has-emoji","password":"Testing-password-17😀"}`,
			} {
				assertStatus(t, request(app, "POST", "/register", body, nil), 400)
			}
			duplicate := request(app, "POST", "/register", `{"login":"new-student","password":"Other-password-17"}`, nil)
			assertStatus(t, duplicate, 409)

			foreign := httptest.NewRequest("POST", "/register", strings.NewReader(`{"login":"foreign-student","password":"Testing-password-17"}`))
			foreign.Header.Set("Content-Type", "application/json")
			foreign.Header.Set("Origin", "https://other.example")
			denied := httptest.NewRecorder()
			app.ServeHTTP(denied, foreign)
			assertStatus(t, denied, 403)

			app = open()
			signedIn := request(app, "POST", "/login", credentials, nil)
			assertStatus(t, signedIn, 200)
			var principal struct {
				ID       string
				Role     string
				Personal bool `json:"personal_account"`
			}
			decode(t, signedIn, &principal)
			if principal.ID != "new-student" || principal.Role != "viewer" || !principal.Personal {
				t.Fatalf("unexpected principal: %+v", principal)
			}
			student := signedIn.Result().Cookies()[0]
			assertStatus(t, request(app, "POST", "/register", `{"login":"another-student","password":"Testing-password-17"}`, student), 409)
			assertStatus(t, request(app, "POST", "/login", `{"login":"new-student","password":"Other-password-17"}`, nil), 401)
			assertStatus(t, request(app, "POST", "/videos/1/bookmarks", `{"start_seconds":12,"end_seconds":22,"title":"Закладка студента"}`, student), 201)
			assertStatus(t, request(app, "GET", "/videos/1/bookmark-questions", "", student), 403)
			assertStatus(t, request(app, "POST", "/accounts", `{"login":"another-student"}`, student), 403)
			logIn(t, app, "editor")
		})
	}
}
