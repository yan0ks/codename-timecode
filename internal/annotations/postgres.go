package annotations

import (
	"context"
	"database/sql"
	"errors"

	"github.com/yan0ks/codename-timecode/internal/fragments"
)

type postgresRepository struct {
	db *sql.DB
}

func NewPostgres(db *sql.DB, catalog *fragments.Catalog) *Service {
	return &Service{repo: &postgresRepository{db: db}, catalog: catalog}
}

const bookmarkColumns = `id, video_id, start_seconds, end_seconds, title, note_text, share_hash IS NOT NULL,
    owner_id, COALESCE(question_id, ''), COALESCE(question_start_seconds, 0), COALESCE(question_end_seconds, 0),
    COALESCE(question_text, ''), COALESCE(question_answer, '')`
const questionColumns = `question_id, video_id, question_start_seconds, question_end_seconds,
    owner_id, question_text, COALESCE(question_answer, '')`

func (r *postgresRepository) bookmarks(ctx context.Context, videoID, owner string) ([]Bookmark, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+bookmarkColumns+` FROM video_bookmarks
        WHERE video_id = $1 AND owner_id = $2 ORDER BY start_seconds, id`, videoID, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Bookmark, 0)
	for rows.Next() {
		item, err := scanBookmark(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *postgresRepository) bookmark(ctx context.Context, id, owner string) (Bookmark, error) {
	return scanBookmark(r.db.QueryRowContext(ctx, `SELECT `+bookmarkColumns+` FROM video_bookmarks
        WHERE id = $1 AND owner_id = $2`, id, owner))
}

func (r *postgresRepository) create(ctx context.Context, id, owner string, item Snapshot) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO video_bookmarks
        (id, video_id, owner_id, start_seconds, end_seconds, title, note_text)
        VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, item.VideoID, owner, item.StartSeconds, item.EndSeconds, item.Title, item.Text)
	return err
}

func (r *postgresRepository) update(ctx context.Context, id, owner string, item Snapshot) (Bookmark, error) {
	return scanBookmark(r.db.QueryRowContext(ctx, `UPDATE video_bookmarks
        SET start_seconds = $3, end_seconds = $4, title = $5, note_text = $6
        WHERE id = $1 AND owner_id = $2 RETURNING `+bookmarkColumns,
		id, owner, item.StartSeconds, item.EndSeconds, item.Title, item.Text))
}

func (r *postgresRepository) remove(ctx context.Context, id, owner string) error {
	return requireChange(r.db.ExecContext(ctx, `DELETE FROM video_bookmarks WHERE id = $1 AND owner_id = $2`, id, owner))
}

func (r *postgresRepository) setShare(ctx context.Context, id, owner, key string) error {
	if key == "" {
		return requireChange(r.db.ExecContext(ctx, `UPDATE video_bookmarks SET share_hash = NULL,
            share_start_seconds = NULL, share_end_seconds = NULL, share_title = NULL, share_text = NULL
            WHERE id = $1 AND owner_id = $2`, id, owner))
	}
	return requireChange(r.db.ExecContext(ctx, `UPDATE video_bookmarks SET
        share_hash = $3, share_start_seconds = start_seconds, share_end_seconds = end_seconds,
        share_title = title, share_text = note_text WHERE id = $1 AND owner_id = $2`, id, owner, key))
}

func (r *postgresRepository) shared(ctx context.Context, key string) (Snapshot, error) {
	var item Snapshot
	err := r.db.QueryRowContext(ctx, `SELECT video_id, share_start_seconds, share_end_seconds, share_title, share_text
        FROM video_bookmarks WHERE share_hash = $1`, key).Scan(
		&item.VideoID, &item.StartSeconds, &item.EndSeconds, &item.Title, &item.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, errSharedNotFound
	}
	return item, err
}

func (r *postgresRepository) createQuestion(ctx context.Context, id, owner, text string) (Question, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Question{}, err
	}
	defer tx.Rollback()

	var existing sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT question_id FROM video_bookmarks
        WHERE id = $1 AND owner_id = $2 FOR UPDATE`, id, owner).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		return Question{}, errBookmarkNotFound
	}
	if err != nil {
		return Question{}, err
	}
	if existing.Valid {
		return Question{}, errQuestionExists
	}
	questionID, err := randomHex(16)
	if err != nil {
		return Question{}, err
	}
	item, err := scanQuestion(tx.QueryRowContext(ctx, `UPDATE video_bookmarks
        SET question_id = $3, question_start_seconds = start_seconds, question_end_seconds = end_seconds, question_text = $4
        WHERE id = $1 AND owner_id = $2 RETURNING `+questionColumns, id, owner, questionID, text))
	if err != nil {
		return Question{}, err
	}
	return item, tx.Commit()
}

func (r *postgresRepository) removeQuestion(ctx context.Context, id, owner string) error {
	return requireChange(r.db.ExecContext(ctx, `UPDATE video_bookmarks SET
        question_id = NULL, question_start_seconds = NULL, question_end_seconds = NULL,
        question_text = NULL, question_answer = NULL WHERE id = $1 AND owner_id = $2`, id, owner))
}

func (r *postgresRepository) questions(ctx context.Context, videoID string) ([]Question, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+questionColumns+` FROM video_bookmarks
        WHERE video_id = $1 AND question_id IS NOT NULL ORDER BY question_start_seconds, question_id`, videoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Question, 0)
	for rows.Next() {
		item, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *postgresRepository) answer(ctx context.Context, id, text string) (Question, error) {
	return scanQuestion(r.db.QueryRowContext(ctx, `UPDATE video_bookmarks SET question_answer = $2
        WHERE question_id = $1 RETURNING `+questionColumns, id, text))
}

type scanner interface {
	Scan(...any) error
}

func scanBookmark(row scanner) (Bookmark, error) {
	var item Bookmark
	var question Question
	err := row.Scan(&item.ID, &item.VideoID, &item.StartSeconds, &item.EndSeconds, &item.Title, &item.Text, &item.Shared,
		&question.AuthorID, &question.ID, &question.StartSeconds, &question.EndSeconds, &question.Text, &question.Answer)
	if errors.Is(err, sql.ErrNoRows) {
		return Bookmark{}, errBookmarkNotFound
	}
	if question.ID != "" {
		question.VideoID = item.VideoID
		item.Question = &question
	}
	return item, err
}

func scanQuestion(row scanner) (Question, error) {
	var item Question
	err := row.Scan(&item.ID, &item.VideoID, &item.StartSeconds, &item.EndSeconds, &item.AuthorID, &item.Text, &item.Answer)
	if errors.Is(err, sql.ErrNoRows) {
		return Question{}, errQuestionNotFound
	}
	return item, err
}

func requireChange(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return errBookmarkNotFound
	}
	return nil
}
