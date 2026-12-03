package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yan0ks/codename-timecode/internal/webapi"
)

const cookieName = "timecode_session"

type principalKey struct{}

func CurrentUser(ctx context.Context) (Principal, bool) {
	user, exists := ctx.Value(principalKey{}).(Principal)
	return user, exists
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("GET /me", s.me)
	mux.HandleFunc("POST /logout", s.logout)
}

func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r, s.secure(r)) {
			webapi.Error(w, http.StatusForbidden, "cross_origin_forbidden", "Запрос с другого сайта запрещён")
			return
		}
		user, exists, err := s.lookup(r.Context(), sessionToken(r))
		if err != nil {
			webapi.InternalError(w, r, err)
			return
		}
		if exists {
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, user))
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	var credentials struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !webapi.Decode(w, r, &credentials) {
		return
	}
	select {
	case s.loginSlots <- struct{}{}:
		defer func() { <-s.loginSlots }()
	default:
		webapi.Error(w, http.StatusTooManyRequests, "too_many_attempts", "Слишком много попыток входа")
		return
	}
	entry, valid, err := s.authenticate(r.Context(), credentials.Login, credentials.Password)
	if err != nil {
		webapi.InternalError(w, r, err)
		return
	}
	if !valid {
		webapi.Error(w, http.StatusUnauthorized, "invalid_credentials", "Неверный логин или пароль")
		return
	}
	token, expires, err := s.issue(r.Context(), entry, sessionToken(r))
	if err != nil {
		if errors.Is(err, errCredentialsChanged) {
			webapi.Error(w, http.StatusUnauthorized, "invalid_credentials", "Неверный логин или пароль")
			return
		}
		webapi.InternalError(w, r, err)
		return
	}
	http.SetCookie(w, s.cookie(r, token, expires, int(sessionTTL.Seconds())))
	webapi.JSON(w, http.StatusOK, entry.user)
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	user, exists := CurrentUser(r.Context())
	if !exists {
		webapi.Error(w, http.StatusUnauthorized, "login_required", "Войдите в аккаунт")
		return
	}
	webapi.JSON(w, http.StatusOK, user)
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.revoke(r.Context(), sessionToken(r)); err != nil {
		webapi.InternalError(w, r, err)
		return
	}
	http.SetCookie(w, s.cookie(r, "", time.Unix(1, 0), -1))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) cookie(r *http.Request, value string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: cookieName, Value: value, Path: "/", Expires: expires, MaxAge: maxAge,
		HttpOnly: true, Secure: s.secure(r), SameSite: http.SameSiteLaxMode,
	}
}

func (s *Service) secure(r *http.Request) bool {
	return r.TLS != nil || s.secureCookies
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func sameOrigin(r *http.Request, secure bool) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		scheme := "http"
		if secure {
			scheme = "https"
		}
		return err == nil && parsed.Scheme == scheme && strings.EqualFold(parsed.Host, r.Host)
	}
	return r.Header.Get("Sec-Fetch-Site") != "cross-site"
}
