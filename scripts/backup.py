#!/usr/bin/env python3
"""Offline backups for kinframe's default filesystem layout (Linux, Python 3.11+)."""

import argparse
import hashlib
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tarfile
import tempfile


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(stream):
    checksum = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        checksum.update(chunk)
    return checksum.hexdigest()


def check_database(path, objects, markers, audit=False):
    # SQLite sees a private copy of the database and any uncheckpointed WAL.
    db = sqlite3.connect(path)
    try:
        require(db.execute("PRAGMA integrity_check").fetchall() == [("ok",)],
                "SQLite integrity check failed")
        require(db.execute("PRAGMA foreign_key_check").fetchone() is None,
                "Broken database references")
        # Older snapshots predate the persistent cleanup queue.
        pending = set()
        if db.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name='object_cleanup'").fetchone():
            pending = {key for key, in db.execute("SELECT object_key FROM object_cleanup")}
        # Pre-00011 snapshots only have byte counts for derivatives.
        columns = {row[1] for row in db.execute("PRAGMA table_info(media_derivatives)")}
        digest_column = "checksum" if "checksum" in columns else "NULL"
        referenced = set()
        findings = []

        def check(ok, message):
            if not ok:
                findings.append(message)

        count = 0
        for mid, key, size, checksum, state, deleted in db.execute("""
            SELECT m.id, m.original_key, m.byte_size, m.checksum, a.archive_state, m.deleted_at
            FROM media m JOIN albums a ON a.id=m.album_id
        """):
            count += 1
            check(key not in referenced, f"Duplicate object reference: {key!r}")
            referenced.add(key)
            length, actual = objects.get(key, (None, None))
            check(length == size and (not checksum or checksum == actual),
                    f"Missing or damaged original for {mid}")
            # Archive jobs skip independently trashed originals.
            if not deleted and state in ("hot", "glacier"):
                check((key in markers) == (state == "glacier"),
                        f"Archive state mismatch for {mid}")
            rows = db.execute(f"""
                SELECT kind, object_key, byte_size, {digest_column} FROM media_derivatives
                WHERE media_id=? AND kind IN ('thumb','preview')
            """, (mid,)).fetchall()
            check(len(rows) == 2, f"Missing derivatives for {mid}")
            for kind, k, size, checksum in rows:
                check(k not in referenced, f"Duplicate object reference: {k!r}")
                referenced.add(k)
                length, actual = objects.get(k, (None, None))
                check(length == size and (checksum is None or checksum == actual),
                      f"Missing or damaged derivatives for {mid} ({kind})")
                check(k not in markers, f"Unexpected archive marker for {mid} ({kind})")
        check(not pending.intersection(referenced),
                "Cleanup queue contains a referenced object")
        if audit:
            for key in sorted(objects.keys() - referenced - pending):
                findings.append(f"Unreferenced object: {key!r}")
            for key in sorted(markers - objects.keys() - pending):
                findings.append(f"Orphan archive marker: {key!r}")
        if findings:
            raise ValueError(f"{len(findings)} finding(s):\n" + "\n".join(findings))
        print(f"Verified SQLite and {count} media items, including Trash. "
              f"Pending cleanup: {len(pending)} objects.")
    finally:
        db.close()


def inspect_archive(archive, audit=False):
    objects, markers, seen = {}, set(), set()
    with tempfile.TemporaryDirectory() as tmp, tarfile.open(fileobj=archive, mode="r|") as tar:
        for member in tar:
            name = member.name
            parts = name.split("/")
            require(not {"", ".", ".."}.intersection(parts) and name not in seen,
                    "Unsafe or duplicate archive path")
            seen.add(name)
            if member.isdir() and parts[0] == "objects":
                continue
            require(member.isfile(), "Unexpected link or special file")
            with tar.extractfile(member) as src:
                if name in ("app.db", "app.db-wal"):
                    with (Path(tmp) / name).open("xb") as dst:
                        shutil.copyfileobj(src, dst)
                else:
                    require(name.startswith("objects/"), "Unexpected archive entry")
                    key = name[len("objects/"):]
                    if key.endswith(".storage_class"):
                        require(member.size <= 64 and src.read().strip() == b"GLACIER",
                                f"Invalid archive marker: {key!r}")
                        markers.add(key.removesuffix(".storage_class"))
                    else:
                        objects[key] = (member.size, digest(src))
        require({"app.db", "objects"} <= seen, "Incomplete data directory")
        check_database(Path(tmp) / "app.db", objects, markers, audit)


