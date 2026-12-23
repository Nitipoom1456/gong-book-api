-- +goose Up
ALTER TABLE books ADD COLUMN spine_finish text;
ALTER TABLE piles ADD COLUMN spine_finish text;

-- +goose Down
ALTER TABLE piles DROP COLUMN spine_finish;
ALTER TABLE books DROP COLUMN spine_finish;
