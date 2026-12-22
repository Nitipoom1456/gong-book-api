-- +goose Up
ALTER TABLE explore_swipes ADD COLUMN deleted_at timestamptz(3);
CREATE INDEX explore_swipes_purge ON explore_swipes (user_id, deleted_at);
ALTER TABLE books ADD CHECK (updated_at >= 'epoch');
ALTER TABLE piles ADD CHECK (updated_at >= 'epoch');
ALTER TABLE goals ADD CHECK (updated_at >= 'epoch');

-- +goose Down
ALTER TABLE explore_swipes DROP COLUMN deleted_at;
ALTER TABLE books DROP CONSTRAINT books_updated_at_check;
ALTER TABLE piles DROP CONSTRAINT piles_updated_at_check;
ALTER TABLE goals DROP CONSTRAINT goals_updated_at_check;
