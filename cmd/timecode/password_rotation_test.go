package main

import (
	"context"
	"database/sql"
	"net/http"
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
				return newMux("", "", catalog, sessions)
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
