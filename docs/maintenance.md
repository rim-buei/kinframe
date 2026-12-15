# Offline maintenance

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

Follow the [backup and recovery guide](recovery.md) before upgrading.
For default filesystem storage, `python3 scripts/backup.py` can create,
verify and restore offline snapshots of SQLite, originals, previews,
thumbnails and archive markers. Stop both writers before creating a snapshot.
Store secrets separately and test the restore in an empty destination.
For an S3 installation, use the [S3 recovery notes](s3.md#backup-and-recovery).

### Fresh installation only

Both app and worker can initialize an empty SQLite database using
[`internal/db/schema.sql`](../internal/db/schema.sql). The initial schema sets `PRAGMA application_id = 0x4B494E46` and
`PRAGMA user_version = 1`. Snapshots preserve this value inside SQLite.
Startup and offline verification reject a different version or schema without changing its tables. Use a new, empty data volume for this
release. Keep earlier databases and object directories together with their
matching build. Restore snapshots with the build that created them.
