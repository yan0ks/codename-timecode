-- +goose Up
CREATE INDEX fragments_video_status_position ON fragments (video_id, status, position);
CREATE INDEX fragments_video_author_position ON fragments (video_id, author_id, position);

-- +goose Down
DROP INDEX fragments_video_author_position;
DROP INDEX fragments_video_status_position;
