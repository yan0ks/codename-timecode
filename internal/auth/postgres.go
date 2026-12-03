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
const insertPersonalAccountSQL = `INSERT INTO users (id, login, role, password_salt, password_hash)
	VALUES ($1, $1, $2, $3, $4) ON CONFLICT DO NOTHING`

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
		var legacy map[string]credentials
		if empty {
			var err error
			legacy, err = loadSessionPasswords(legacyPath)
			if err != nil {
				return err
			}
		}
		var rotated []string
		importVersions := make(map[string]uint64, len(logins))
		for _, login := range logins {
			var previous credentials
			var salt, configuredSalt, configuredHash []byte
			err := tx.QueryRowContext(ctx, `SELECT password_salt, password_hash, configured_password_salt, configured_password_hash
				FROM users WHERE id = $1 FOR UPDATE`, login.role).
				Scan(&salt, &previous.Hash, &configuredSalt, &configuredHash)
			existed := err == nil
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			copy(previous.Salt[:], salt)
			if len(configuredHash) != 0 {
				previous.Configured = &passwordDigest{Hash: configuredHash}
				copy(previous.Configured.Salt[:], configuredSalt)
			}
			if !existed {
				previous = legacy[login.role]
			}
			updated, changed, err := previous.syncConfigured(login.password)
			if err != nil {
				return err
			}
			if existed && !changed {
				continue
			}
			var baselineSalt, baselineHash any
			if updated.Configured != nil {
				baselineSalt, baselineHash = updated.Configured.Salt[:], updated.Configured.Hash
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, login, role, password_salt, password_hash,
					configured_password_salt, configured_password_hash)
				VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (id) DO UPDATE
				SET password_salt = EXCLUDED.password_salt, password_hash = EXCLUDED.password_hash,
					configured_password_salt = EXCLUDED.configured_password_salt,
					configured_password_hash = EXCLUDED.configured_password_hash`,
				login.role, login.role, login.role, updated.Salt[:], updated.Hash, baselineSalt, baselineHash); err != nil {
				return err
			}
			if existed {
				rotated = append(rotated, login.role)
			} else if !changed {
				importVersions[login.role] = updated.Version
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
		for login, stored := range legacy {
			if !validPersonalLogin(login) {
				continue
			}
			if _, err := tx.ExecContext(ctx, insertPersonalAccountSQL, login, RoleViewer, stored.Salt[:], stored.Hash); err != nil {
				return err
			}
			importVersions[login] = stored.Version
		}
		return importPostgresSessions(ctx, tx, legacyPath, importVersions)
	})
	if err != nil {
		return nil, err
	}
	return newService(&postgresRepository{db: db}, secureCookies), nil
}

func importPostgresSessions(ctx context.Context, tx *sql.Tx, path string, versions map[string]uint64) error {
	sessions, err := loadSessions(path)
	if err != nil || len(sessions) == 0 {
		return err
	}
	now := time.Now()
	for key, entry := range sessions {
		if version, ok := versions[entry.UserID]; !ok || version != entry.Version || !entry.ExpiresAt.After(now) {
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

func (r *postgresRepository) createAccount(ctx context.Context, entry account) error {
	result, err := r.db.ExecContext(ctx, insertPersonalAccountSQL, entry.user.ID, entry.user.Role, entry.Salt[:], entry.Hash)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err == nil && inserted == 0 {
		return errAccountExists
	}
	return err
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

func (r *postgresRepository) changePassword(ctx context.Context, expected account, key string, now time.Time, digest passwordDigest) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `UPDATE users SET
		configured_password_salt = CASE WHEN $7 THEN COALESCE(configured_password_salt, password_salt) ELSE NULL END,
		configured_password_hash = CASE WHEN $7 THEN COALESCE(configured_password_hash, password_hash) ELSE NULL END,
		password_salt = $1, password_hash = $2
		WHERE id = $3 AND password_hash = $4 AND EXISTS (
			SELECT 1 FROM sessions WHERE token_hash = $5 AND user_id = $3 AND expires_at > $6
		)
		RETURNING id`, digest.Salt[:], digest.Hash, expected.user.ID, expected.Hash, key, now, !IsPersonal(expected.user)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errCredentialsChanged
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}
