package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

type postgresRepository struct {
	db *sql.DB
}

const insertSessionSQL = `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`

func NewPostgres(ctx context.Context, db *sql.DB, legacyPath, viewerPassword, editorPassword string, secureCookies bool) (*Service, error) {
	logins, err := demoLogins(viewerPassword, editorPassword)
	if err != nil {
		return nil, err
	}
	err = storage.SeedPostgres(ctx, db, func(tx *sql.Tx) error {
		var empty bool
		if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users)`).Scan(&empty); err != nil {
			return err
		}
		var rotated []string
		for _, login := range logins {
			var previous passwordDigest
			var salt []byte
			err := tx.QueryRowContext(ctx, `SELECT password_salt, password_hash FROM users WHERE id = $1`, login.role).
				Scan(&salt, &previous.Hash)
			existed := err == nil
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			copy(previous.Salt[:], salt)
			digest, changed, err := previous.refresh(login.password)
			if err != nil {
				return err
			}
			if !changed {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, login, role, password_salt, password_hash)
				VALUES ($1, $2, $3, $4, $5) ON CONFLICT (id) DO UPDATE
				SET password_salt = EXCLUDED.password_salt, password_hash = EXCLUDED.password_hash`,
				login.role, login.role, login.role, digest.Salt[:], digest.Hash); err != nil {
				return err
			}
			if existed {
				rotated = append(rotated, login.role)
			}
		}
		for _, id := range rotated {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
				return err
			}
		}
		if !empty {
			return nil
		}
		return importPostgresSessions(ctx, tx, legacyPath, logins)
	})
	if err != nil {
		return nil, err
	}
	return newService(&postgresRepository{db: db}, secureCookies), nil
}

func importPostgresSessions(ctx context.Context, tx *sql.Tx, path string, logins []demoLogin) error {
	sessions, err := loadSessions(path)
	if err != nil || len(sessions) == 0 {
		return err
	}
	passwords, err := loadSessionPasswords(path)
	if err != nil {
		return err
	}
	matches := make(map[string]bool, len(logins))
	for _, login := range logins {
		if digest, exists := passwords[login.role]; exists {
			matches[login.role] = digest.matches(login.password)
		}
	}
	now := time.Now()
	for key, entry := range sessions {
		if !matches[entry.UserID] || !entry.ExpiresAt.After(now) {
			continue
		}
		if _, err := tx.ExecContext(ctx, insertSessionSQL, key, entry.UserID, entry.ExpiresAt); err != nil {
			return err
		}
	}
	return nil
}

func (r *postgresRepository) account(ctx context.Context, login string) (account, bool, error) {
	var entry account
	var salt []byte
	err := r.db.QueryRowContext(ctx, `SELECT id, role, password_salt, password_hash FROM users WHERE login = $1`, login).
		Scan(&entry.user.ID, &entry.user.Role, &salt, &entry.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return account{}, false, nil
	}
	if err != nil {
		return account{}, false, err
	}
	copy(entry.Salt[:], salt)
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

func (r *postgresRepository) replace(ctx context.Context, oldKey, key string, active session, now time.Time, passwordHash []byte) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var currentUser string
	err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id = $1 AND password_hash = $2 FOR SHARE`,
		active.UserID, passwordHash).Scan(&currentUser)
	if errors.Is(err, sql.ErrNoRows) {
		return errCredentialsChanged
	}
	if err != nil {
		return err
	}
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
