-- name: FindOrCreateUser :one
INSERT INTO users (id, provider, subject, apple_client_id, apple_refresh_token)
VALUES (@new_id, @provider, @subject, @apple_client_id, @apple_refresh_token)
ON CONFLICT (provider, subject) DO UPDATE SET
    apple_client_id = excluded.apple_client_id,
    apple_refresh_token = excluded.apple_refresh_token
RETURNING id;

-- name: GetUser :one
SELECT * FROM users WHERE id = @user_id;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = @user_id;
