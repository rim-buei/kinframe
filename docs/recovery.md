# Back up and recover kinframe

This is an **offline** procedure for `STORAGE_BACKEND=fs` on Linux. Run
the commands from the matching checkout as the operator. The host needs
Python 3.11 or newer with SQLite and, for native installs, tar. Compose runs
tar as the app user inside the image. No cloud credentials are required.

## Scope and preparation

- The supported layout is `db/kinframe.db` and `objects/` in one directory. The
  Compose services share the project data volume at `/data`. A snapshot
  includes the SQLite database, any WAL, originals, thumbnails, previews
  and simulated archive markers. SQLite rebuilds its shared memory file.
  Sessions, jobs, soft-deleted files and personal metadata are sensitive.
- For a custom layout, stop all writers and copy the database, its WAL and
  the complete object tree together into this layout using a private staging
  directory. For S3, use a separate object recovery plan. This tool does
  not copy remote objects.
- Keep a separate encrypted copy of the private `.env`, Google credentials,
  session secret, deployment overrides, custom themes and the Git revision
  (`git rev-parse HEAD`). Record the Compose project name. The snapshot
  excludes these, Caddy certificates and configuration volumes. Preserve
  production Caddy state separately or plan for certificate reissuance.
- Choose a private destination outside the checkout and the data volume.
  Allow space for the full uncompressed snapshot, a temporary copy of the
  database and WAL, and a second data volume for recovery. Keep multiple
  generations on separate storage, including an encrypted off-host copy.
  The tool does not encrypt snapshots. Use a trusted source for both files.
  The checksum detects accidental changes, not malicious replacement.
- Back up before upgrades and regularly according to how much new content
  you can afford to lose. Test a restore before retiring earlier copies.

## Docker Compose backup

Use the existing project's environment in the same shell. For production
set both files **before** any command, including the Python helper. For a
base-only installation use `export COMPOSE_FILE=docker-compose.yml`.
If deployment used `-p`, export the matching `COMPOSE_PROJECT_NAME` too.

```sh
export COMPOSE_FILE=docker-compose.yml:docker-compose.production.yml
if [ -n "${KINFRAME_RELEASE:-}" ]; then export COMPOSE_FILE="$COMPOSE_FILE:docker-compose.release.yml"; fi
docker compose ps --all
SNAP="$HOME/kinframe-backups/$(date -u +%Y%m%dT%H%M%SZ)"
```

Wait for uploads and storage jobs to finish. Stop incoming traffic and
both writers. Ensure no other process, replica or maintenance task uses
the same data. Keep the app image available for the helper.

```sh
docker compose stop -t 60 caddy app worker
python3 scripts/backup.py create "$SNAP" --compose
```

Check the exit status and reported media count. Creation never reuses a
snapshot directory. A failed attempt can leave a partial directory. Correct
the cause and use a new name. The helper never starts the deployment.
After a successful backup, resume the existing installation.

```sh
docker compose start app worker caddy
docker compose ps
```

Copy the entire snapshot directory, including `kinframe.tar` and
`kinframe.sha256`, to protected storage. Verify the copy at its destination.
Verification runs offline against the snapshot and can run while the source
is serving requests.

```sh
python3 scripts/backup.py verify "$SNAP"
```

Verification checks the archive digest, SQLite integrity and foreign keys,
original and derivative sizes, available SHA-256 values and
stable archive markers for active originals. File checks include Trash and
deleted spaces. Trashed originals can have a different storage class because
album archive jobs skip them. Verification does not decode every file.

Cleanup entries survive restoration. Missing files for queued keys are valid
after an interrupted delete. A queued key pointing at retained media blocks
verification. Keep the worker stopped while reviewing a restored snapshot.
Set `TRASH_RETENTION_DAYS=0` for recovery drills. Starting the worker
resumes previously queued permanent deletions even with expiry disabled.
Use isolated storage for drills. Restoring an older backup can also bring
back data deleted after the snapshot.

A missing marker on an archived album needs investigation before relying
on the snapshot.

## Docker Compose recovery

1. Keep the original volume intact. **Do not run `docker compose down -v`
   on the original project.** Stop the original deployment for a cutover.
   Use the backed-up revision and matching configuration. Startup rejects
   incompatible schemas. Restore with the matching release.
2. Choose a new, unused project name. The supplied Compose files create
   project-scoped volumes. Confirm no local override maps the new project
   to existing data. Set `SNAP` to the directory containing both files.
   Keep `COMPOSE_FILE` set for the intended deployment.

```sh
python3 scripts/backup.py verify "$SNAP"
export COMPOSE_PROJECT_NAME="kinframe-recovery-$(date -u +%Y%m%d%H%M%S)"
docker compose config --quiet
# Skip the build for pinned deployments with the matching local image.
if [ -z "${KINFRAME_RELEASE:-}" ]; then docker compose build app worker; fi
python3 scripts/backup.py restore "$SNAP" --compose
```

3. Require a successful restore before starting any service. The destination
   must be empty, including hidden files. If extraction is interrupted, keep
   the original snapshot and retry into a **new** empty destination.
4. For a drill, keep the proxy and worker stopped. Inspect the restored
   data in isolation. Never expose a restored production database with
   fake login enabled. For cutover, preserve the new project name in your
   deployment environment and run the following commands in order.

```sh
docker compose up -d --wait app
docker compose exec -T app curl -fsS http://127.0.0.1:8080/healthz
docker compose up -d --wait worker caddy
docker compose ps
```

5. Follow the checklist below. If the check fails, stop the recovery project
   before returning to the original project, revision and environment.
   Keep writes paused until you accept the restored state. New writes to
   either project will not synchronize.

## Native Linux recovery and rehearsal

Stop both processes before creating the snapshot. Use the service account
and confirm `DATA_DIR` points at the intended installation.
The helper cannot detect running native processes. Replace paths as needed.

```sh
SNAP="$HOME/kinframe-backups/$(date -u +%Y%m%dT%H%M%SZ)"
python3 scripts/backup.py create "$SNAP" --data-dir ./data
python3 scripts/backup.py verify "$SNAP"
RECOVERED=$(mktemp -d)
python3 scripts/backup.py restore "$SNAP" --data-dir "$RECOVERED"
```

A native restore also works with a Compose snapshot. For cutover use a
durable empty directory instead of a temporary one. Set `DATA_DIR=$RECOVERED` for **both** services. Unset individual path overrides.
Start the app first, check `/healthz`, then start the matching worker.

## Acceptance checklist

- Compare account access, roles, album and media counts with the snapshot.
  Check recent uploads, a moved photo, a pinned cover and a video.
- Open thumbnails and previews. Download a known active original and compare
  its checksum with a known good copy. Archived originals should remain
  blocked while previews open. Do not force a restore just for the drill.
- Review queued jobs and logs before enabling the worker. Interrupted jobs
  can resume after the lease expires. Review memberships and invite links
  revoked since the snapshot. Rotate the session secret if restored sessions
  should be invalidated. This signs everyone out.
- Once accepted, record the project name and snapshot time and take a fresh
  backup. Retain the previous volume until rollback is no longer needed.
