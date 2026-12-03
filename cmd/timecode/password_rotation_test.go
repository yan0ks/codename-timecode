package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPasswordChangeRevokesOnlyThatAccountsSessions(t *testing.T) {
	for _, mode := range []string{"JSON", "PostgreSQL"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sessions.json")
			var db *sql.DB
			if mode == "PostgreSQL" {
				db = postgresTestDB(t, postgresTestURL(t))
			}
			catalog, err := newDemoCatalog("")
			if err != nil {
				t.Fatal(err)
			}
			open := func(editorPassword string) http.Handler {
				t.Helper()
				sessions, err := openAuth(context.Background(), db, path, "viewer-test-password", editorPassword, false)
				if err != nil {
					t.Fatal(err)
				}
				return newMux("", "", catalog, sessions, nil)
			}
			first := open("editor-test-password")
			editor, otherEditor := logIn(t, first, "editor"), logIn(t, first, "editor")
			viewer := logIn(t, first, "viewer")

			unchanged := open("editor-test-password")
			assertStatus(t, request(unchanged, http.MethodGet, "/me", "", editor), http.StatusOK)
			assertStatus(t, request(unchanged, http.MethodGet, "/me", "", viewer), http.StatusOK)

			changed := open("changed-editor-password")
			assertStatus(t, request(changed, http.MethodGet, "/me", "", editor), http.StatusUnauthorized)
			assertStatus(t, request(changed, http.MethodGet, "/me", "", otherEditor), http.StatusUnauthorized)
			assertStatus(t, request(changed, http.MethodGet, "/me", "", viewer), http.StatusOK)
			if db != nil {
				assertStatus(t, request(first, http.MethodGet, "/me", "", editor), http.StatusUnauthorized)
			}
			assertStatus(t, request(changed, http.MethodPost, "/login",
				`{"login":"editor","password":"editor-test-password"}`, nil), http.StatusUnauthorized)
			assertStatus(t, request(changed, http.MethodPost, "/login",
				`{"login":"editor","password":"changed-editor-password"}`, nil), http.StatusOK)
		})
	}
}

func TestSelfServicePasswordChange(t *testing.T) {
	const oldPassword = "editor-test-password"
	const newPassword = "editor-changed-from-settings"
	const change = `{"current_password":"` + oldPassword + `","new_password":"` + newPassword + `"}`
	for _, mode := range []string{"JSON", "PostgreSQL"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("TIMECODE_ALLOW_PASSWORD_CHANGE", "")
			path := filepath.Join(t.TempDir(), "sessions.json")
			var db *sql.DB
			if mode == "PostgreSQL" {
				db = postgresTestDB(t, postgresTestURL(t))
			}
			catalog, err := newDemoCatalog("")
			if err != nil {
				t.Fatal(err)
			}
			open := func(configured string) http.Handler {
				t.Helper()
				sessions, err := openAuth(t.Context(), db, path, "viewer-test-password", configured, false)
				if err != nil {
					t.Fatal(err)
				}
				return newMux("", "", catalog, sessions, nil)
			}
			app := open(oldPassword)
			editor, otherEditor := logIn(t, app, "editor"), logIn(t, app, "editor")
			viewer := logIn(t, app, "viewer")
			assertStatus(t, request(app, http.MethodPut, "/me/password", change, editor), http.StatusForbidden)

			t.Setenv("TIMECODE_ALLOW_PASSWORD_CHANGE", "1")
			app = open(oldPassword)
			assertStatus(t, request(app, http.MethodPut, "/me/password", change, nil), http.StatusUnauthorized)
			assertStatus(t, request(app, http.MethodPut, "/me/password", change, viewer), http.StatusForbidden)
			assertStatus(t, request(app, http.MethodPut, "/me/password",
				`{"current_password":"editor-test-password","new_password":"short"}`, editor), http.StatusBadRequest)
			crossSite := httptest.NewRequest(http.MethodPut, "/me/password", nil)
			crossSite.Header.Set("Origin", "https://other.example")
			crossSite.AddCookie(editor)
			denied := httptest.NewRecorder()
			app.ServeHTTP(denied, crossSite)
			assertStatus(t, denied, http.StatusForbidden)
			assertStatus(t, request(app, http.MethodGet, "/me", "", editor), http.StatusOK)

			responses := make(chan *httptest.ResponseRecorder, 2)
			for _, cookie := range []*http.Cookie{editor, otherEditor} {
				go func() { responses <- request(app, http.MethodPut, "/me/password", change, cookie) }()
			}
			changed, rejected := <-responses, <-responses
			if changed.Code != http.StatusNoContent {
				changed, rejected = rejected, changed
			}
			assertStatus(t, changed, http.StatusNoContent)
			if rejected.Code != http.StatusUnauthorized && rejected.Code != http.StatusForbidden {
				t.Fatalf("concurrent change returned %d, want 401 or 403", rejected.Code)
			}
			cookies := changed.Result().Cookies()
			if len(cookies) != 1 || cookies[0].Name != editor.Name || cookies[0].MaxAge != -1 {
				t.Fatal("password change must clear the session cookie")
			}
			for _, cookie := range []*http.Cookie{editor, otherEditor} {
				assertStatus(t, request(app, http.MethodGet, "/me", "", cookie), http.StatusUnauthorized)
			}
			assertStatus(t, request(app, http.MethodGet, "/me", "", viewer), http.StatusOK)

			restarted := open(oldPassword)
			assertStatus(t, request(restarted, http.MethodGet, "/me", "", editor), http.StatusUnauthorized)
			assertStatus(t, request(restarted, http.MethodPost, "/login",
				`{"login":"editor","password":"`+oldPassword+`"}`, nil), http.StatusUnauthorized)
			login := request(restarted, http.MethodPost, "/login",
				`{"login":"editor","password":"`+newPassword+`"}`, nil)
			assertStatus(t, login, http.StatusOK)

			reset := open("editor-password-reset-by-owner")
			assertStatus(t, request(reset, http.MethodGet, "/me", "", login.Result().Cookies()[0]), http.StatusUnauthorized)
			assertStatus(t, request(reset, http.MethodGet, "/me", "", viewer), http.StatusOK)
			assertStatus(t, request(reset, http.MethodPost, "/login",
				`{"login":"editor","password":"editor-password-reset-by-owner"}`, nil), http.StatusOK)
		})
	}
}
