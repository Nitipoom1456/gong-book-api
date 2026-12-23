-- name: LockUser :one
SELECT id FROM users WHERE id = @user_id FOR NO KEY UPDATE;

-- name: LatestVersion :one
SELECT coalesce(max(server_version), 0)::bigint FROM (
    SELECT server_version FROM books WHERE books.user_id = @user_id
    UNION ALL SELECT server_version FROM piles WHERE piles.user_id = @user_id
    UNION ALL SELECT server_version FROM goals WHERE goals.user_id = @user_id
    UNION ALL SELECT server_version FROM status_events WHERE status_events.user_id = @user_id
    UNION ALL SELECT server_version FROM explore_swipes WHERE explore_swipes.user_id = @user_id
) AS versions;

-- name: PushBooks :batchexec
INSERT INTO books AS kept (
    user_id, id, pile_id, title, authors, categories, status, isbn, google_books_id, page_count, cover_url,
    price_paid, purchased_at, added_at, started_at, finished_at, past_reads, rating, note, sort_order,
    height_mm, width_mm, thickness_mm, size_class, spine_color, spine_photo_key, cover_photo_key, spine_finish,
    updated_at, deleted_at
) VALUES (
    @user_id, @id, @pile_id, @title, @authors, @categories, @status, @isbn, @google_books_id, @page_count, @cover_url,
    @price_paid, @purchased_at, @added_at, @started_at, @finished_at, @past_reads, @rating, @note, @sort_order,
    @height_mm, @width_mm, @thickness_mm, @size_class, @spine_color, @spine_photo_key, @cover_photo_key, @spine_finish,
    @updated_at, @deleted_at
)
ON CONFLICT (user_id, id) DO UPDATE SET
    pile_id = excluded.pile_id,
    title = excluded.title,
    authors = excluded.authors,
    categories = excluded.categories,
    status = excluded.status,
    isbn = excluded.isbn,
    google_books_id = excluded.google_books_id,
    page_count = excluded.page_count,
    cover_url = excluded.cover_url,
    price_paid = excluded.price_paid,
    purchased_at = excluded.purchased_at,
    added_at = excluded.added_at,
    started_at = excluded.started_at,
    finished_at = excluded.finished_at,
    past_reads = excluded.past_reads,
    rating = excluded.rating,
    note = excluded.note,
    sort_order = excluded.sort_order,
    height_mm = excluded.height_mm,
    width_mm = excluded.width_mm,
    thickness_mm = excluded.thickness_mm,
    size_class = excluded.size_class,
    spine_color = excluded.spine_color,
    spine_photo_key = excluded.spine_photo_key,
    cover_photo_key = excluded.cover_photo_key,
    spine_finish = excluded.spine_finish,
    updated_at = excluded.updated_at,
    deleted_at = excluded.deleted_at,
    server_version = nextval('server_version_seq')
WHERE kept.updated_at < excluded.updated_at;

-- name: PullBooks :many
SELECT * FROM books
WHERE user_id = @user_id AND server_version > @after
ORDER BY server_version LIMIT @rows;

-- name: PushPiles :batchexec
INSERT INTO piles AS kept (
    user_id, id, name, kind, order_mode, sort_order, spine_finish, created_at, updated_at, deleted_at
) VALUES (
    @user_id, @id, @name, @kind, @order_mode, @sort_order, @spine_finish, @created_at, @updated_at, @deleted_at
)
ON CONFLICT (user_id, id) DO UPDATE SET
    name = excluded.name,
    kind = excluded.kind,
    order_mode = excluded.order_mode,
    sort_order = excluded.sort_order,
    spine_finish = excluded.spine_finish,
    created_at = excluded.created_at,
    updated_at = excluded.updated_at,
    deleted_at = excluded.deleted_at,
    server_version = nextval('server_version_seq')
WHERE kept.updated_at < excluded.updated_at;

-- name: PullPiles :many
SELECT * FROM piles
WHERE user_id = @user_id AND server_version > @after
ORDER BY server_version LIMIT @rows;

-- name: PushGoals :batchexec
INSERT INTO goals AS kept (user_id, id, target_kind, target_value, due_on, created_at, updated_at, deleted_at)
VALUES (@user_id, @id, @target_kind, @target_value, @due_on, @created_at, @updated_at, @deleted_at)
ON CONFLICT (user_id, id) DO UPDATE SET
    target_kind = excluded.target_kind,
    target_value = excluded.target_value,
    due_on = excluded.due_on,
    created_at = excluded.created_at,
    updated_at = excluded.updated_at,
    deleted_at = excluded.deleted_at,
    server_version = nextval('server_version_seq')
WHERE kept.updated_at < excluded.updated_at;

-- name: PullGoals :many
SELECT * FROM goals
WHERE user_id = @user_id AND server_version > @after
ORDER BY server_version LIMIT @rows;

-- name: PushStatusEvents :batchexec
INSERT INTO status_events (user_id, id, book_id, from_status, to_status, occurred_at)
VALUES (@user_id, @id, @book_id, @from_status, @to_status, @occurred_at)
ON CONFLICT (user_id, id) DO NOTHING;

-- name: PullStatusEvents :many
SELECT * FROM status_events
WHERE user_id = @user_id AND server_version > @after
ORDER BY server_version LIMIT @rows;

-- name: PushExploreSwipes :batchexec
INSERT INTO explore_swipes AS kept (user_id, id, book_key, title, authors, direction, reason, swiped_at, deleted_at)
VALUES (@user_id, @id, @book_key, @title, @authors, @direction, @reason, @swiped_at, @deleted_at)
ON CONFLICT (user_id, id) DO UPDATE SET
    deleted_at = excluded.deleted_at,
    server_version = nextval('server_version_seq')
WHERE kept.deleted_at IS NULL AND excluded.deleted_at IS NOT NULL;

-- name: PullExploreSwipes :many
SELECT * FROM explore_swipes
WHERE user_id = @user_id AND server_version > @after
ORDER BY server_version LIMIT @rows;
