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
	replace(context.Context, string, string, session, time.Time) error
	revoke(context.Context, string) error
}

type jsonRepository struct {
	mu       sync.Mutex
	path     string
	accounts map[string]account
	sessions map[string]session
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

func (r *jsonRepository) replace(ctx context.Context, oldKey, key string, active session, now time.Time) error {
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
