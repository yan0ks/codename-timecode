package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"regexp"

	"github.com/yan0ks/codename-timecode/internal/webapi"
)

var (
	personalLoginPattern = regexp.MustCompile("^[a-z0-9][a-z0-9._-]{2,31}$")
	errInvalidLogin      = errors.New("Логин должен содержать 3–32 строчных латинских буквы, цифры или символы . _ - и начинаться с буквы или цифры")
	errReservedLogin     = errors.New("Этот логин зарезервирован, выберите другой")
	errAccountExists     = errors.New("Аккаунт с таким логином уже есть")
)

func validPersonalLogin(login string) bool {
	return login != RoleViewer && login != RoleEditor && personalLoginPattern.MatchString(login)
}

func IsPersonal(user Principal) bool {
	return user.Role == RoleViewer && validPersonalLogin(user.ID)
}

func (s *Service) createPersonalAccount(ctx context.Context, login string) (string, error) {
	if login == RoleViewer || login == RoleEditor {
		return "", errReservedLogin
	}
	if !validPersonalLogin(login) {
		return "", errInvalidLogin
	}
	password := rand.Text()
	digest, err := hashPassword(password)
	if err != nil {
		return "", err
	}
	entry := account{
		user:        Principal{ID: login, Role: RoleViewer},
		credentials: credentials{passwordDigest: digest},
	}
	if err := s.repo.createAccount(ctx, entry); err != nil {
		return "", err
	}
	return password, nil
}

func (s *Service) createAccount(w http.ResponseWriter, r *http.Request) {
	user, signedIn := CurrentUser(r.Context())
	if !signedIn {
		webapi.Error(w, http.StatusUnauthorized, "login_required", "Войдите в аккаунт")
		return
	}
	if user.Role != RoleEditor {
		webapi.Error(w, http.StatusForbidden, "editor_required", "Действие доступно редактору")
		return
	}
	var input struct {
		Login string `json:"login"`
	}
	if !webapi.Decode(w, r, &input) {
		return
	}
	select {
	case s.loginSlots <- struct{}{}:
		defer func() { <-s.loginSlots }()
	default:
		webapi.Error(w, http.StatusTooManyRequests, "too_many_attempts", "Слишком много одновременных запросов")
		return
	}
	password, err := s.createPersonalAccount(r.Context(), input.Login)
	switch {
	case errors.Is(err, errInvalidLogin), errors.Is(err, errReservedLogin):
		webapi.Error(w, http.StatusBadRequest, "invalid_login", err.Error())
	case errors.Is(err, errAccountExists):
		webapi.Error(w, http.StatusConflict, "account_exists", err.Error())
	case err != nil:
		webapi.InternalError(w, r, err)
	default:
		webapi.JSON(w, http.StatusCreated, struct {
			Login    string `json:"login"`
			Password string `json:"password"`
		}{Login: input.Login, Password: password})
	}
}
