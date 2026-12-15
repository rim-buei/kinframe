# kinframe

Self-hosted family photo and video sharing with Google sign-in. Create a
Space, invite family members by link, and organize media into albums.

The default filesystem backend simulates archiving locally and needs no
cloud account. [Optional S3 storage](docs/s3.md) keeps thumbnails and
previews in Standard while the worker archives and retrieves originals.

Owners and admins can open **Storage** to see album and trash usage, plus
free space on local storage or recorded storage classes on S3. Totals
exclude partial uploads and pending cleanup.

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

## Quickstart (Docker Compose)

Use a **new, empty data volume** for this build. It will reject databases
from previous schemas. Keep your previous installation and backups intact.

```bash
[ -e .env ] || cp .env.example .env
# Set SESSION_SECRET in .env to the output of openssl rand -hex 32.
# Set DEV_FAKE_OIDC=1 for local login without Google.
# Or set GOOGLE_* client credentials.

docker compose up --build -d
curl -fsS http://localhost:8080/healthz
# Open http://localhost:8080/login
```

Services:

- caddy — reverse proxy on `127.0.0.1:8080`
- app — HTTP + login; initializes an empty database on first start
- worker — processes archive/restore jobs and reclaims jobs after five minutes without a lease renewal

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

Use both files for subsequent production commands. The override sets
`PUBLIC_BASE_URL` from the hostname, disables fake sign-in, and replaces the
local port binding. Caddy manages HTTPS and persists certificates in
`caddy_data`. This configuration sends a one-year HSTS policy for this hostname.
The base Compose file is for loopback development only.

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
| `HTTP_ADDR` | Native HTTP listener (default `:8080`) |
| `DATA_DIR` | Shared data root (native `./data`, Compose `/data`) |
| `TIMEZONE` | IANA time zone for display and unzoned camera dates (default `UTC`, example `Asia/Tokyo`) |
| `DATABASE_PATH` | Override the SQLite file (default `DATA_DIR/db/kinframe.db`) |
| `THEMES_DIR` | Theme assets (default `/themes`) |
| `TRASH_RETENTION_DAYS` | Days before permanent deletion (0 disables expiry) |
| `PUBLIC_BASE_URL` | Absolute origin for OIDC redirect URIs |
| `SESSION_SECRET` | **Required.** Random cookie key material (minimum 32 bytes outside localhost) |
| `SESSION_TTL_HOURS` | Session lifetime (default 720) |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Google OAuth web client |
| `DEV_FAKE_OIDC` | `1` enables a local-only "Dev login" button |
| `STORAGE_BACKEND` | `fs` (default local), `stub`, or [`s3`](docs/s3.md) (opt in) |
| `STORAGE_PATH` | Filesystem root for originals/thumbs/previews (default `./data/objects` outside Compose) |
| `MAX_UPLOAD_BYTES` | Per-file limit (default 104857600 = 100MiB) |

Set positive integers for the session lifetime and upload limit. Invalid
numbers and unrecognized boolean values stop startup. Compose sets the
listener, database path and theme directory inside the container. Keep
`STORAGE_PATH` unset for the default persistent volume. Only `STORAGE_BACKEND=s3` selects S3, even when bucket credentials are present.

Register this redirect URI with Google:

- `{PUBLIC_BASE_URL}/auth/callback/google`

Use immutable space IDs in links. Slugs remain available for deletion
confirmation. Update clients to use `/api/v1`. Old slug routes and unversioned
API paths are unsupported.

Routes: `/login`, auth callbacks, `/`, `/spaces/{spaceID}`, `/albums/{id}`, `/invite/{token}`, `/api/v1/me`, `/api/v1/spaces…`, `/api/v1/albums…`, `/api/v1/media…`.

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

## Try the album workflow

1. Choose **New space**, then **New album** in that space. To invite someone,
   open **Members** and create an invite. Copy the link when it appears or use
   **Share** on supported devices. Keep the link private.
2. Owners, admins and editors can open **Add media** and select multiple
   photos or videos in an active album. The form shows the per-file limit (100 MiB by default).
   A lower album limit takes precedence.
