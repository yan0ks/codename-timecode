package auth

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

type repository interface {
	account(context.Context, string) (account, bool, error)
	createAccount(context.Context, account) error
	principal(context.Context, string, time.Time) (Principal, bool, error)
	replace(context.Context, string, string, session, time.Time, []byte) error
	changePassword(context.Context, account, string, time.Time, passwordDigest) error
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

func loadSessionPasswords(sessionPath string) (map[string]credentials, error) {
	var passwords map[string]credentials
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
	accounts := make(map[string]account, len(previous)+len(logins))
	for login, stored := range previous {
		if validPersonalLogin(login) {
			accounts[login] = account{user: Principal{ID: login, Role: RoleViewer}, credentials: stored}
		}
	}
	passwordsChanged := false
	for _, login := range logins {
		updated, changed, err := previous[login.role].syncConfigured(login.password)
		if err != nil {
			return nil, err
		}
		accounts[login.role] = account{user: Principal{ID: login.role, Role: login.role}, credentials: updated}
		passwordsChanged = passwordsChanged || changed
	}
	repo := &jsonRepository{path: path, accounts: accounts, sessions: sessions}
	if passwordsChanged {
		if err := repo.saveAccountPasswords(context.Background(), accounts); err != nil {
			return nil, err
		}
	}
	return repo, nil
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
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, exists := r.accounts[login]
	return entry, exists, ctx.Err()
}

func (r *jsonRepository) createAccount(ctx context.Context, entry account) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.accounts[entry.user.ID]; exists {
		return errAccountExists
	}
	return r.saveAccount(ctx, entry)
}

func (r *jsonRepository) principal(ctx context.Context, key string, now time.Time) (Principal, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Principal{}, false, err
	}
	active := r.sessions[key]
	entry, exists := r.accounts[active.UserID]
	if !exists || !active.ExpiresAt.After(now) || active.Version != entry.Version {
		return Principal{}, false, nil
	}
	return entry.user, true, nil
}

func (r *jsonRepository) replace(ctx context.Context, oldKey, key string, active session, now time.Time, passwordHash []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, exists := r.accounts[active.UserID]
	if !exists || !bytes.Equal(entry.Hash, passwordHash) {
		return errCredentialsChanged
	}
	active.Version = entry.Version
	next := make(map[string]session, len(r.sessions)+1)
	for storedKey, item := range r.sessions {
		if storedKey != oldKey && item.ExpiresAt.After(now) && item.Version == r.accounts[item.UserID].Version {
			next[storedKey] = item
		}
	}
	next[key] = active
	return r.save(ctx, next)
}

func (r *jsonRepository) changePassword(ctx context.Context, expected account, key string, now time.Time, digest passwordDigest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := expected.user.ID
	entry := r.accounts[id]
	active := r.sessions[key]
	if active.UserID != id || !active.ExpiresAt.After(now) || active.Version != entry.Version || !bytes.Equal(entry.Hash, expected.Hash) {
		return errCredentialsChanged
	}
	entry.credentials = entry.credentials.withPassword(digest, !IsPersonal(entry.user))
	return r.saveAccount(ctx, entry)
}

func (r *jsonRepository) saveAccount(ctx context.Context, entry account) error {
	next := maps.Clone(r.accounts)
	next[entry.user.ID] = entry
	if err := r.saveAccountPasswords(ctx, next); err != nil {
		return err
	}
	r.accounts = next
	return nil
}

func (r *jsonRepository) saveAccountPasswords(ctx context.Context, accounts map[string]account) error {
	passwords := make(map[string]credentials, len(accounts))
	for id, entry := range accounts {
		passwords[id] = entry.credentials
	}
	return storage.SaveJSON(ctx, passwordPath(r.path), passwords)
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
