-- +goose Up
ALTER TABLE books ADD COLUMN cover_photo_key text;

-- +goose Down
ALTER TABLE books DROP COLUMN cover_photo_key;
