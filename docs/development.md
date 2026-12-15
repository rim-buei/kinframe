# Development

## Tech Stack

| Layer | Choice |
|-------|--------|
| Language | Go (single binary: `app` / `worker`) |
| HTTP | chi |
| DB | SQLite (WAL) |
| Proxy | Caddy |
| Storage | `ObjectStore` — local filesystem (archive simulated) or S3 (Glacier Flexible Retrieval) |
| Jobs | SQLite `jobs` + worker (`album_archive` / `album_restore`) |
| Auth | OIDC (Google) + encrypted HTTP-only cookie sessions |
| Themes | Embedded Go HTML templates with CSS and JavaScript under `themes/default/` |

## Run locally without Compose

Use Go 1.27.x for development. The module supports Go 1.26.0 and later.
The Docker builder uses Go 1.27.x with automatic toolchain switching disabled.
For native video uploads, install FFmpeg with the `fd` input protocol and
MJPEG encoder on the app host. For 480p playback, include libx264 and AAC. Check with `ffmpeg -protocols` and
`ffmpeg -encoders`. The Docker runtime includes FFmpeg.

From the repository root, run this block in **both terminals**. The app and
worker must use the same database and object directory.

```bash
mkdir -p data
export HTTP_ADDR=127.0.0.1:8080
export PUBLIC_BASE_URL=http://127.0.0.1:8080
export SESSION_SECRET=dev-only-secret DEV_FAKE_OIDC=1
export STORAGE_BACKEND=fs DATA_DIR=./data THEMES_DIR=./themes
```

Start `go run ./cmd/kinframe app` in the first terminal, then
`go run ./cmd/kinframe worker` in the second. Open
[the local login page](http://127.0.0.1:8080/login) and choose **Dev login**.

## Project layout

```
cmd/kinframe/          # entrypoint: app | worker | version
internal/
  config/              # env-based config
  db/                  # SQLite transactions, timestamps and the embedded schema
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
themes/default/        # default styles and browser scripts
deploy/caddy/          # Caddyfile
docker-compose.yml
```

## Continuous integration

[CI](../.github/workflows/ci.yml) runs on pull requests, pushes to `main` and
manual dispatch. It checks module integrity, runs `go vet ./...` and runs
`go test -race ./...` on Go 1.26.x and 1.27.x with `GOTOOLCHAIN=local`.
Go 1.27.x also checks formatting and `go mod tidy -diff`. A separate job
builds the Docker image and runs its `version` command without network access.
CI also tests offline recovery with temporary data. It does not publish images or deploy the application.

## Contributing

- Prefer small, reviewable commits against the approved architecture.
- Do not commit `.env` or credentials.
- Until the project is further shaped, work on `main` locally; the maintainer pushes.
