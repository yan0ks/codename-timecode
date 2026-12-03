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
	personalLoginPattern      = regexp.MustCompile("^[a-z0-9][a-z0-9._-]{2,31}$")
	errInvalidLogin           = errors.New("Логин должен содержать 3–32 строчных латинских буквы, цифры или символы . _ - и начинаться с буквы или цифры")
	errReservedLogin          = errors.New("Этот логин зарезервирован, выберите другой")
	errAccountExists          = errors.New("Аккаунт с таким логином уже есть")
	errRegistrationLength     = errors.New("Пароль должен содержать от 12 до 128 символов")
	errRegistrationCharacters = errors.New("В пароле допустимы только латинские буквы, цифры и спецсимволы без пробелов")
	errRegistrationGroups     = errors.New("Добавь заглавную и строчную буквы, цифру и спецсимвол")
)

func validPersonalLogin(login string) bool {
	return login != RoleViewer && login != RoleEditor && personalLoginPattern.MatchString(login)
}

func IsPersonal(user Principal) bool {
	return user.Role == RoleViewer && validPersonalLogin(user.ID)
}

func (s *Service) createPersonalAccount(ctx context.Context, login, password string) error {
	if login == RoleViewer || login == RoleEditor {
		return errReservedLogin
	}
	if !validPersonalLogin(login) {
		return errInvalidLogin
	}
	digest, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.repo.createAccount(ctx, account{
		user:        Principal{ID: login, Role: RoleViewer},
		credentials: credentials{passwordDigest: digest},
	})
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
	password := rand.Text()
	if s.saveNewAccount(w, r, input.Login, password) {
		webapi.JSON(w, http.StatusCreated, struct {
			Login    string `json:"login"`
			Password string `json:"password"`
		}{Login: input.Login, Password: password})
	}
}

func (s *Service) registerAccount(w http.ResponseWriter, r *http.Request) {
	if _, signedIn := CurrentUser(r.Context()); signedIn {
		webapi.Error(w, http.StatusConflict, "already_signed_in", "Выйди из текущего аккаунта перед регистрацией")
		return
	}
	var input struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !webapi.Decode(w, r, &input) {
		return
	}
	if err := validateRegistrationPassword(input.Password); err != nil {
		webapi.Error(w, http.StatusBadRequest, "invalid_password", err.Error())
		return
	}
	if s.saveNewAccount(w, r, input.Login, input.Password) {
		webapi.JSON(w, http.StatusCreated, struct {
			Login string `json:"login"`
		}{Login: input.Login})
	}
}

func validateRegistrationPassword(password string) error {
	if !validPasswordLength(password) {
		return errRegistrationLength
	}
	var uppercase, lowercase, digit, special bool
	for _, symbol := range password {
		switch {
		case symbol >= 'A' && symbol <= 'Z':
			uppercase = true
		case symbol >= 'a' && symbol <= 'z':
			lowercase = true
		case symbol >= '0' && symbol <= '9':
			digit = true
		case symbol >= '!' && symbol <= '~':
			special = true
		default:
			return errRegistrationCharacters
		}
	}
	if !uppercase || !lowercase || !digit || !special {
		return errRegistrationGroups
	}
	return nil
}

func (s *Service) saveNewAccount(w http.ResponseWriter, r *http.Request, login, password string) bool {
	select {
	case s.loginSlots <- struct{}{}:
		defer func() { <-s.loginSlots }()
	default:
		webapi.Error(w, http.StatusTooManyRequests, "too_many_attempts", "Слишком много одновременных запросов")
		return false
	}
	err := s.createPersonalAccount(r.Context(), login, password)
	switch {
	case errors.Is(err, errInvalidLogin), errors.Is(err, errReservedLogin):
		webapi.Error(w, http.StatusBadRequest, "invalid_login", err.Error())
	case errors.Is(err, errAccountExists):
		webapi.Error(w, http.StatusConflict, "account_exists", err.Error())
	case err != nil:
		webapi.InternalError(w, r, err)
	default:
		return true
	}
	return false
}
