# kinframe

Self-hosted family photo sharing. Spaces, albums, and media with optional album-level Glacier archive/restore, SSO (Google), and community theme packs.

This repository is early MVP: SQLite, Docker Compose (Caddy + app + worker), Google OIDC + encrypted cookie sessions, Spaces / memberships / invite links, albums + media upload, and album-level Glacier archive/restore (filesystem simulates archive for local smoke; S3 uses Flexible Retrieval).

## Tech Stack

| Layer | Choice |
|-------|--------|
| Language | Go (single binary: `app` / `worker`) |
| HTTP | chi |
| DB | SQLite (WAL) + goose migrations |
| Proxy | Caddy |
| Storage | `ObjectStore` — local filesystem (archive simulated) or S3 (Glacier Flexible Retrieval) |
| Jobs | SQLite `jobs` + worker (`album_archive` / `album_restore`) |
| Auth | OIDC (Google) + encrypted HTTP-only cookie sessions |
| Themes | Packs under `themes/` (Liquid / css-only) |

## Quickstart (Docker Compose)

```bash
cp .env.example .env
# Set SESSION_SECRET in .env to the output of openssl rand -hex 32.
# Optionally set DEV_FAKE_OIDC=1 for local login without Google.
# Or set GOOGLE_* client credentials.

docker compose up --build -d
curl -fsS http://localhost:8080/healthz
# Open http://localhost:8080/login
```

Services:

- caddy — reverse proxy on `127.0.0.1:8080`
- app — HTTP + login; runs migrations on start
- worker — processes archive/restore jobs and reclaims jobs after five minutes without a lease renewal

## Production HTTPS

Use Docker Compose 2.24.4 or newer. Point a public DNS hostname at the host and
allow inbound TCP ports 80 and 443. Copy `.env.example` to `.env` on a new
installation only. Set the following values in the private `.env` file:

- `KINFRAME_DOMAIN`: the bare hostname, for example `photos.example.org`.
- `SESSION_SECRET`: generate once with `openssl rand -hex 32`. Keep it stable.
  Changing it signs everyone out.
- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`: register
  `https://photos.example.org/auth/callback/google` with your actual hostname.

```bash
docker compose -f docker-compose.yml -f docker-compose.production.yml config --quiet
docker compose -f docker-compose.yml -f docker-compose.production.yml up --build -d
```

Use both files for subsequent production commands. The override sets
`PUBLIC_BASE_URL` from the hostname, disables fake sign-in, and replaces the
local port binding. Caddy manages HTTPS and persists certificates in
`caddy_data`. This configuration sends a one-year HSTS policy for this hostname.
The base Compose file is for loopback development only.

## Auth configuration

| Variable | Purpose |
|----------|---------|
| `PUBLIC_BASE_URL` | Absolute origin for OIDC redirect URIs |
| `SESSION_SECRET` | **Required.** Random cookie key material (minimum 32 bytes outside localhost) |
| `SESSION_TTL_HOURS` | Session lifetime (default 720) |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Google OAuth web client |
| `DEV_FAKE_OIDC` | `1` enables a local-only "Dev login" button |
| `STORAGE_BACKEND` | `fs` (default local), `stub`, or `s3` (not implemented yet) |
| `STORAGE_PATH` | Filesystem root for originals/thumbs/previews (default `./data/objects`) |
| `MAX_UPLOAD_BYTES` | Per-file limit (default 104857600 = 100MiB) |

Register this redirect URI with Google:

- `{PUBLIC_BASE_URL}/auth/callback/google`

Routes: `/login`, auth callbacks, `/`, `/spaces/{slug}`, `/albums/{id}`, `/invite/{token}`, `/api/me`, `/api/spaces…`, `/api/albums…`, `/api/media…`.

### Smoke test without Google

```bash
export SESSION_SECRET=dev-only-secret
export DEV_FAKE_OIDC=1
export STORAGE_BACKEND=fs
export STORAGE_PATH=./data/objects
export DATABASE_PATH=./data/app.db
export THEMES_DIR=./themes
export PUBLIC_BASE_URL=http://localhost:8080
go run ./cmd/kinframe app
# Terminal A: app    Terminal B: worker (same env + DATABASE_PATH/STORAGE_PATH)
go run ./cmd/kinframe worker
# Dev login → space → album → upload JPEG → Archive to Glacier → thumbs still work
# → Restore from Glacier → original readable again
```

Unit tests (no IdP / AWS credentials):

```bash
go test ./internal/auth/... ./internal/space/... ./internal/media/... ./internal/storage/... ./internal/jobs/...
```

## Run locally without Compose

```bash
export SESSION_SECRET=dev-only-secret
export STORAGE_BACKEND=fs
export STORAGE_PATH=./data/objects
export DATABASE_PATH=./data/app.db
export THEMES_DIR=./themes
export PUBLIC_BASE_URL=http://localhost:8080
go run ./cmd/kinframe app
```

Worker:

```bash
DATABASE_PATH=./data/app.db go run ./cmd/kinframe worker
```

## Database upgrades

Back up the SQLite database before upgrading. Stop both processes, start the new
app to run migrations, then start the matching worker. Album deletion now marks
the album and its media as deleted together. Files and job history are retained.
Older builds do not filter deleted albums. Restore the pre-upgrade backup if
rolling back to such a build.

## Project layout

```
cmd/kinframe/          # entrypoint: app | worker | version
internal/
  config/              # env-based config
  db/                  # SQLite transactions, timestamps and goose migrations
  httpapi/             # chi handlers, error responses and embedded pages
  library/             # membership checks and cross-store operations
  space/               # spaces, members and invites
  media/               # albums, uploads and derivatives
  auth/                # OIDC, sessions, cookie sealing
  storage/             # filesystem and S3 object stores
  jobs/                # SQLite job queue and archive/restore worker
  testutil/            # shared database and image fixtures
  validation/          # client-safe input errors
  theme/               # theme pack helpers
migrations/            # goose SQL (core tables)
themes/default/        # default styles and gallery script
deploy/caddy/          # Caddyfile
docker-compose.yml
```

## Contributing

- Prefer small, reviewable commits against the approved architecture.
- Do not commit `.env` or credentials.
- Until the project is further shaped, work on `main` locally; the maintainer pushes.

## License

License TBD.
