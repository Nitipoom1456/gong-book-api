-- +goose Up
ALTER TABLE users ADD COLUMN purged_before bigint NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE users DROP COLUMN purged_before;
