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
	RoleViewer = entity.RoleViewer
	RoleEditor = entity.RoleEditor
	sessionTTL = 12 * time.Hour
	iterations = 600000
)

type Principal = entity.Principal

type account struct {
	user Principal
	salt [16]byte
	hash []byte
}

type session struct {
	UserID    string    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Service struct {
	repo          repository
	secureCookies bool
	now           func() time.Time
	loginSlots    chan struct{}
}

func New(path, viewerPassword, editorPassword string, secureCookies bool) (*Service, error) {
	accounts, err := demoAccounts(viewerPassword, editorPassword)
	if err != nil {
		return nil, err
	}
	sessions, err := loadSessions(path)
	if err != nil {
		return nil, err
	}
	return newService(&jsonRepository{path: path, accounts: accounts, sessions: sessions}, secureCookies), nil
}

func newService(repo repository, secureCookies bool) *Service {
	return &Service{repo: repo, now: time.Now, secureCookies: secureCookies, loginSlots: make(chan struct{}, 4)}
}

func demoAccounts(viewerPassword, editorPassword string) (map[string]account, error) {
	if viewerPassword == editorPassword {
		return nil, errors.New("задайте разные пароли для зрителя и редактора")
	}
	accounts := make(map[string]account, 2)
	for role, password := range map[string]string{RoleViewer: viewerPassword, RoleEditor: editorPassword} {
		if len(password) < 12 || len(password) > 128 {
			return nil, fmt.Errorf("пароль %s должен содержать от 12 до 128 байт", role)
		}
		entry := account{user: Principal{ID: role, Role: role}}
		if _, err := rand.Read(entry.salt[:]); err != nil {
			return nil, err
		}
		key, err := pbkdf2.Key(sha256.New, password, entry.salt[:], iterations, 32)
		if err != nil {
			return nil, err
		}
		entry.hash = key
		accounts[role] = entry
	}
	return accounts, nil
}

func (s *Service) authenticate(ctx context.Context, login, password string) (Principal, bool, error) {
	if len(password) > 128 || strings.ContainsRune(login, 0) {
		return Principal{}, false, nil
	}
	entry, exists, err := s.repo.account(ctx, login)
	if err != nil {
		return Principal{}, false, err
	}
	if !exists {
		entry, _, err = s.repo.account(ctx, RoleViewer)
		if err != nil {
			return Principal{}, false, err
		}
	}
	key, err := pbkdf2.Key(sha256.New, password, entry.salt[:], iterations, 32)
	if err != nil || subtle.ConstantTimeCompare(key, entry.hash) != 1 || !exists {
		return Principal{}, false, nil
	}
	return entry.user, true, nil
}

func (s *Service) issue(ctx context.Context, user Principal, oldToken string) (string, time.Time, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(raw[:])
	now := s.now()
	expires := now.Add(sessionTTL)
	active := session{UserID: user.ID, ExpiresAt: expires}
	if err := s.repo.replace(ctx, sessionKey(oldToken), sessionKey(token), active, now); err != nil {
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
