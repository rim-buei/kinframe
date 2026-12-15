# Deployment and configuration

## Production HTTPS

Use Docker Compose 2.24.4 or newer. Point a public DNS hostname at the host and
allow inbound TCP ports 80 and 443. Copy `.env.example` to `.env` on a new
installation only. Set the following values in the private `.env` file:

- `KINFRAME_DOMAIN`: the bare hostname, for example `photos.example.org`.
- `ADMIN_EMAIL`: verified Gmail or Google Workspace address for first sign-in
  as the instance administrator. Keep this setting in production. Once claimed,
  the role stays with the Google account ID. Editing the address does not
  transfer the role. The administrator can create spaces and sign in without
  an invitation but gains no membership in other spaces. Production Compose defaults to `REGISTRATION_MODE=invite_only`
  and `SPACE_CREATION_MODE=admin_only`. Members can sign in directly. New
  guests must open a valid link before signing in and explicitly accept it.
  Local Compose and native runs default to `open` and `all`. Set both modes
  explicitly for a public native installation.
- `SESSION_SECRET`: generate once with `openssl rand -hex 32`. Keep it stable.
  Changing it signs everyone out.
- `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`: register
  `https://photos.example.org/auth/callback/google` with your actual hostname.

```bash
docker compose -f docker-compose.yml -f docker-compose.production.yml config --quiet
docker compose -f docker-compose.yml -f docker-compose.production.yml up --build -d
```

For repeatable releases, follow the [release guide](releases.md) instead of building on startup.

Use both files for subsequent production commands. The override sets
`PUBLIC_BASE_URL` from the hostname, disables fake sign-in, and replaces the
local port binding. Caddy manages HTTPS and persists certificates in
`caddy_data`. This configuration sends a one-year HSTS policy for this hostname.
The base Compose file is for loopback development only.

### Hosting under a path

To serve kinframe at `https://example.com/photos/`, set these values in
the production Compose `.env` file:

```dotenv
KINFRAME_DOMAIN=example.com
KINFRAME_BASE_PATH=/photos
```

Register `https://example.com/photos/auth/callback/google` with Google.
For native runs or the base Compose file, set `PUBLIC_BASE_URL` directly,
for example `http://localhost:8080/photos` for local development.
Use a leading slash and no trailing slash. Nested paths such as
`/family/photos` work. Each segment accepts ASCII letters, digits, hyphens
and underscores. Omit the path for a root installation.

The bundled Caddy configuration owns the whole hostname. To share it
with another site, route both the exact path and its descendants in your
existing proxy. Preserve the prefix and Host header. For example, inside
a Caddy site block on the same Docker network:

```caddyfile
@kinframe path /photos /photos/*
handle @kinframe {
    reverse_proxy app:8080 {
        header_up X-Kinframe-Client-IP {http.request.remote.host}
    }
}
```

Use a separate fallback handler for the existing site. Only one proxy
should bind ports 80 and 443. The internal health check stays at
`/healthz`. Browser routes, cookies, invitations and API URLs use the
configured prefix. Update bookmarks, OAuth callbacks and shared invite
links when changing the path.

### Production container limits

| Service | CPU limit | Memory limit |
|---|---|---|
| App | `APP_CPUS=1.0` | `APP_MEMORY=1g` |
| Worker | `WORKER_CPUS=0.5` | `WORKER_MEMORY=256m` |
| Caddy | `CADDY_CPUS=0.5` | `CADDY_MEMORY=256m` |

Adjust these defaults in `.env` for the VPS. Leave room for the OS and
Docker. Test large photos and video conversions before importing an entire
library. Containers use read-only roots, limited capabilities and rotating
logs (three 10 MiB files per service). App scratch files use the persistent
data volume. The app and worker use the image's non-root user.

Check `docker compose -f docker-compose.yml -f docker-compose.production.yml ps`.
The app probes SQLite via HTTP. The worker probe checks that its heartbeat
is less than 150 seconds old. An unhealthy status alone does not restart
the container or notify anyone. Check logs and disk space before restarting.

### Browser and API behavior

Serve the UI and API from the same origin. Preserve the public Host header
and browser origin headers at the reverse proxy. Browser writes use Go's
cross-origin protection. Logout requires `POST /auth/logout`. Private pages,
API responses and media use `Cache-Control: private, no-store`. Static theme
assets remain cacheable. JSON metadata requests accept one JSON value up to
1 MiB. File uploads use the separate upload limit.

