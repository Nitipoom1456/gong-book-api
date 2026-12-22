-- name: StartSession :exec
INSERT INTO sessions (user_id, id, current_hash, expires_at)
VALUES (@user_id, @id, @current_hash, @expires_at);

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE user_id = @user_id AND expires_at <= @now;

-- name: RotateSession :one
UPDATE sessions SET
    previous_hash = CASE WHEN current_hash = @presented_hash THEN current_hash ELSE previous_hash END,
    current_hash = @next_hash,
    expires_at = @expires_at
WHERE id = @id AND expires_at > @now AND @presented_hash IN (current_hash, previous_hash)
RETURNING user_id;

-- name: EndSession :exec
DELETE FROM sessions WHERE id = @id;