3. With JavaScript, review file sizes and local photo previews before
   uploading. On supported browsers, drop files onto the upload panel
   or choose more files to add to the list before starting or while
   paused. Use **Remove** to exclude a newly selected file
   from the selection. This leaves the original on your device.
   Uploads run one at a time. Follow the progress bar and
   file statuses, pause between files, resume, or retry failed files. Keep
   the page open to retain the queue. If the connection drops, use
   **Retry failed files** in the same queue. The server recognizes the
   retry even if it saved the original before the response was lost.
   Selecting a completed file again starts a separate upload.
   Select **Skip identical files** to compare SHA-256 hashes against active
   files in this album. API clients can use `?duplicates=skip` on POST or the
   final chunk PUT and receive HTTP 204 for a skipped duplicate.
4. Without JavaScript, submit the same selection in one form. The page
   reports the result and keeps successful uploads even if another file
   fails. API clients should send one multipart `file` per request to
   `POST /api/v1/albums/{id}/media`.
5. Open a photo to browse previews. Swipe or use the arrow keys to move
   between photos. **Home** and **End** jump to the first and last photos.
   Use **Download** to save the current original while the album is active.
6. As an owner or admin, open **Album storage** and select **Archive originals**. All members can
   follow job progress or refresh manually. Check that photo previews
   still open, then **Restore originals** to enable downloads and uploads.

Run the test suite without Google or AWS credentials with `go test ./...`.

## Photo viewer and HEIF

Swipe or use the arrow keys to move between photos, including across pages.
Pinch to zoom, drag to pan, or use the zoom button. **Info** shows available
dimensions, dates, camera, lens, focal length, aperture, exposure and ISO.
The app does not extract GPS coordinates. Downloaded originals can still
contain GPS data and other private metadata.

Native HEIC and HEIF imports require ImageMagick 7 with the HEIC delegate
(`magick -list format`). Docker includes the decoder. Kinframe uses the first
still image for JPEG previews and preserves the original bytes. Extra frames
and depth maps are not displayed. Metadata availability depends on the
decoder. Conversion has a 30-second timeout.

## Video playback and thumbnails

Select a video to play the original inline with native playback controls.
Use the viewer buttons to move between photos and videos across pages.
The filesystem backend supports byte ranges for seeking. Codec support depends
on the browser. If the browser cannot play the original, choose
**Play at 480p** to convert it on demand to H.264/AAC MP4, or download it.
The browser receives a temporary copy after conversion finishes. The server
limits conversion to 90 seconds, 64 MiB of output and one media processing
slot. Long videos may need to be downloaded. Original bytes are unchanged. A video-only album uses its newest video as its cover.

Uploads use FFmpeg to extract the first video frame as a thumbnail and still
preview. This requires temporary disk space for one original. Extraction has
a 20-second timeout and a 33,554,432-pixel decoder limit. A missing decoder,
invalid video or failure to extract a frame prevents that upload. MP4 and
WebM are covered by integration tests. Archived video thumbnails remain
visible while playback and original downloads require restoration.

## Manage an active album

Owners, admins and editors can change the title and description under
**Edit album**. Open the **•••** menu on a photo and choose **Set cover** to pin it. Choose **Use
automatic cover** on the pinned photo to switch back. Moving or deleting
the pinned photo also restores automatic selection.

Choose **Select**, then tap photos and videos to select items. With JavaScript,
**Select page** toggles only the visible page and the toolbar shows the
count. Single-page albums use **Select all**.
On small screens, select items and tap **Actions** to see the available
operations. Tap **Hide** to keep browsing with the selection intact.

- **Download ZIP** streams originals in gallery order to any album member,
  including viewers. Entries use a sequence number and the sanitized original
  filename, falling back to the media ID. Filenames are stored in SQLite and
  never used as storage keys. Unknown file types use the `.bin` extension.
- **Move** transfers the selection to another active album in the same
  Space. Editors, admins and owners can move items. The destination's
  file size and item count limits apply. Storage keys remain unchanged.
- **Move selected to trash** opens a confirmation step for editors, admins and
  owners. As with individual deletions, files are retained in storage.

Moves and deletions apply to the entire selection or leave it unchanged.
Restore archived albums before editing them or downloading originals.

## Browse large albums

The gallery shows 48 photos and videos per page. Use the links below
the grid or enter a page number and choose **Go**. Changing the sort
order starts at page 1. The viewer can cross page boundaries. Selections apply to
the current page. Complete any bulk operation before leaving the page.
After a move or deletion, an empty last page redirects to the last remaining
page. Archived galleries use the same navigation.

The media list API now returns a page by default. Clients that previously
expected all items in one response should request subsequent pages.

```http
GET /api/v1/albums/{id}/media?sort=newest&page=2&per_page=48
```

