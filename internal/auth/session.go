package auth

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan0ks/codename-timecode/internal/entity"
)

const (
	RoleViewer       = entity.RoleViewer
	RoleEditor       = entity.RoleEditor
	sessionTTL       = 12 * time.Hour
	iterations       = 600000
	minPasswordBytes = 12
	maxPasswordBytes = 128
)

type Principal = entity.Principal

var (
	errCredentialsChanged     = errors.New("account credentials changed")
	errInvalidCurrentPassword = errors.New("Неверный текущий пароль")
	errInvalidNewPassword     = errors.New("Новый пароль должен отличаться от текущего и содержать от 12 до 128 байт")
)

type account struct {
	user Principal
	credentials
}

type credentials struct {
	passwordDigest
	Configured *passwordDigest `json:"configured,omitempty"`
	Version    uint64          `json:"version,omitempty"`
}

type passwordDigest struct {
	Salt [16]byte `json:"salt"`
	Hash []byte   `json:"hash"`
}

type demoLogin struct {
	role     string
	password string
}

type session struct {
	UserID    string    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
	Version   uint64    `json:"version,omitempty"`
}

type Service struct {
	repo                  repository
	secureCookies         bool
	passwordChangeEnabled bool
	now                   func() time.Time
	loginSlots            chan struct{}
}

func New(path, viewerPassword, editorPassword string, secureCookies bool) (*Service, error) {
	logins, err := demoLogins(viewerPassword, editorPassword)
	if err != nil {
		return nil, err
	}
	repo, err := openJSONRepository(path, logins)
	if err != nil {
		return nil, err
	}
	return newService(repo, secureCookies), nil
}

func newService(repo repository, secureCookies bool) *Service {
	return &Service{repo: repo, now: time.Now, secureCookies: secureCookies, loginSlots: make(chan struct{}, 4)}
}

func (s *Service) EnablePasswordChange() {
	s.passwordChangeEnabled = true
}

func demoLogins(viewerPassword, editorPassword string) ([]demoLogin, error) {
	if viewerPassword == editorPassword {
		return nil, errors.New("задайте разные пароли для зрителя и редактора")
	}
	logins := []demoLogin{{RoleViewer, viewerPassword}, {RoleEditor, editorPassword}}
	for _, login := range logins {
		if !validPasswordLength(login.password) {
			return nil, fmt.Errorf("пароль %s должен содержать от 12 до 128 байт", login.role)
		}
	}
	return logins, nil
}

func validPasswordLength(password string) bool {
	return len(password) >= minPasswordBytes && len(password) <= maxPasswordBytes
}

func (d passwordDigest) matches(password string) bool {
	key, err := pbkdf2.Key(sha256.New, password, d.Salt[:], iterations, 32)
	return err == nil && subtle.ConstantTimeCompare(key, d.Hash) == 1
}

func hashPassword(password string) (passwordDigest, error) {
	var next passwordDigest
	if _, err := rand.Read(next.Salt[:]); err != nil {
		return passwordDigest{}, err
	}
	hash, err := pbkdf2.Key(sha256.New, password, next.Salt[:], iterations, 32)
	next.Hash = hash
	return next, err
}

func (c credentials) syncConfigured(password string) (credentials, bool, error) {
	configured := c.passwordDigest
	if c.Configured != nil {
		configured = *c.Configured
	}
	if len(configured.Hash) != 0 && configured.matches(password) {
		return c, false, nil
	}
	next, err := hashPassword(password)
	return credentials{passwordDigest: next, Version: c.Version + 1}, true, err
}

func (c credentials) withPassword(next passwordDigest, preserveConfigured bool) credentials {
	if preserveConfigured && c.Configured == nil {
		configured := c.passwordDigest
		c.Configured = &configured
	}
	c.passwordDigest = next
	c.Version++
	return c
}

func (s *Service) authenticate(ctx context.Context, login, password string) (account, bool, error) {
	if len(password) > maxPasswordBytes || strings.ContainsRune(login, 0) {
		return account{}, false, nil
	}
	entry, exists, err := s.repo.account(ctx, login)
	if err != nil {
		return account{}, false, err
	}
	if !exists {
		entry, _, err = s.repo.account(ctx, RoleViewer)
		if err != nil {
			return account{}, false, err
		}
	}
	if !entry.matches(password) || !exists {
		return account{}, false, nil
	}
	return entry, true, nil
}

func (s *Service) changePassword(ctx context.Context, user Principal, token, current, next string) error {
	if !validPasswordLength(next) || current == next {
		return errInvalidNewPassword
	}
	entry, valid, err := s.authenticate(ctx, user.ID, current)
	if err != nil {
		return err
	}
	if !valid {
		return errInvalidCurrentPassword
	}
	digest, err := hashPassword(next)
	if err != nil {
		return err
	}
	return s.repo.changePassword(ctx, entry, sessionKey(token), s.now(), digest)
}

func (s *Service) issue(ctx context.Context, entry account, oldToken string) (string, time.Time, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(raw[:])
	now := s.now()
	expires := now.Add(sessionTTL)
	active := session{UserID: entry.user.ID, ExpiresAt: expires}
	if err := s.repo.replace(ctx, sessionKey(oldToken), sessionKey(token), active, now, entry.Hash); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

func (s *Service) lookup(ctx context.Context, token string) (Principal, bool, error) {
	if len(token) != 64 {
		return Principal{}, false, nil
	}
	return s.repo.principal(ctx, sessionKey(token), s.now())
}

func (s *Service) revoke(ctx context.Context, token string) error {
	if len(token) != 64 {
		return nil
	}
	return s.repo.revoke(ctx, sessionKey(token))
}

func sessionKey(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
