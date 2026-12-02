-- +goose Up
CREATE TABLE IF NOT EXISTS users (
    id text PRIMARY KEY,
    login text NOT NULL UNIQUE,
    role text NOT NULL CHECK (role IN ('viewer', 'editor')),
    password_salt bytea NOT NULL CHECK (octet_length(password_salt) = 16),
    password_hash bytea NOT NULL CHECK (octet_length(password_hash) = 32)
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash text PRIMARY KEY CHECK (length(token_hash) = 64),
    user_id text NOT NULL REFERENCES users (id),
    expires_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS videos (
    id text PRIMARY KEY,
    title text NOT NULL,
    url text NOT NULL,
    duration_seconds integer NOT NULL CHECK (duration_seconds > 0)
);

CREATE TABLE IF NOT EXISTS fragments (
    id text PRIMARY KEY,
    video_id text NOT NULL REFERENCES videos (id),
    start_seconds integer NOT NULL CHECK (start_seconds >= 0),
    end_seconds integer NOT NULL CHECK (end_seconds > start_seconds),
    title text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'published', 'rejected', 'withdrawn')),
    author_id text NOT NULL,
    position bigint GENERATED ALWAYS AS IDENTITY
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    RAISE EXCEPTION 'The baseline migration also adopts existing tables. Restore a backup to roll it back.';
END;
$$;
-- +goose StatementEnd
