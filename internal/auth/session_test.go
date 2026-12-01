package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan0ks/codename-timecode/internal/entity"
)

func TestSessionStorageAndRevocation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sessions.json")
	service, err := New(path, "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	service.now = func() time.Time { return now }
	user := entity.Principal{ID: entity.RoleEditor, Role: entity.RoleEditor}
	token, expires, err := service.issue(ctx, user, "")
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]session
	if err := json.Unmarshal(contents, &stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored[token]; ok {
		t.Fatal("repository stored the cookie token")
	}
	sum := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(sum[:])
	if entry, ok := stored[key]; !ok || entry.UserID != user.ID || !entry.ExpiresAt.Equal(expires) || !expires.Equal(now.Add(12*time.Hour)) {
		t.Fatal("session has incorrect expiry or was not stored")
	}
	if err := service.revoke(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := service.lookup(ctx, token); ok || err != nil {
		t.Fatalf("revoked session: active=%v err=%v", ok, err)
	}
	token, expires, err = service.issue(ctx, user, "")
	if err != nil {
		t.Fatal(err)
	}
	now = expires
	if _, ok, err := service.lookup(ctx, token); ok || err != nil {
		t.Fatalf("expired session: active=%v err=%v", ok, err)
	}
}
