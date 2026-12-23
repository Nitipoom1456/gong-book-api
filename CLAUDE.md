# Gong Book API: agent guide

The server for the Gong Book app. Tickets are in the Linear project **Gong Book** (team `YEY`); the workflow is the one in the app repo's `CLAUDE.md`: branch name from Linear, PR titled `YEY-<n>: <issue title>` against `main`, unplanned choices under **Decisions**, and the human merges.

`README.md` covers running it. Before a PR, run `task check`.

## Contract

- `api/openapi.yaml` comes first. Edit it, run `task generate`, then write the handler. Never edit `*.gen.go` or `dbgen/`.
- Paths start with `/v1`. Fields are camelCase. An empty field is `null`, never left out, so every property is listed in `required` and a nullable one is typed `[x, "null"]`.
- Times are RFC 3339, UTC, milliseconds. The columns are `timestamptz(3)`.
- Every error is `application/problem+json`: use `httpx.Abort`. Give it a type such as `entitlements/required` when the app must act on it, otherwise `httpx.TypeBlank`.
- `/dev` routes, Apple's callback and RevenueCat's webhook stay out of the contract: the app never calls them.

## Guards

`internal/server` decides them by path, so a new route is covered without doing anything:

- Everything under `/v1/` needs a bearer token, except `/v1/auth/` and `/v1/config/`, which are rate-limited by IP instead, and RevenueCat's webhook, which has a secret of its own.
- `/v1/sync/` and `/v1/uploads/` also need the lifetime entitlement. That check reads only the `entitlements` table.

## Accounts

- A sign-in is a provider and its `sub`, one row of `sign_ins`. An account has at least one, and at most one per provider. Never match on email, and never store one: Apple may hide it.
- Linking adds a sign-in to the account of the bearer token, and never moves one or merges two accounts: a sign-in that has an account is refused (`sign-ins/taken`), and so is a second one from the same provider (`sign-ins/already-linked`). Look for what is in the way before exchanging Apple's code, which works only once, so a retry after a lost answer still gets 200.
- On a route with a bearer token, a bad provider token is a 422. The app takes a 401 as an expired access token and sends the request again.
- A session is one row per device holding hashes of its current and previous refresh token. The previous one still works until the current one is used, because a phone can lose the answer. Any other token for that session ends it.
- Deleting an account deletes the `users` row, and every table with a `user_id` follows through `ON DELETE CASCADE`. Add a new one to `ownedTables` in `migrate_test.go`. Files in object storage do not follow: `internal/account` deletes the user's folder before the row, and keeps the account when that fails, so it can be tried again.
- Tests never call Apple or Google. `accounts_test.go` has a stand-in for both.

## Purchases

- Never grant or revoke from what an event says. An event names users, and `RevenueCat.Refresh` asks RevenueCat what they have. Apart from `/dev`, it is the only writer of `entitlements`.
- It holds the user's row lock while it asks, or a slow old answer could replace a newer one.
- No clear answer changes nothing: a paid user stays paid, and the event is refused so that RevenueCat sends it again. RevenueCat counts only 200 as received.
- A user this server does not know is skipped before asking, because asking creates a customer in RevenueCat.
- Tests never call RevenueCat. `purchases_test.go` has a stand-in.

## Bookstores

- Free users read `/v1/config/stores` without an account, so nothing there may depend on who is asking.
- Read the table on every request: the owner turns a store off with SQL and expects it to be gone at once.
- When the database fails, answer 500, never an empty list. The app takes an empty list as "no stores".
- Never write an affiliate id into this public repository. The `CHECK`s of `bookstores` guard the templates, because nothing else sees an edit made with SQL.

## Photos

- The API never touches a photo. It signs links, and the storage enforces the type and the size because both are in the signature.
- A key is `<userId>/<random>.<type>`. A new photo gets a new key, or other devices would keep the old one.
- `coverPhotoKey` and `spinePhotoKey` are whatever the app pushed. Check that a key is in the caller's folder before signing a link for it.
- `purge` deletes a photo that no row of `books` names. A deleted book still counts until its row is purged. It waits 30 days, because a phone can upload a photo and push the book much later.

## Data

- A synced row's key is `(user_id, id)`, never `id` alone: every user has piles called `main` and `wishlist`. Ids are text made on the device.
- Every query filters on `@user_id`, and an upsert names `(user_id, id)` as its conflict target. `queries/scope_test.go` fails otherwise. Its short list of exceptions is for sign-in, where the user is not known yet, for `purge`, which goes through all users, and for tables that belong to nobody, such as `bookstores`.
- Every write to a synced row sets `server_version = nextval('server_version_seq')` again.
- No foreign keys between synced tables: rows arrive in any order. Only `user_id` references `users`, with `ON DELETE CASCADE`.
- Apart from deleting an account, only `purge` deletes a synced row for good. It raises `users.purged_before` to the newest version it removed, and a pull from an older cursor answers 410 `sync/cursor-expired`. Two rules keep up-to-date devices away from it: the last page moves the cursor to the newest version of any table, and `full=true` lets the pages of a pull from 0 through. A pull reads all of that in one snapshot.
- An edit is kept only when its `updated_at` is later than the row's. `status_events` are append-only, and the only edit to a row of `explore_swipes` is its `deleted_at`, once.
- A push locks the user's row first, so its versions commit in order. Without that, a pull moves its cursor past a row that is still being saved and never sees it.
- Once a migration has been deployed, change the schema with a new one.

## Code

- Each domain folder owns its handler, service and store.
- No comments in hand-written code. Names, types and tests carry the meaning.
- Integration tests use a real Postgres through `dbtest.New`. No mocks of the database.
