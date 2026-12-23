-- name: FindOrCreateUser :one
WITH signed_in AS (
    INSERT INTO sign_ins (user_id, provider, subject, apple_client_id, apple_refresh_token)
    VALUES (@new_id, @provider, @subject, @apple_client_id, @apple_refresh_token)
    ON CONFLICT (provider, subject) DO UPDATE SET
        apple_client_id = excluded.apple_client_id,
        apple_refresh_token = excluded.apple_refresh_token
    RETURNING user_id
), created AS (
    INSERT INTO users (id) SELECT user_id FROM signed_in WHERE user_id = @new_id
)
SELECT user_id FROM signed_in;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = @user_id;
