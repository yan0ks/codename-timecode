package auth

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

//go:embed schema.sql
var schemaSQL string

type postgresRepository struct {
	db *sql.DB
}

const insertSessionSQL = `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`

func NewPostgres(ctx context.Context, db *sql.DB, legacyPath, viewerPassword, editorPassword string, secureCookies bool) (*Service, error) {
	accounts, err := demoAccounts(viewerPassword, editorPassword)
	if err != nil {
		return nil, err
	}
	err = storage.InitPostgres(ctx, db, schemaSQL, func(tx *sql.Tx) error {
		var empty bool
		if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users)`).Scan(&empty); err != nil {
			return err
		}
		for login, entry := range accounts {
			_, err := tx.ExecContext(ctx, `INSERT INTO users (id, login, role, password_salt, password_hash)
				VALUES ($1, $2, $3, $4, $5) ON CONFLICT (id) DO UPDATE
				SET password_salt = EXCLUDED.password_salt, password_hash = EXCLUDED.password_hash`,
				entry.user.ID, login, entry.user.Role, entry.salt[:], entry.hash)
			if err != nil {
				return err
			}
		}
		if !empty {
			return nil
		}
		sessions, err := loadSessions(legacyPath)
		if err != nil {
			return err
		}
		now := time.Now()
		for key, entry := range sessions {
			if _, exists := accounts[entry.UserID]; !exists || !entry.ExpiresAt.After(now) {
				continue
			}
			if _, err := tx.ExecContext(ctx, insertSessionSQL, key, entry.UserID, entry.ExpiresAt); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return newService(&postgresRepository{db: db}, secureCookies), nil
}

func (r *postgresRepository) account(ctx context.Context, login string) (account, bool, error) {
	var entry account
	var salt []byte
	err := r.db.QueryRowContext(ctx, `SELECT id, role, password_salt, password_hash FROM users WHERE login = $1`, login).
		Scan(&entry.user.ID, &entry.user.Role, &salt, &entry.hash)
	if errors.Is(err, sql.ErrNoRows) {
		return account{}, false, nil
	}
	if err != nil {
		return account{}, false, err
	}
	copy(entry.salt[:], salt)
	return entry, true, nil
}

func (r *postgresRepository) principal(ctx context.Context, key string, now time.Time) (Principal, bool, error) {
	var user Principal
	err := r.db.QueryRowContext(ctx, `SELECT users.id, users.role FROM sessions
		JOIN users ON users.id = sessions.user_id WHERE token_hash = $1 AND expires_at > $2`, key, now).
		Scan(&user.ID, &user.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, false, nil
	}
	return user, err == nil, err
}

func (r *postgresRepository) replace(ctx context.Context, oldKey, key string, active session, now time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = $1 OR expires_at <= $2`, oldKey, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, insertSessionSQL, key, active.UserID, active.ExpiresAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *postgresRepository) revoke(ctx context.Context, key string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = $1`, key)
	return err
}