- `page` starts at 1. `per_page` defaults to 48 and accepts 1 through 100.
- Responses contain `media`, `page`, `per_page`, `total` and `total_pages`.
  Pages beyond the end have an empty array. An empty album has zero pages.
- Each response uses one database snapshot. Items can shift between requests
  when other members add, remove or move media.

## Photo dates and ordering

**Newest** and **Oldest** sort by capture time. The automatic cover is the
newest visible photo. **Recently uploaded** sorts by upload time instead.
The media list API accepts `?sort=newest` (default), `?sort=oldest` and
`?sort=uploaded`. The nullable `captured_at` field is separate from `created_at`.

New JPEG, PNG and WebP uploads use EXIF `DateTimeOriginal` when available.
The gallery displays the camera date and uses `OffsetTimeOriginal` to
compare instants. For missing or invalid offsets, the original camera time
stays unzoned. At upload, kinframe uses `TIMEZONE` to calculate a separate UTC
sort timestamp. Changing the setting does not reorder earlier uploads. Videos and
photos without a valid capture date use their upload date, labeled **Uploaded**.
Original files are unchanged.

### Photo dimensions and orientation

Before decoding, kinframe checks the image header for a maximum of 52,000,000
pixels and 16,384 pixels on either axis. The per-file byte limit still applies.
The app processes one photo decode at a time per media store and scales large
images in stages. These limits reduce peak memory usage but do not cap total
process memory. Allow space for temporary files and decoded pixels.

For new JPEG, PNG and WebP photos, thumbnails and previews follow all eight
EXIF Orientation values, including mirrored images. Missing or invalid
orientation defaults to the encoded order. Original downloads, checksums and
original dimensions remain unchanged.

## Upload timeouts and retries

The app allows 30 minutes per upload request. With JavaScript this applies
to each request, including each chunk. Without JavaScript it applies to
the whole form. A reverse proxy may impose a shorter timeout.

The browser sends supported files larger than 4 MiB in 4 MiB chunks.
**Pause** stops after the current chunk. **Resume** or **Retry failed files**
continues from the last acknowledged offset. On HTTPS or localhost with
Web Crypto and session storage, reselecting the same unfinished file in
the same tab after a reload also resumes it. This checks the entire file
in small pieces. No filenames or file bytes are stored in session storage.

A single app instance checkpoints partial transfers in a private directory
under `DATA_DIR/uploads`. Keep this directory on
persistent storage to resume after an app restart. Incomplete files expire
after one idle hour and are excluded from backups. Pause and choose **Cancel
upload** to discard a partial transfer. API clients can send DELETE to the
same chunk URL. Cancellation never removes completed media. Limits are four pending
transfers per account and sixteen per instance. A lost final response may
require retransmission, with the original upload key preventing duplicates.
Smaller files and other formats use multipart retries. The configured file
limit (100 MiB by default) still applies. Two uploads per app can process
originals at once. Multipart requests use temporary disk and chunked uploads
reuse their staging file. Image readers use file-backed mappings. Budget
memory for decoded pixels and HEIF conversion as well as disk for staging.

For chunked API uploads use a fresh UUID at
`/api/v1/albums/{id}/media/chunks/{uuid}`. GET returns the next byte offset.
Include the optional percent-encoded UTF-8 basename in `Upload-Filename` on
the final PUT to preserve it for downloads.
PUT one raw chunk with Content-Type, Upload-Length (whole file size) and
Upload-Offset (start byte). The response is HTTP 200 with the next offset,
or HTTP 201 with the saved media on completion. Query the offset after a
connection failure. Use a new UUID for different content.

API clients can send an optional UUID in the `Idempotency-Key` header.
Reuse it for retries of the same bytes by the same account in the same
album. A successful replay returns the existing media with HTTP 201.
Reusing a key for different bytes, moved media or deleted media returns HTTP 409.
Use a fresh key for each intentional copy. The HTML form without JavaScript
does not send keys, so check the album before resubmitting it.

## Delete or restore a space

Only the owner can delete a space. Open **Members** and expand **Delete space**.
Members lose access immediately. Existing invite links are revoked.
The owner can restore it from **Your spaces → Deleted spaces**. Memberships,
album states and Trash are retained. Restoring reopens access to members.
Original Trash timestamps still apply, so older items may expire immediately
when the worker sees the restored space.

