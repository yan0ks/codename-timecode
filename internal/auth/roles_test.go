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
	service := NewService(NewMemoryRepo())
	handler := NewHandler(service)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", handler.Login)
	mux.Handle("GET /me", service.Middleware(http.HandlerFunc(handler.Me)))

	for _, role := range []entity.Role{entity.RoleViewer, entity.RoleEditor} {
		t.Run(string(role), func(t *testing.T) {
			body := `{"login":"` + string(role) + `","password":"` + string(role) + `"}`
			login := httptest.NewRecorder()
			mux.ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body)))
			cookies := login.Result().Cookies()
			if login.Code != http.StatusOK || len(cookies) != 1 {
				t.Fatalf("login returned %d and %d cookies", login.Code, len(cookies))
			}
			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			req.AddCookie(cookies[0])
			me := httptest.NewRecorder()
			mux.ServeHTTP(me, req)
			var principal entity.Principal
			if err := json.NewDecoder(me.Body).Decode(&principal); err != nil {
				t.Fatal(err)
			}
			if me.Code != http.StatusOK || principal.Role != role {
				t.Fatalf("GET /me returned status %d and role %q, want 200 and %q", me.Code, principal.Role, role)
			}
		})
	}
}
