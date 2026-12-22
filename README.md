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
| `APP_ENV` | `production` | `development`, `staging` or `production` |
| `PORT` | `8080` | |
| `DEV_TOKEN` | none | Turns on `/dev` outside production |
| `TRUSTED_PROXIES` | none | Comma-separated addresses whose `X-Forwarded-For` is believed. Behind a load balancer the rate limit needs it, or every caller shares one address |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | none | Turns on tracing, sent as OTLP over HTTP. The other standard `OTEL_*` variables work too |

## Switch a test account between free and paid

Outside production, with `DEV_TOKEN` set:

```sh
curl -X POST   -H "X-Dev-Token: local-dev-token" localhost:8080/dev/entitlements/<userId>
curl -X DELETE -H "X-Dev-Token: local-dev-token" localhost:8080/dev/entitlements/<userId>
```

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
  auth/                who is calling
  entitlements/        who has paid
  server/              puts the routes and guards together
  platform/            config, database, HTTP helpers, logging, tracing
migrations/            goose
queries/               sqlc
```

`account`, `sync`, `uploads`, `config` and `devices` join `internal/` with the cards that need them.
