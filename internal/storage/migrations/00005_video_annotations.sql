-- +goose Up
CREATE TABLE video_bookmarks (
    id text PRIMARY KEY,
    video_id text NOT NULL REFERENCES videos (id),
    owner_id text NOT NULL REFERENCES users (id),
    start_seconds integer NOT NULL CHECK (start_seconds >= 0),
    end_seconds integer NOT NULL CHECK (end_seconds > start_seconds),
    title text NOT NULL CHECK (octet_length(title) BETWEEN 1 AND 160),
    note_text text NOT NULL CHECK (octet_length(note_text) <= 1000),
    share_hash text UNIQUE CHECK (length(share_hash) = 64),
    share_start_seconds integer,
    share_end_seconds integer,
    share_title text,
    share_text text,
    question_id text UNIQUE,
    question_start_seconds integer,
    question_end_seconds integer,
    question_text text CHECK (octet_length(question_text) BETWEEN 1 AND 500),
    question_answer text CHECK (octet_length(question_answer) BETWEEN 1 AND 1000),
    CHECK (num_nonnulls(share_hash, share_start_seconds, share_end_seconds, share_title, share_text) IN (0, 5)),
    CHECK (num_nonnulls(question_id, question_start_seconds, question_end_seconds, question_text) IN (0, 4)),
    CHECK (question_answer IS NULL OR question_id IS NOT NULL)
);

CREATE INDEX video_bookmarks_owner_list_idx ON video_bookmarks (video_id, owner_id, start_seconds, id);
CREATE INDEX video_bookmarks_question_list_idx ON video_bookmarks (video_id, question_start_seconds, question_id)
    WHERE question_id IS NOT NULL;

-- +goose Down
DROP TABLE video_bookmarks;
