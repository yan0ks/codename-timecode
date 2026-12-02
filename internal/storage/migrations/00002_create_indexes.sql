-- +goose Up
CREATE INDEX IF NOT EXISTS sessions_expires_at ON sessions (expires_at);
CREATE INDEX IF NOT EXISTS fragments_video_position ON fragments (video_id, position);

-- +goose Down
DROP INDEX IF EXISTS fragments_video_position;
DROP INDEX IF EXISTS sessions_expires_at;
