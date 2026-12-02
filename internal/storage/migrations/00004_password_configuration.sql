-- +goose Up
ALTER TABLE users
    ADD COLUMN configured_password_salt bytea CHECK (octet_length(configured_password_salt) = 16),
    ADD COLUMN configured_password_hash bytea CHECK (octet_length(configured_password_hash) = 32),
    ADD CHECK ((configured_password_salt IS NULL) = (configured_password_hash IS NULL));

-- +goose Down
ALTER TABLE users
    DROP COLUMN configured_password_salt,
    DROP COLUMN configured_password_hash;
