-- +goose Up
CREATE SEQUENCE server_version_seq;

CREATE TABLE users (
    id uuid PRIMARY KEY,
    created_at timestamptz(3) NOT NULL DEFAULT now()
);

CREATE TABLE entitlements (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name text NOT NULL CHECK (name IN ('lifetime')),
    granted_at timestamptz(3) NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, name)
);

CREATE TABLE piles (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 64),
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('dong', 'wish')),
    order_mode text NOT NULL CHECK (order_mode IN ('default', 'custom')),
    sort_order integer NOT NULL,
    created_at timestamptz(3) NOT NULL,
    updated_at timestamptz(3) NOT NULL,
    deleted_at timestamptz(3),
    server_version bigint NOT NULL DEFAULT nextval('server_version_seq'),
    PRIMARY KEY (user_id, id)
);
CREATE INDEX piles_pull ON piles (user_id, server_version);
CREATE INDEX piles_purge ON piles (user_id, deleted_at);

CREATE TABLE books (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 64),
    pile_id text NOT NULL,
    title text NOT NULL,
    authors text[] NOT NULL DEFAULT '{}',
    categories text[] NOT NULL DEFAULT '{}',
    status text NOT NULL CHECK (status IN ('wish', 'dong', 'reading', 'finished', 'dnf')),
    isbn text,
    google_books_id text,
    page_count integer,
    cover_url text,
    price_paid double precision,
    purchased_at timestamptz(3),
    added_at timestamptz(3) NOT NULL,
    started_at timestamptz(3),
    finished_at timestamptz(3),
    past_reads jsonb NOT NULL DEFAULT '[]',
    rating smallint CHECK (rating BETWEEN 1 AND 5),
    note text,
    sort_order integer,
    height_mm double precision,
    width_mm double precision,
    thickness_mm double precision,
    size_class text CHECK (size_class IN ('pocket', 'a5', 'b5', 'large')),
    spine_color bigint,
    spine_photo_key text,
    updated_at timestamptz(3) NOT NULL,
    deleted_at timestamptz(3),
    server_version bigint NOT NULL DEFAULT nextval('server_version_seq'),
    PRIMARY KEY (user_id, id)
);
CREATE INDEX books_pull ON books (user_id, server_version);
CREATE INDEX books_purge ON books (user_id, deleted_at);
CREATE INDEX books_pile ON books (user_id, pile_id);

CREATE TABLE goals (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 64),
    target_kind text NOT NULL CHECK (target_kind IN ('books', 'height_cm')),
    target_value double precision NOT NULL CHECK (target_value >= 0),
    due_on date NOT NULL,
    created_at timestamptz(3) NOT NULL,
    updated_at timestamptz(3) NOT NULL,
    deleted_at timestamptz(3),
    server_version bigint NOT NULL DEFAULT nextval('server_version_seq'),
    PRIMARY KEY (user_id, id)
);
CREATE INDEX goals_pull ON goals (user_id, server_version);
CREATE INDEX goals_purge ON goals (user_id, deleted_at);

CREATE TABLE status_events (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 64),
    book_id text NOT NULL,
    from_status text CHECK (from_status IN ('wish', 'dong', 'reading', 'finished', 'dnf')),
    to_status text NOT NULL CHECK (to_status IN ('wish', 'dong', 'reading', 'finished', 'dnf')),
    occurred_at timestamptz(3) NOT NULL,
    server_version bigint NOT NULL DEFAULT nextval('server_version_seq'),
    PRIMARY KEY (user_id, id)
);
CREATE INDEX status_events_pull ON status_events (user_id, server_version);
CREATE INDEX status_events_book ON status_events (user_id, book_id);

CREATE TABLE explore_swipes (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 64),
    book_key text NOT NULL,
    title text NOT NULL,
    authors text[] NOT NULL DEFAULT '{}',
    direction text NOT NULL CHECK (direction IN ('right', 'left', 'up')),
    reason text,
    swiped_at timestamptz(3) NOT NULL,
    server_version bigint NOT NULL DEFAULT nextval('server_version_seq'),
    PRIMARY KEY (user_id, id)
);
CREATE INDEX explore_swipes_pull ON explore_swipes (user_id, server_version);

-- +goose Down
DROP TABLE explore_swipes, status_events, goals, books, piles, entitlements, users;
DROP SEQUENCE server_version_seq;
