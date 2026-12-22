# Gong Book API

The server behind [Gong Book](https://github.com/Nitipoom1456/book-shelved): accounts and sync for people who bought the lifetime unlock. The free app never talks to it.

Go, Gin, Postgres 17. The contract comes first: [`api/openapi.yaml`](api/openapi.yaml) is written by hand and the server types are generated from it.

## Run it

You need Go, Docker and [Task](https://taskfile.dev/installation/).

```sh
task up    # Postgres on 5433, MinIO on 9000 (console on 9001), then the migrations
task dev   # the API on 8080, rebuilt on every save
curl localhost:8080/readyz
```

`.env.example` holds working local settings. Copy it to `.env` to change them.

| Command | Does |
| --- | --- |
| `task check` | Everything CI checks: generated code, lint, tests |
| `task generate` | Rebuilds the code from `openapi.yaml` and `queries/*.sql` |
| `task migrate` | Applies new migrations |
| `task down` | Stops Postgres and MinIO and keeps their data |

## Settings

| Variable | Default | |
| --- | --- | --- |
| `DATABASE_URL` | required | |
| `JWT_SECRET` | required to serve | Signs access tokens, 32 bytes or more (`openssl rand -base64 48`). Changing it signs nobody out: the app refreshes |
| `GOOGLE_CLIENT_IDS` | none | Comma-separated client IDs whose tokens are accepted. Without it, Google sign-in answers 503 |
| `APPLE_*` | none | Six settings, all or none: see below. Without them, Apple sign-in answers 503 |
| `ANDROID_PACKAGE` | `com.filloft.gongbook` | Where Apple's web sign-in returns to on Android |
| `APP_ENV` | `production` | `development`, `staging` or `production` |
| `PORT` | `8080` | |
| `DEV_TOKEN` | none | Turns on `/dev` outside production |
| `TRUSTED_PROXIES` | none | Comma-separated addresses whose `X-Forwarded-For` is believed. Behind a load balancer the rate limit needs it, or every caller shares one address |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | none | Turns on tracing, sent as OTLP over HTTP. The other standard `OTEL_*` variables work too |

## Set up sign-in

**Google.** In the Google Cloud console, create OAuth client IDs for iOS, Android and web. Put the ones that appear as the audience of the ID token in `GOOGLE_CLIENT_IDS`: the web one, which the app passes as its server client ID, and the iOS one if the app does not.

**Apple.** In the Apple developer account:

1. Turn on Sign in with Apple for the app's identifier. That is `APPLE_BUNDLE_ID`.
2. Create a Services ID for Android. That is `APPLE_SERVICES_ID`. Its return URL is `https://<host>/v1/auth/apple/callback`, which is `APPLE_REDIRECT_URL`. Apple accepts only a public HTTPS host.
3. Create a key with Sign in with Apple. Its ID is `APPLE_KEY_ID` and the content of the `.p8` file is `APPLE_PRIVATE_KEY` (line breaks may be written as `\n`).
4. `APPLE_TEAM_ID` is at the top right of the account page.

A person who signs in with Apple on one device and Google on another gets two accounts.

## Switch a test account between free and paid

Outside production, with `DEV_TOKEN` set:

```sh
curl -X POST   -H "X-Dev-Token: local-dev-token" localhost:8080/dev/entitlements/<userId>
curl -X DELETE -H "X-Dev-Token: local-dev-token" localhost:8080/dev/entitlements/<userId>
```

## Sync

The app keeps its own database and this server keeps a copy. Each of books, piles, goals, status events and Explore swipes has one pair of endpoints under `/v1/sync`:

- `POST` sends up to 500 rows changed on the device, 8 MB at most (413 above that: send fewer). All of them are saved or none. Sending the same rows again changes nothing.
- `GET ?cursor=&limit=` returns the rows saved after the cursor, deleted ones included. Each entity has its own cursor.

When two devices edit the same row, the later `updatedAt` wins, by the clock of the device. The loser's push still answers 200, and its next pull brings the row that won. Rows may arrive before the rows they point to.

## Deploy

The image has two commands: no argument serves the API, and `migrate` applies the migrations and exits. Run `migrate` before each new version starts.

```sh
docker build --build-arg VERSION=v0.1.0 --build-arg COMMIT=$(git rev-parse HEAD) -t gong-book-api .
```

## Release the contract

Push a tag such as `v0.1.0`. The release workflow attaches `openapi.yaml` to the GitHub Release, and the app downloads it by tag.

## Layout

```
api/                   the contract and its generator settings
cmd/api/               the entry point
internal/
  api/                 generated from openapi.yaml
  account/             the signed-in user, and deleting them
  auth/                who is calling: Apple, Google, sessions and tokens
  entitlements/        who has paid
  sync/                push and pull for the five synced tables
  server/              puts the routes and guards together
  platform/            config, database, HTTP helpers, logging, tracing
migrations/            goose
queries/               sqlc
```

`uploads`, `config` and `devices` join `internal/` with the cards that need them.
