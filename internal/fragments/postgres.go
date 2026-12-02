package fragments

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

type postgresRepository struct {
	db *sql.DB
}

const fragmentColumns = `id, video_id, start_seconds, end_seconds, title, status, author_id`
const insertFragmentSQL = `INSERT INTO fragments (` + fragmentColumns + `) VALUES ($1, $2, $3, $4, $5, $6, $7)`
const selectVideoSQL = `SELECT id, title, url, duration_seconds FROM videos`
const insertVideoSQL = `INSERT INTO videos (id, title, url, duration_seconds) VALUES ($1, $2, $3, $4)`

func OpenPostgresCatalog(ctx context.Context, db *sql.DB, videos []Video, seed []Fragment, legacyPath string) (*Catalog, error) {
	err := storage.SeedPostgres(ctx, db, func(tx *sql.Tx) error {
		added := make(map[string]bool)
		for _, video := range videos {
			result, err := tx.ExecContext(ctx, insertVideoSQL+` ON CONFLICT (id) DO NOTHING`, video.ID, video.Title, video.URL, video.DurationSeconds)
			if err != nil {
				return err
			}
			rows, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if rows == 1 {
				added[video.ID] = true
			}
		}
		if len(added) == 0 {
			return nil
		}
		items, err := loadFragments(seed, legacyPath)
		if err != nil {
			return err
		}
		for _, item := range items {
			if added[item.VideoID] {
				if err := insertFragment(ctx, tx, item); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &Catalog{repo: &postgresRepository{db: db}}, nil
}

func (r *postgresRepository) video(ctx context.Context, id string) (Video, error) {
	return scanVideo(r.db.QueryRowContext(ctx, selectVideoSQL+` WHERE id = $1`, id))
}

func (r *postgresRepository) listVideos(ctx context.Context) ([]Video, error) {
	rows, err := r.db.QueryContext(ctx, selectVideoSQL+` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	videos := make([]Video, 0)
	for rows.Next() {
		video, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		videos = append(videos, video)
	}
	return videos, rows.Err()
}

func (r *postgresRepository) addVideo(ctx context.Context, video Video) error {
	_, err := r.db.ExecContext(ctx, insertVideoSQL, video.ID, video.Title, video.URL, video.DurationSeconds)
	return err
}

func (r *postgresRepository) fragment(ctx context.Context, id string) (Fragment, error) {
	item, err := scanFragment(r.db.QueryRowContext(ctx, `SELECT `+fragmentColumns+` FROM fragments WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Fragment{}, errFragmentNotFound
	}
	return item, err
}

func (r *postgresRepository) list(ctx context.Context, filter fragmentFilter) ([]Fragment, error) {
	return queryFragments(ctx, r.db, filter)
}

func (r *postgresRepository) insert(ctx context.Context, item Fragment) error {
	return insertFragment(ctx, r.db, item)
}

func (r *postgresRepository) change(ctx context.Context, id string, edit fragmentChange) (Fragment, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Fragment{}, err
	}
	defer tx.Rollback()
	var videoID string
	err = tx.QueryRowContext(ctx, `SELECT video_id FROM fragments WHERE id = $1`, id).Scan(&videoID)
	if errors.Is(err, sql.ErrNoRows) {
		return Fragment{}, errFragmentNotFound
	}
	if err != nil {
		return Fragment{}, err
	}
	video, err := scanVideo(tx.QueryRowContext(ctx, selectVideoSQL+` WHERE id = $1 FOR UPDATE`, videoID))
	if err != nil {
		return Fragment{}, err
	}
	items, err := queryFragments(ctx, tx, fragmentFilter{videoID: videoID})
	if err != nil {
		return Fragment{}, err
	}
	for _, item := range items {
		if item.ID != id {
			continue
		}
		updated, err := edit(video, item, items)
		if err != nil {
			return Fragment{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE fragments SET start_seconds = $1, end_seconds = $2,
			title = $3, status = $4 WHERE id = $5`, updated.StartSeconds, updated.EndSeconds, updated.Title, updated.Status, id); err != nil {
			return Fragment{}, err
		}
		if err := tx.Commit(); err != nil {
			return Fragment{}, err
		}
		return updated, nil
	}
	return Fragment{}, errFragmentNotFound
}

func scanVideo(row interface{ Scan(...any) error }) (Video, error) {
	var video Video
	err := row.Scan(&video.ID, &video.Title, &video.URL, &video.DurationSeconds)
	if errors.Is(err, sql.ErrNoRows) {
		return Video{}, ErrVideoNotFound
	}
	return video, err
}

func scanFragment(row interface{ Scan(...any) error }) (Fragment, error) {
	var item Fragment
	err := row.Scan(&item.ID, &item.VideoID, &item.StartSeconds, &item.EndSeconds, &item.Title, &item.Status, &item.AuthorID)
	return item, err
}

func insertFragment(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, item Fragment) error {
	_, err := db.ExecContext(ctx, insertFragmentSQL, item.ID, item.VideoID, item.StartSeconds, item.EndSeconds, item.Title, item.Status, item.AuthorID)
	return err
}

func queryFragments(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, filter fragmentFilter) ([]Fragment, error) {
	query := `SELECT ` + fragmentColumns + ` FROM fragments WHERE video_id = $1`
	args := []any{filter.videoID}
	if filter.status != "" {
		query += ` AND status = $2`
		args = append(args, filter.status)
	}
	if filter.authorID != "" {
		args = append(args, filter.authorID)
		query += ` AND author_id = $` + strconv.Itoa(len(args))
	}
	rows, err := db.QueryContext(ctx, query+` ORDER BY position`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Fragment, 0)
	for rows.Next() {
		item, err := scanFragment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
