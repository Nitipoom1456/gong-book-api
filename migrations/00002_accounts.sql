-- +goose Up
ALTER TABLE users
    ADD COLUMN provider text NOT NULL CHECK (provider IN ('apple', 'google')),
    ADD COLUMN subject text NOT NULL CHECK (subject <> ''),
    ADD COLUMN apple_client_id text,
    ADD COLUMN apple_refresh_token text,
    ADD UNIQUE (provider, subject);

CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    current_hash bytea NOT NULL,
    previous_hash bytea,
    expires_at timestamptz(3) NOT NULL
);
CREATE INDEX sessions_user ON sessions (user_id);

-- +goose Down
DROP TABLE sessions;
ALTER TABLE users
    DROP COLUMN provider,
    DROP COLUMN subject,
    DROP COLUMN apple_client_id,
    DROP COLUMN apple_refresh_token;
