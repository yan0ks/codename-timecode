package auth

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

type repository interface {
	account(context.Context, string) (account, bool, error)
	principal(context.Context, string, time.Time) (Principal, bool, error)
	replace(context.Context, string, string, session, time.Time, []byte) error
	revoke(context.Context, string) error
}

type jsonRepository struct {
	mu       sync.Mutex
	path     string
	accounts map[string]account
	sessions map[string]session
}

func passwordPath(sessionPath string) string {
	if sessionPath == "" {
		return ""
	}
	return sessionPath + ".credentials"
}

func loadSessionPasswords(sessionPath string) (map[string]passwordDigest, error) {
	var passwords map[string]passwordDigest
	found, err := storage.LoadJSON(passwordPath(sessionPath), &passwords)
	if err != nil {
		return nil, err
	}
	if found && passwords == nil {
		return nil, errors.New("в хранилище хешей паролей ожидался объект")
	}
	return passwords, nil
}

func openJSONRepository(path string, logins []demoLogin) (*jsonRepository, error) {
	sessions, err := loadSessions(path)
	if err != nil {
		return nil, err
	}
	previous, err := loadSessionPasswords(path)
	if err != nil {
		return nil, err
	}
	accounts := make(map[string]account, len(logins))
	passwords := make(map[string]passwordDigest, len(logins))
	initialSessions := len(sessions)
	passwordsChanged := false
	for _, login := range logins {
		digest, changed, err := previous[login.role].refresh(login.password)
		if err != nil {
			return nil, err
		}
		passwords[login.role] = digest
		accounts[login.role] = account{user: Principal{ID: login.role, Role: login.role}, passwordDigest: digest}
		if changed {
			passwordsChanged = true
			for key, active := range sessions {
				if active.UserID == login.role {
					delete(sessions, key)
				}
			}
		}
	}
	ctx := context.Background()
	if len(sessions) != initialSessions {
		if err := storage.SaveJSON(ctx, path, sessions); err != nil {
			return nil, err
		}
	}
	if passwordsChanged {
		if err := storage.SaveJSON(ctx, passwordPath(path), passwords); err != nil {
			return nil, err
		}
	}
	return &jsonRepository{path: path, accounts: accounts, sessions: sessions}, nil
}

func loadSessions(path string) (map[string]session, error) {
	sessions := make(map[string]session)
	if _, err := storage.LoadJSON(path, &sessions); err != nil {
		return nil, err
	}
	if sessions == nil {
		return nil, errors.New("в хранилище сессий ожидался объект")
	}
	return sessions, nil
}

func (r *jsonRepository) account(ctx context.Context, login string) (account, bool, error) {
	entry, exists := r.accounts[login]
	return entry, exists, ctx.Err()
}

func (r *jsonRepository) principal(ctx context.Context, key string, now time.Time) (Principal, bool, error) {
	r.mu.Lock()
	active, exists := r.sessions[key]
	r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Principal{}, false, err
	}
	if !exists || !active.ExpiresAt.After(now) {
		return Principal{}, false, nil
	}
	entry, exists := r.accounts[active.UserID]
	return entry.user, exists, nil
}

func (r *jsonRepository) replace(ctx context.Context, oldKey, key string, active session, now time.Time, _ []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := make(map[string]session, len(r.sessions)+1)
	for storedKey, item := range r.sessions {
		if storedKey != oldKey && item.ExpiresAt.After(now) {
			next[storedKey] = item
		}
	}
	next[key] = active
	return r.save(ctx, next)
}

func (r *jsonRepository) revoke(ctx context.Context, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.sessions[key]; !exists {
		return nil
	}
	next := maps.Clone(r.sessions)
	delete(next, key)
	return r.save(ctx, next)
}

func (r *jsonRepository) save(ctx context.Context, next map[string]session) error {
	if err := storage.SaveJSON(ctx, r.path, next); err != nil {
		return err
	}
	r.sessions = next
	return nil
}
