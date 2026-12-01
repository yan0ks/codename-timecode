package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/yan0ks/codename-timecode/internal/entity"
	"golang.org/x/crypto/bcrypt"
)

const sessionTTL = 12 * time.Hour
const sessionCookieName = "timecode_session"

type Repository interface {
	GetUserByLogin(login string) (entity.User, error)
	GetUserByID(id string) (entity.User, error)
	CreateSession(session entity.Session) error
	GetSessionByID(id string) (entity.Session, error)
	DeleteSession(id string) error
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

func (s *Service) Login(login, password string) (entity.Principal, string, error) {
	user, err := s.repo.GetUserByLogin(login)
	if err != nil {
		return entity.Principal{}, "", entity.ErrInvalidCredentials
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	if err != nil {
		return entity.Principal{}, "", entity.ErrInvalidCredentials
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return entity.Principal{}, "", err
	}
	sessionID := hex.EncodeToString(b)

	session := entity.Session{
		ID:        sessionKey(sessionID),
		UserID:    user.ID,
		ExpiresAt: s.now().Add(sessionTTL),
	}
	if err := s.repo.CreateSession(session); err != nil {
		return entity.Principal{}, "", err
	}

	principal := entity.Principal{ID: user.ID, Role: user.Role}
	return principal, sessionID, nil
}

func (s *Service) GetUserBySessionID(sessionID string) (entity.Principal, error) {
	if len(sessionID) != 64 {
		return entity.Principal{}, entity.ErrUnauthorized
	}
	key := sessionKey(sessionID)
	session, err := s.repo.GetSessionByID(key)
	if err != nil {
		return entity.Principal{}, entity.ErrUnauthorized
	}

	if !session.ExpiresAt.After(s.now()) {
		_ = s.repo.DeleteSession(key)
		return entity.Principal{}, entity.ErrUnauthorized
	}

	user, err := s.repo.GetUserByID(session.UserID)
	if err != nil {
		return entity.Principal{}, entity.ErrUnauthorized
	}
	return entity.Principal{ID: user.ID, Role: user.Role}, nil
}

func (s *Service) Logout(sessionID string) {
	_ = s.repo.DeleteSession(sessionKey(sessionID))
}

func sessionKey(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
