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
	"maps"
	"sync"
	"time"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

const (
	RoleViewer = "viewer"
	RoleEditor = "editor"
	sessionTTL = 12 * time.Hour
	iterations = 600000
)

type Principal struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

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
	mu            sync.Mutex
	path          string
	accounts      map[string]account
	sessions      map[string]session
	secureCookies bool
	now           func() time.Time
	loginSlots    chan struct{}
}

func New(path, viewerPassword, editorPassword string, secureCookies bool) (*Service, error) {
	if viewerPassword == editorPassword {
		return nil, errors.New("задайте разные пароли для зрителя и редактора")
	}
	service := &Service{
		path:          path,
		secureCookies: secureCookies,
		accounts:      make(map[string]account),
		sessions:      make(map[string]session),
		now:           time.Now,
		loginSlots:    make(chan struct{}, 4),
	}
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
		service.accounts[role] = entry
	}
	if _, err := storage.LoadJSON(path, &service.sessions); err != nil {
		return nil, err
	}
	if service.sessions == nil {
		return nil, errors.New("в хранилище сессий ожидался объект")
	}
	return service, nil
}

func (s *Service) authenticate(login, password string) (Principal, bool) {
	if len(password) > 128 {
		return Principal{}, false
	}
	entry, exists := s.accounts[login]
	if !exists {
		entry = s.accounts[RoleViewer]
	}
	key, err := pbkdf2.Key(sha256.New, password, entry.salt[:], iterations, 32)
	if err != nil || subtle.ConstantTimeCompare(key, entry.hash) != 1 || !exists {
		return Principal{}, false
	}
	return entry.user, true
}

func (s *Service) issue(ctx context.Context, user Principal, oldToken string) (string, time.Time, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(raw[:])
	now := s.now()
	expires := now.Add(sessionTTL)
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]session, len(s.sessions)+1)
	oldKey := sessionKey(oldToken)
	for key, active := range s.sessions {
		if key != oldKey && active.ExpiresAt.After(now) {
			next[key] = active
		}
	}
	next[sessionKey(token)] = session{UserID: user.ID, ExpiresAt: expires}
	if err := s.save(ctx, next); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

func (s *Service) lookup(token string) (Principal, bool) {
	if len(token) != 64 {
		return Principal{}, false
	}
	s.mu.Lock()
	active, exists := s.sessions[sessionKey(token)]
	s.mu.Unlock()
	if !exists || !active.ExpiresAt.After(s.now()) {
		return Principal{}, false
	}
	entry, exists := s.accounts[active.UserID]
	return entry.user, exists
}

func (s *Service) revoke(ctx context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := sessionKey(token)
	if _, exists := s.sessions[key]; !exists {
		return nil
	}
	next := maps.Clone(s.sessions)
	delete(next, key)
	return s.save(ctx, next)
}

func (s *Service) save(ctx context.Context, next map[string]session) error {
	if err := storage.SaveJSON(ctx, s.path, next); err != nil {
		return err
	}
	s.sessions = next
	return nil
}

func sessionKey(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
