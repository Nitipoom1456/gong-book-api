# Gong Book API: agent guide

The server for the Gong Book app. Tickets are in the Linear project **Gong Book** (team `YEY`); the workflow is the one in the app repo's `CLAUDE.md`: branch name from Linear, PR titled `YEY-<n>: <issue title>` against `main`, unplanned choices under **Decisions**, and the human merges.

`README.md` covers running it. Before a PR, run `task check`.

## Contract

- `api/openapi.yaml` comes first. Edit it, run `task generate`, then write the handler. Never edit `*.gen.go` or `dbgen/`.
- Paths start with `/v1`. Fields are camelCase. An empty field is `null`, never left out, so every property is listed in `required` and a nullable one is typed `[x, "null"]`.
- Times are RFC 3339, UTC, milliseconds. The columns are `timestamptz(3)`.
- Every error is `application/problem+json`: use `httpx.Abort`. Give it a type such as `entitlements/required` when the app must act on it, otherwise `httpx.TypeBlank`.
- `/dev` routes stay out of the contract.

## Guards

`internal/server` decides them by path, so a new route is covered without doing anything:

- Everything under `/v1/` needs a bearer token, except `/v1/auth/`, which is rate-limited by IP instead.
- `/v1/sync/` and `/v1/uploads/` also need the lifetime entitlement. That check reads only the `entitlements` table.

## Data

- A synced row's key is `(user_id, id)`, never `id` alone: every user has piles called `main` and `wishlist`. Ids are text made on the device.
- Every query filters on `@user_id`, and an upsert names `(user_id, id)` as its conflict target. `queries/scope_test.go` fails otherwise.
- Every write to a synced row sets `server_version = nextval('server_version_seq')` again.
- No foreign keys between synced tables: rows arrive in any order. Only `user_id` references `users`, with `ON DELETE CASCADE`.
- `status_events` and `explore_swipes` are append-only.
- Once a migration has been deployed, change the schema with a new one.

## Code

- Each domain folder owns its handler, service and store.
- No comments in hand-written code. Names, types and tests carry the meaning.
- Integration tests use a real Postgres through `dbtest.New`. No mocks of the database.
