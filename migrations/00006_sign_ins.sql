-- +goose Up
CREATE TABLE sign_ins (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider text NOT NULL CHECK (provider IN ('apple', 'google')),
    subject text NOT NULL CHECK (subject <> ''),
    apple_client_id text,
    apple_refresh_token text,
    PRIMARY KEY (provider, subject),
    UNIQUE (user_id, provider)
);
INSERT INTO sign_ins (user_id, provider, subject, apple_client_id, apple_refresh_token)
SELECT id, provider, subject, apple_client_id, apple_refresh_token FROM users;
ALTER TABLE users
    DROP COLUMN provider,
    DROP COLUMN subject,
    DROP COLUMN apple_client_id,
    DROP COLUMN apple_refresh_token;

-- +goose Down
ALTER TABLE users
    ADD COLUMN provider text CHECK (provider IN ('apple', 'google')),
    ADD COLUMN subject text CHECK (subject <> ''),
    ADD COLUMN apple_client_id text,
    ADD COLUMN apple_refresh_token text,
    ADD UNIQUE (provider, subject);
UPDATE users SET
    provider = kept.provider,
    subject = kept.subject,
    apple_client_id = kept.apple_client_id,
    apple_refresh_token = kept.apple_refresh_token
FROM (SELECT DISTINCT ON (user_id) * FROM sign_ins ORDER BY user_id, provider) AS kept
WHERE users.id = kept.user_id;
ALTER TABLE users
    ALTER COLUMN provider SET NOT NULL,
    ALTER COLUMN subject SET NOT NULL;
DROP TABLE sign_ins;