### Request limits

The app keeps separate per-IP token buckets for login and invitations (30
each per minute), upload requests (180), chunk PUTs (600), compatible video
conversions (12), media reads (1200) and other requests (600). Each bucket
can burst up to its minute allowance. HTTP 429 includes `Retry-After` in
seconds. Clients sharing a public IP share the allowance. Health probes
and static assets are exempt. Buckets are local to one running app.

The provided Compose files keep the app port private and enable
`TRUST_CADDY=1`. Caddy overwrites `X-Kinframe-Client-IP` with its peer
address. Leave this disabled for direct connections. Never expose the app
port when trusting the proxy.

### Upload disk reserve

Production Compose sets `MIN_FREE_BYTES=1073741824` (1 GiB). Local and native
defaults are zero. Increase or lower the reserve to suit the host. Setting
zero disables preflight checks. The app checks temporary space, chunk storage
and local object writes, including derivatives. S3 still requires local
staging. Requests without a known length may reserve the full file limit.
HTTP 507 reports insufficient capacity. Remove unneeded data safely, then
retry. This is a per-process estimate. Other processes and codecs can still
consume space. Monitor free disk space separately.

## Data layout

`DATA_DIR` defaults to `./data` for a native process. The container uses
`/data`. Use the same volume for app and worker. The standard layout is:

- `db/kinframe.db` and its WAL hold SQLite state.
- `objects/spaces/{spaceID}/media/{mediaID}/` holds `original`,
  `thumbnail.jpg` and `preview.jpg` on FS. S3 uses the same keys below the
  bucket root, without the `objects/` prefix. Moving an item does not move files.
- `uploads/` holds resumable transfers. `tmp/` and `cache/` hold scratch data.
- `runtime/worker.heartbeat` is used by the worker health check.

Use empty storage on first install. An older `app.db` or an object tree without
its database requires manual recovery. Never mix two installations.

## Configuration

| Variable | Purpose |
|----------|---------|
| `KINFRAME_DOMAIN` | Production Compose hostname used by Caddy and the app |
| `KINFRAME_BASE_PATH` | Optional production Compose path, e.g. `/photos` |
| `HTTP_ADDR` | Native HTTP listener (default `:8080`) |
| `DATA_DIR` | Shared data root (native `./data`, Compose `/data`) |
| `TIMEZONE` | IANA time zone for display and unzoned camera dates (default `UTC`, example `Asia/Tokyo`) |
| `DATABASE_PATH` | Override the SQLite file (default `DATA_DIR/db/kinframe.db`) |
| `THEMES_DIR` | Theme assets (default `/themes`) |
| `TRASH_RETENTION_DAYS` | Days before permanent deletion (0 disables expiry) |
| `PUBLIC_BASE_URL` | Public URL including any mount path |
| `SESSION_SECRET` | **Required.** Random cookie key material (minimum 32 bytes outside localhost) |
| `SESSION_TTL_HOURS` | Session lifetime (default 720) |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Google OAuth web client |
| `DEV_FAKE_OIDC` | `1` enables a local-only "Dev login" button |
| `STORAGE_BACKEND` | `fs` (default local) or [`s3`](s3.md) (opt in) |
| `S3_ROLE_ARN` | Optional [IAM role to assume](s3.md#optional-iam-role-via-sts) for S3 and Glacier |
| `STORAGE_PATH` | Filesystem root for originals/thumbs/previews (default `./data/objects` outside Compose) |
| `MAX_UPLOAD_BYTES` | Per-file limit (default 104857600 = 100MiB) |

Set positive integers for the session lifetime and upload limit. Invalid
numbers and unrecognized boolean values stop startup. Compose sets the
listener, database path and theme directory inside the container. Keep
`STORAGE_PATH` unset for the default persistent volume. Only `STORAGE_BACKEND=s3` selects S3, even when bucket credentials are present.

Register this redirect URI with Google:

- `{PUBLIC_BASE_URL}/auth/callback/google`

Use immutable space IDs in links. Update clients to use `/api/v1`. Name-based routes and unversioned
API paths are unsupported.

Routes: `/login`, auth callbacks, `/`, `/spaces/{spaceID}`, `/albums/{id}`, `/invite/{token}`, `/api/v1/me`, `/api/v1/spaces…`, `/api/v1/albums…`, `/api/v1/media…`.