# Run the same tar commands on the host or as the non-root Compose app user.
CREATE = """
set -eu
test -s app.db && test -d objects || { echo 'Missing app.db or objects' >&2; exit 1; }
set -- app.db
if [ -f app.db-wal ]; then set -- "$@" app.db-wal; fi
exec tar -cf - "$@" objects
"""
RESTORE = """
set -eu
for path in * .[!.]* ..?*; do
    if [ -e "$path" ] || [ -L "$path" ]; then
        echo 'Restore destination must be empty' >&2
        exit 1
    fi
done
exec tar -xkf -
"""
COMPOSE = ["docker", "compose"]


def transfer(directory, archive, restore):
    command = RESTORE if restore else CREATE
    if directory is None:
        active = subprocess.check_output(COMPOSE + [
            "ps", "--services", "--status", "running", "--status", "paused",
            "--status", "restarting", "app", "worker"
        ])
        require(not active.strip(), "Stop app and worker first")
        command = """
        set -eu
        case "$STORAGE_BACKEND:$DATABASE_PATH:${STORAGE_PATH%/}" in
          fs:/data/app.db:/data/objects|fs:/data/app.db:./data/objects) ;;
          *) echo 'Expected default filesystem layout' >&2; exit 1 ;;
        esac
        cd /data
        """ + command
        args = COMPOSE + ["run", "--rm", "--no-deps", "-T", "--entrypoint", "sh", "app"]
    else:
        if restore:
            directory.mkdir(parents=True, exist_ok=True)
        args = ["sh"]
    if archive is None:
        # Stream through the verifier, keeping only the SQLite copy on disk.
        with subprocess.Popen(args + ["-c", command], cwd=directory,
                              stdout=subprocess.PIPE) as proc:
            inspect_archive(proc.stdout, audit=True)
            proc.stdout.close()
            require(proc.wait() == 0, "Could not read the full data directory")
        return
    streams = {"stdin": archive} if restore else {"stdout": archive}
    subprocess.run(args + ["-c", command], cwd=directory, check=True, **streams)


def backup(operation, snapshot, directory):
    archive = snapshot / "kinframe.tar"
    checksum = snapshot / "kinframe.sha256"
    if operation == "create":
        if directory is not None:
            require(not snapshot.resolve().is_relative_to(directory.resolve()),
                    "Choose a snapshot outside the data directory")
        snapshot.mkdir(parents=True, exist_ok=False)
        with archive.open("xb") as dst:
            transfer(directory, dst, False)
        with archive.open("rb", buffering=0) as src:
            inspect_archive(src)
            src.seek(0)
            checksum.write_text(digest(src) + "  kinframe.tar\n")
        print("Backup complete:", snapshot)
        return

    with archive.open("rb", buffering=0) as src:
        require(checksum.read_text().strip() == digest(src) + "  kinframe.tar",
                "Backup checksum mismatch")
        src.seek(0)
        inspect_archive(src)
        if operation == "restore":
            src.seek(0)
            transfer(directory, src, True)
            print("Restore complete. Services have not been started.")


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("operation", choices=["create", "verify", "restore", "check"])
    parser.add_argument("snapshot", type=Path, nargs="?")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--data-dir", type=Path, help="Stopped native installation or fresh restore directory")
    mode.add_argument("--compose", action="store_true", help="Stopped Docker Compose project")
    args = parser.parse_args()
    if (args.operation == "check") != (args.snapshot is None):
        parser.error("Provide a snapshot only for create, verify or restore")
    if args.operation != "verify" and not (args.compose or args.data_dir):
        parser.error("Choose --compose or --data-dir")
    try:
        if args.operation == "check":
            transfer(args.data_dir, None, False)
        else:
            backup(args.operation, args.snapshot, args.data_dir)
    except (OSError, ValueError, sqlite3.Error, tarfile.TarError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Backup operation failed: {exc}")


if __name__ == "__main__":
    main()
