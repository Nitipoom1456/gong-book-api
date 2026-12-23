-- name: ListSignIns :many
SELECT * FROM sign_ins WHERE user_id = @user_id ORDER BY provider;

-- name: FindSignInsInTheWay :many
SELECT user_id, subject FROM sign_ins
WHERE provider = @provider AND (subject = @subject OR user_id = @user_id)
ORDER BY user_id = @user_id DESC;

-- name: AddSignIn :exec
INSERT INTO sign_ins (user_id, provider, subject, apple_client_id, apple_refresh_token)
VALUES (@user_id, @provider, @subject, @apple_client_id, @apple_refresh_token);
