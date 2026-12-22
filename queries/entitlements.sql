-- name: HasEntitlement :one
SELECT EXISTS (
    SELECT 1 FROM entitlements WHERE user_id = @user_id AND name = @name
);

-- name: GrantEntitlement :exec
INSERT INTO entitlements (user_id, name) VALUES (@user_id, @name)
ON CONFLICT (user_id, name) DO NOTHING;

-- name: RevokeEntitlement :exec
DELETE FROM entitlements WHERE user_id = @user_id AND name = @name;
