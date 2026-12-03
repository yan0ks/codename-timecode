package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPersonalAccountLifecycle(t *testing.T) {
	for _, mode := range []string{"JSON", "PostgreSQL"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("TIMECODE_ALLOW_PASSWORD_CHANGE", "")
			var db *sql.DB
			if mode == "PostgreSQL" {
				db = postgresTestDB(t, postgresTestURL(t))
			}
			path := filepath.Join(t.TempDir(), "sessions.json")
			catalog, err := newDemoCatalog("")
			if err != nil {
				t.Fatal(err)
			}
			open := func() http.Handler {
				t.Helper()
				sessions, err := openAuth(t.Context(), db, path, "viewer-test-password", "editor-test-password", false)
				if err != nil {
					t.Fatal(err)
				}
				return newMux("", "", catalog, sessions, nil)
			}
			app := open()
			editor, viewer := logIn(t, app, "editor"), logIn(t, app, "viewer")
			const accountBody = "{\"login\":\"student-01\"}"
			assertStatus(t, request(app, http.MethodPost, "/accounts", accountBody, nil), http.StatusUnauthorized)
			assertStatus(t, request(app, http.MethodPost, "/accounts", accountBody, viewer), http.StatusForbidden)
			assertStatus(t, request(app, http.MethodPost, "/accounts", "{\"login\":\"viewer\"}", editor), http.StatusBadRequest)
			assertStatus(t, request(app, http.MethodPost, "/accounts", "{\"login\":\"student-01\",\"role\":\"editor\"}", editor), http.StatusBadRequest)
			crossSite := httptest.NewRequest(http.MethodPost, "/accounts", nil)
			crossSite.Header.Set("Origin", "https://other.example")
			crossSite.AddCookie(editor)
			rejected := httptest.NewRecorder()
			app.ServeHTTP(rejected, crossSite)
			assertStatus(t, rejected, http.StatusForbidden)

			created := request(app, http.MethodPost, "/accounts", accountBody, editor)
			assertStatus(t, created, http.StatusCreated)
			assertStatus(t, request(app, http.MethodPost, "/accounts", accountBody, editor), http.StatusConflict)
			var credentials struct {
				Login    string
				Password string
			}
			decode(t, created, &credentials)
			if credentials.Login != "student-01" || len(credentials.Password) < 12 ||
				created.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("account must have one uncached response with generated credentials")
			}

			login := func(app http.Handler, password string) *httptest.ResponseRecorder {
				data, err := json.Marshal(map[string]string{"login": credentials.Login, "password": password})
				if err != nil {
					t.Fatal(err)
				}
				return request(app, http.MethodPost, "/login", string(data), nil)
			}
			result := login(app, credentials.Password)
			assertStatus(t, result, http.StatusOK)
			var user struct {
				ID                    string
				Role                  string
				Personal              bool `json:"personal_account"`
				PasswordChangeEnabled bool `json:"password_change_enabled"`
			}
			decode(t, result, &user)
			if user.ID != credentials.Login || user.Role != "viewer" || !user.Personal || !user.PasswordChangeEnabled {
				t.Fatalf("unexpected personal principal: %+v", user)
			}
			cookie := result.Result().Cookies()[0]
			restarted := open()
			assertStatus(t, request(restarted, http.MethodGet, "/me", "", cookie), http.StatusOK)

			const chosen = "chosen-student-password"
			change, _ := json.Marshal(map[string]string{"current_password": credentials.Password, "new_password": chosen})
			assertStatus(t, request(restarted, http.MethodPut, "/me/password", string(change), cookie), http.StatusNoContent)
			final := open()
			assertStatus(t, request(final, http.MethodGet, "/me", "", cookie), http.StatusUnauthorized)
			assertStatus(t, login(final, credentials.Password), http.StatusUnauthorized)
			assertStatus(t, login(final, chosen), http.StatusOK)
			assertStatus(t, request(final, http.MethodGet, "/me", "", editor), http.StatusOK)
		})
	}
}
