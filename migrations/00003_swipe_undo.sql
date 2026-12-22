-- +goose Up
ALTER TABLE explore_swipes ADD COLUMN deleted_at timestamptz(3);
CREATE INDEX explore_swipes_purge ON explore_swipes (user_id, deleted_at);

-- +goose Down
ALTER TABLE explore_swipes DROP COLUMN deleted_at;
