# Gong Book API

The server behind [Gong Book](https://github.com/Nitipoom1456/book-shelved): accounts and sync for people who bought the lifetime unlock. The free app only asks it for the list of bookstores.

Go, Gin, Postgres 17. The contract comes first: [`api/openapi.yaml`](api/openapi.yaml) is written by hand and the server types are generated from it.

## Run it

You need Go, Docker and [Task](https://taskfile.dev/installation/).

```sh
task up    # Postgres on 5433, MinIO on 9000 (console on 9001), its bucket, then the migrations
task dev   # the API on 8080, rebuilt on every save
curl localhost:8080/readyz
```

`.env.example` holds working local settings. Copy it to `.env` to change them.

| Command | Does |
| --- | --- |
| `task check` | Everything CI checks: generated code, lint, tests |
| `task generate` | Rebuilds the code from `openapi.yaml` and `queries/*.sql` |
| `task migrate` | Applies new migrations |
| `task purge` | Runs the daily clean-up once |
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
| `STORAGE_*` | none | Where photos go: see below. Without it, uploads answer 503 |
| `REVENUECAT_SECRET_KEY`, `REVENUECAT_WEBHOOK_AUTH` | none | Both or none: see Purchases. Without them, purchases answer 503 |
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

Someone who signs in with Apple on one device and Google on another gets two accounts, unless they first add the second one to their account (`POST /v1/me/sign-ins/apple` or `/google`). When the second one already has an account, the server refuses. The way out is to keep the account with Lifetime, delete the other one, and link from the one that is left.

## Purchases

The app buys through RevenueCat, with the user id of this server as its app user id. This server only keeps whether an account has the entitlement `lifetime`, and the paid routes read nothing but that table.

RevenueCat calls `POST /v1/webhooks/revenuecat` whenever something changes. The event is only a signal: the server then asks RevenueCat what each user in it has now, and saves that. An event that comes twice, late or out of order does no harm. The event usually takes some seconds, so right after a purchase or a restore the app calls `POST /v1/me/entitlements/refresh`, which asks at once.

In RevenueCat:

1. Create an entitlement called exactly `lifetime` and attach the one-time product of each store to it.
2. Leave the restore behavior on "Transfer to new App User ID".
3. Create a secret API key. That is `REVENUECAT_SECRET_KEY`.
4. Add a webhook to `https://<host>/v1/webhooks/revenuecat`. Its authorization header value is `REVENUECAT_WEBHOOK_AUTH`: make up a long random one (`openssl rand -base64 32`).
5. Turn on the server notifications of the App Store and Google Play. Without them RevenueCat hears about a refund late.

Sandbox purchases count in production too, because App Review buys in the sandbox with the production app. So leave Sandbox Testing Access in RevenueCat on "Anybody": an allowlist would leave the reviewer without what they bought.

## Switch a test account between free and paid

Outside production, with `DEV_TOKEN` set:

```sh
curl -X POST   -H "X-Dev-Token: local-dev-token" localhost:8080/dev/entitlements/<userId>
curl -X DELETE -H "X-Dev-Token: local-dev-token" localhost:8080/dev/entitlements/<userId>
```

A refresh or an event from RevenueCat replaces this with what the account really has.

## Sync

The app keeps its own database and this server keeps a copy. Each of books, piles, goals, status events and Explore swipes has one pair of endpoints under `/v1/sync`:

- `POST` sends up to 500 rows changed on the device, 8 MB at most (413 above that: send fewer). All of them are saved or none. Sending the same rows again changes nothing.
- `GET ?cursor=&limit=` returns the rows saved after the cursor, deleted ones included. Each entity has its own cursor.

When two devices edit the same row, the later `updatedAt` wins, by the clock of the device. The loser's push still answers 200, and its next pull brings the row that won. Rows may arrive before the rows they point to.

Deleted rows stay for 180 days so that other devices hear about them. A device that was away longer may have missed one that is gone for good, so its pull answers 410 with the type `sync/cursor-expired`. It then pulls everything again from cursor 0 with `full=true` on every page, and drops the rows it had already sent and did not get back.

## Photos

Photos that people take of a cover or a spine go straight from the phone to object storage, any that speaks the S3 API. Covers from Google Books are never uploaded.

1. `POST /v1/uploads/covers` with the type and the size answers a key and a link that works for five minutes. JPEG and WebP only, 500 KB at most.
2. The app sends the file to the link with `PUT`. The type and the size are part of the signature, so the storage refuses any other file.
3. The app pushes the book with the key as its `coverPhotoKey` or `spinePhotoKey`.

Another device asks `GET /v1/uploads/covers?key=` for a link to read the photo. Keep the bucket private, because these links are the only way in, and give each environment a bucket of its own, because `purge` deletes the photos its database does not know. Files are named `<userId>/<random>.jpg`, and deleting an account deletes its folder first.

| Variable | |
| --- | --- |
| `STORAGE_ENDPOINT` | With its scheme, such as `https://<account>.r2.cloudflarestorage.com`. Phones use this address too |
| `STORAGE_BUCKET` | Must exist already |
| `STORAGE_REGION` | `us-east-1` unless the storage says otherwise |
| `STORAGE_ACCESS_KEY`, `STORAGE_SECRET_KEY` | A key that can read, write, list and delete in that bucket |

Before using a new storage provider, check that it refuses a file larger than the one announced.

## Bookstores

`GET /v1/config/stores` answers the stores that "Buy online" shows, and needs no account. The server reads the table `bookstores` every time, so an edit counts from the next answer on. The list replaces the one built into the app. When the server cannot be reached the app keeps the last list it got, and falls back to its own only when it has never had an answer.

The migration puts in the same six stores the app has, with plain links. This repository is public, so **affiliate ids go into the database and never into a migration, a test or an example**.

```sql
-- turn a store off, or on again with true
UPDATE bookstores SET enabled = false WHERE id = 'naiin';

-- a store that wants the id in its own link
UPDATE bookstores SET
    text_url = 'https://www.amazon.com/s?k={title}%20{author}&i=stripbooks&tag=<id>',
    isbn_url = 'https://www.amazon.com/s?k={isbn}&i=stripbooks&tag=<id>'
WHERE id = 'amazon';

-- a store or a network that redirects: {url} becomes the whole link to the store, percent-encoded
UPDATE bookstores SET affiliate_url = 'https://s.shopee.co.th/an_redir?origin_link={url}&affiliate_id=<id>'
WHERE id = 'shopee-th';
```

| Column | |
| --- | --- |
| `text_url` | Required. Must hold `{title}`, may hold `{author}` |
| `isbn_url` | Must hold `{isbn}`. `NULL` when the store cannot search by ISBN |
| `affiliate_url` | Must hold `{url}`. `NULL` when there is no redirect |
| `region` | `thailand` or `global` |
| `sort_order` | Lowest first |

The database refuses a link that is not HTTPS or has the wrong slots. It cannot tell whether an id is right, so after a change open one link from the app and check that the click shows up in the program's report.

## Deploy

The image has three commands:

| Argument | Does |
| --- | --- |
| none | Serves the API |
| `migrate` | Applies the migrations and exits. Run it before each new version starts |
| `purge` | Cleans up and exits. Run it once a day, for example as a Cloud Run job with a schedule, with the same `DATABASE_URL` and `STORAGE_*` as the API |

`purge` deletes for good:

- rows that were deleted more than 180 days ago
- status events older than that whose book is gone
- photos no book uses, 30 days after their upload, or one day when the account no longer exists

It logs how many it deleted. When something fails it finishes the rest, then exits with an error. Running it again is safe.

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
  bookstores/          the stores "Buy online" shows
  entitlements/        who has paid: RevenueCat and the paid routes
  purge/               the daily clean-up
  sync/                push and pull for the five synced tables
  server/              puts the routes and guards together
  uploads/             links to upload and read photos, and deleting them
  platform/            config, database, HTTP helpers, logging, tracing
migrations/            goose
queries/               sqlc
```

`devices` joins `internal/` with the card that needs it.
