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

CREATE INDEX IF NOT EXISTS fragments_video_position ON fragments (video_id, position);