Deleted spaces are retained indefinitely, independent of
`TRASH_RETENTION_DAYS`. For permanent removal, wait for queued and running
archive or restore jobs to finish. Type the space slug and confirm deletion
under **Deleted spaces**. This removes all albums (including archived ones),
Trash, job history, invites, settings and memberships in that space. Account
records remain. The worker removes the files using the same cleanup queue
as permanent deletion from Trash.

## Recover deleted albums and media

Owners, admins and editors can open **Trash** from a space or album.
Restore an album to bring back its contents and cover as they were at
deletion. Photos and videos removed earlier stay in Trash. Select individual
items or a page of up to 48 items and choose **Restore selected**.
The entire selection must fit in its original albums. If an album is
archived, an owner or admin must first restore it from archive storage.

### Permanent deletion and retention

Owners and admins can expand the permanent deletion action and confirm it
for a selection or an entire trashed album. Deleting an album permanently
also deletes separately trashed items still in it and its completed job
history. Moving items to Trash alone does not free disk space.

Automatic deletion is **off by default**. Set `TRASH_RETENTION_DAYS=30`
in the environment of both app and worker for a 30-day retention period.
Restart both processes after changing it (recreate both services in Compose).
Use an integer from 1 to 36500, or 0 to disable expiry. Review existing
Trash first. The worker uses the original deletion time in UTC, so older
items may be permanently deleted as soon as the worker starts.

Items in a trashed album wait until the album and its contents have all
expired. Archived albums must become available again before their trashed
items can expire. Restoring an album does not reset the age of separately
trashed items. Automatic deletion skips deleted spaces.

Permanent deletion immediately removes recovery metadata. Keep the worker
running even with expiry disabled. It removes originals, previews and
thumbnails from storage in the background and retries failures after five
minutes. Disabling expiry does not cancel queued cleanup. Existing backups
and historical S3 object versions have separate retention policies.

## Offline storage check

Stop app and worker, then run `python3 scripts/backup.py check --compose`
or `python3 scripts/backup.py check --data-dir ./data` for a native install.
The command streams the default filesystem layout and checks a temporary
copy of SQLite. It reports missing files, original and derivative checksum mismatches,
incorrect file sizes, archive marker problems, duplicate references
and unreferenced files. It exits nonzero on findings. It does not repair
or delete files. Investigate findings before removing anything. Files
queued for cleanup are expected. Thumbnails and previews are checked against stored SHA-256 digests.

When the only findings are superseded derivatives, take a backup and keep both
services stopped. Run `python3 scripts/backup.py quarantine --compose` (or
`--data-dir ./data`). This moves unreferenced JPEGs with a corresponding
active .upright.jpg or .frame.jpg derivative to a fresh `quarantine-*` directory
beside `objects`, preserving relative paths. Other findings block the move.
Run `check` again. To undo, move files back to matching paths under `objects`
while stopped, without overwriting files. Snapshots exclude quarantine folders.

## Backups and database initialization

Follow the [backup and recovery guide](docs/recovery.md) before upgrading.
For default filesystem storage, `python3 scripts/backup.py` can create,
verify and restore offline snapshots of SQLite, originals, previews,
thumbnails and archive markers. Stop both writers before creating a snapshot.
Store secrets separately and test the restore in an empty destination.
For an S3 installation, use the [S3 recovery notes](docs/s3.md#backup-and-recovery).

### Fresh installation only

Both app and worker can initialize an empty SQLite database using
[`internal/db/schema.sql`](internal/db/schema.sql). The initial schema sets
`PRAGMA user_version = 1`. Snapshots preserve this value inside SQLite.
Startup and offline verification reject a different version or schema without changing its tables. Use a new, empty data volume for this
release. Keep earlier databases and object directories together with their
matching build. Restore snapshots with the build that created them.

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

[CI](.github/workflows/ci.yml) runs on pull requests, pushes to `main` and
manual dispatch. It checks module integrity, runs `go vet ./...` and runs
`go test -race ./...` on Go 1.26.x and 1.27.x with `GOTOOLCHAIN=local`.
Go 1.27.x also checks formatting and `go mod tidy -diff`. A separate job
builds the Docker image and runs its `version` command without network access.
CI also tests offline recovery with temporary data. It does not publish images or deploy the application.

## Contributing

- Prefer small, reviewable commits against the approved architecture.
- Do not commit `.env` or credentials.
- Until the project is further shaped, work on `main` locally; the maintainer pushes.

## License

License TBD.
