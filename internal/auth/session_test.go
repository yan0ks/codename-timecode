package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/yan0ks/codename-timecode/internal/entity"
)

func TestSessionStorageAndRevocation(t *testing.T) {
	repo := NewMemoryRepo()
	service := NewService(repo)
	now := time.Unix(1700000000, 0)
	service.now = func() time.Time { return now }
	_, token, err := service.Login("editor", "editor")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetSessionByID(token); err == nil {
		t.Fatal("repository stored the cookie token")
	}
	sum := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(sum[:])
	session, err := repo.GetSessionByID(key)
	if err != nil || !session.ExpiresAt.Equal(now.Add(12*time.Hour)) {
		t.Fatalf("session has incorrect expiry or was not stored: %v", err)
	}
	service.Logout(token)
	if _, err := service.GetUserBySessionID(token); !errors.Is(err, entity.ErrUnauthorized) {
		t.Fatalf("revoked session: %v", err)
	}
	_, token, err = service.Login("editor", "editor")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(12 * time.Hour)
	if _, err := service.GetUserBySessionID(token); !errors.Is(err, entity.ErrUnauthorized) {
		t.Fatalf("expired session: %v", err)
	}
}
