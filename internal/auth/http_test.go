package auth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	service, err := New(path, "viewer-test-password", "editor-test-password", true)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	service.now = func() time.Time { return now }
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	app := service.Middleware(mux)

	loginBody := `{"login":"viewer","password":"viewer-test-password"}`
	bad := authRequest(app, "POST", "/login", `{"login":"viewer","password":"wrong"}`, "", nil)
	if bad.Code != 401 || len(bad.Result().Cookies()) != 0 {
		t.Fatalf("invalid login returned %d with cookies %v", bad.Code, bad.Result().Cookies())
	}
	crossSite := authRequest(app, "POST", "/login", loginBody, "https://other.example", nil)
	if crossSite.Code != 403 {
		t.Fatalf("cross-origin login returned %d", crossSite.Code)
	}
	login := authRequest(app, "POST", "/login", loginBody, "https://example.com", nil)
	if login.Code != 200 {
		t.Fatalf("login returned %d: %s", login.Code, login.Body)
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookies: %v", cookies)
	}
	cookie := cookies[0]
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(disk), cookie.Value) {
		t.Fatal("raw session token persisted")
	}
	if got := authRequest(app, "GET", "/me", "", "", cookie); got.Code != 200 {
		t.Fatalf("/me returned %d", got.Code)
	}
	now = now.Add(sessionTTL)
	if got := authRequest(app, "GET", "/me", "", "", cookie); got.Code != 401 {
		t.Fatalf("expired session returned %d", got.Code)
	}

	login = authRequest(app, "POST", "/login", loginBody, "", nil)
	if login.Code != 200 {
		t.Fatalf("second login returned %d: %s", login.Code, login.Body)
	}
	cookie = login.Result().Cookies()[0]
	if got := authRequest(app, "POST", "/logout", "", "", cookie); got.Code != 204 {
		t.Fatalf("logout returned %d", got.Code)
	}
	if got := authRequest(app, "GET", "/me", "", "", cookie); got.Code != 401 {
		t.Fatalf("revoked session returned %d", got.Code)
	}
}

func authRequest(app http.Handler, method, path, body, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}
