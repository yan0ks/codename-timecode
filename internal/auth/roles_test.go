package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/entity"
)

func TestMeRestoresRoleFromSession(t *testing.T) {
	service, err := New("", "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	app := service.Middleware(mux)

	for _, role := range []string{entity.RoleViewer, entity.RoleEditor} {
		t.Run(role, func(t *testing.T) {
			body := `{"login":"` + role + `","password":"` + role + `-test-password"}`
			loginReq := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
			loginReq.Header.Set("Content-Type", "application/json")
			login := httptest.NewRecorder()
			app.ServeHTTP(login, loginReq)
			cookies := login.Result().Cookies()
			if login.Code != http.StatusOK || len(cookies) != 1 {
				t.Fatalf("login returned %d and %d cookies", login.Code, len(cookies))
			}
			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			req.AddCookie(cookies[0])
			me := httptest.NewRecorder()
			app.ServeHTTP(me, req)
			var principal entity.Principal
			if err := json.NewDecoder(me.Body).Decode(&principal); err != nil {
				t.Fatal(err)
			}
			if me.Code != http.StatusOK || principal.Role != role || principal.ID != role {
				t.Fatalf("GET /me returned status %d and role %q, want 200 and %q", me.Code, principal.Role, role)
			}
		})
	}
}
