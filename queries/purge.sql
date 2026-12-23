-- name: ListUsers :many
SELECT id FROM users ORDER BY id;

-- name: PurgeBooks :many
DELETE FROM books WHERE books.user_id = @user_id AND books.id IN (
    SELECT doomed.id FROM books AS doomed
    WHERE doomed.user_id = @user_id AND doomed.deleted_at < @before::timestamptz LIMIT @rows
) RETURNING server_version;

-- name: PurgePiles :many
DELETE FROM piles WHERE piles.user_id = @user_id AND piles.id IN (
    SELECT doomed.id FROM piles AS doomed
    WHERE doomed.user_id = @user_id AND doomed.deleted_at < @before::timestamptz LIMIT @rows
) RETURNING server_version;

-- name: PurgeGoals :many
DELETE FROM goals WHERE goals.user_id = @user_id AND goals.id IN (
    SELECT doomed.id FROM goals AS doomed
    WHERE doomed.user_id = @user_id AND doomed.deleted_at < @before::timestamptz LIMIT @rows
) RETURNING server_version;

-- name: PurgeExploreSwipes :many
DELETE FROM explore_swipes WHERE explore_swipes.user_id = @user_id AND explore_swipes.id IN (
    SELECT doomed.id FROM explore_swipes AS doomed
    WHERE doomed.user_id = @user_id AND doomed.deleted_at < @before::timestamptz LIMIT @rows
) RETURNING server_version;

-- name: PurgeStatusEvents :many
DELETE FROM status_events WHERE status_events.user_id = @user_id AND status_events.id IN (
    SELECT doomed.id FROM status_events AS doomed
    WHERE doomed.user_id = @user_id AND doomed.occurred_at < @before::timestamptz
        AND NOT EXISTS (SELECT FROM books WHERE books.user_id = @user_id AND books.id = doomed.book_id)
    LIMIT @rows
) RETURNING server_version;

-- name: RaisePurgedBefore :exec
UPDATE users SET purged_before = greatest(purged_before, @version::bigint) WHERE id = @user_id;

-- name: PurgedBefore :one
SELECT purged_before FROM users WHERE id = @user_id;

-- name: PhotosInUse :many
SELECT photo::text FROM books, unnest(ARRAY[cover_photo_key, spine_photo_key]) AS photo
WHERE user_id = @user_id AND photo IS NOT NULL;
