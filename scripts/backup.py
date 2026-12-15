#!/usr/bin/env python3
"""Offline backups for kinframe's default filesystem layout (Linux, Python 3.11+)."""

import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import uuid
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


def check_database(path, objects, markers, audit=False, moves=None):
    # SQLite sees a private copy of the database and any uncheckpointed WAL.
    db = sqlite3.connect(path)
    try:
        definitions = "SELECT sql FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*' ORDER BY type,name"
        reference = sqlite3.connect(":memory:")
        try:
            reference.executescript((Path(__file__).resolve().parents[1] / "internal/db/schema.sql").read_text())
            require(db.execute("PRAGMA user_version").fetchone() ==
                    reference.execute("PRAGMA user_version").fetchone(),
                    "Incompatible database schema version. Use the matching kinframe build.")
            require(db.execute("PRAGMA application_id").fetchone() == (0x4B494E46,),
                    "Incompatible database application ID")
            def structure(connection):
                pattern = re.compile(r"""'(?:''|[^'])*'|"(?:""|[^"])*"|--[^\n]*|[a-zA-Z0-9_]+|\S""")
                return [token for (sql,) in connection.execute(definitions) if sql
                        for token in pattern.findall(sql) if not token.startswith("--")]
            require(structure(db) == structure(reference),
                    "Incompatible database schema. Use the matching kinframe build.")
        finally:
            reference.close()
        require(db.execute("PRAGMA integrity_check").fetchall() == [("ok",)],
                "SQLite integrity check failed")
        require(db.execute("PRAGMA foreign_key_check").fetchone() is None,
                "Broken database references")
        require(db.execute("SELECT backend FROM storage_destination WHERE id=1").fetchone() == ("fs",),
                "Expected filesystem storage")
        pending = {key for key, in db.execute("SELECT object_key FROM object_cleanup")}
        referenced = set()
        replaced = set()
        findings = []

        def check(ok, message):
            if not ok:
                findings.append(message)

        count = 0
        for mid, key, size, checksum, state, deleted in db.execute("""
            SELECT m.id, m.object_key, m.byte_size, m.sha256_hex, a.archive_state, m.deleted_at
            FROM media m JOIN albums a ON a.id=m.album_id
        """):
            count += 1
            check(key not in referenced, f"Duplicate object reference: {key!r}")
            referenced.add(key)
            length, actual = objects.get(key, (None, None))
            check(length == size and checksum == actual,
                    f"Missing or damaged original for {mid}")
            # Archive jobs skip independently trashed originals.
            if not deleted and state in ("hot", "glacier"):
                check((key in markers) == (state == "glacier"),
                        f"Archive state mismatch for {mid}")
            rows = db.execute("""
                SELECT kind, object_key, byte_size, sha256_hex FROM media_derivatives
                WHERE media_id=? AND kind IN ('thumb','preview')
            """, (mid,)).fetchall()
            check(len(rows) == 2, f"Missing derivatives for {mid}")
            for kind, k, size, checksum in rows:
                check(k not in referenced, f"Duplicate object reference: {k!r}")
                referenced.add(k)
                match = re.fullmatch(
                    r"(spaces/[a-zA-Z0-9_-]+/media/[a-zA-Z0-9_-]+/(?:thumbnail|preview))\.(?:upright|frame)\.jpg", k)
                if match:
                    replaced.add(match[1] + ".jpg")
                length, actual = objects.get(k, (None, None))
                check(length == size and checksum == actual,
                      f"Missing or damaged derivatives for {mid} ({kind})")
                check(k not in markers, f"Unexpected archive marker for {mid} ({kind})")
        check(not pending.intersection(referenced),
                "Cleanup queue contains a referenced object")
        if audit:
            for key in sorted(objects.keys() - referenced - pending):
                if key in replaced and key not in markers:
                    if moves is not None:
                        moves.append(key)
                    else:
                        findings.append(f"Superseded derivative: {key!r}")
                else:
                    findings.append(f"Unreferenced object: {key!r}")
            for key in sorted(markers - objects.keys() - pending):
                findings.append(f"Orphan archive marker: {key!r}")
        if findings:
            raise ValueError(f"{len(findings)} finding(s):\n" + "\n".join(findings))
        print(f"Verified SQLite and {count} media items, including Trash. "
              f"Pending cleanup: {len(pending)} objects.")
    finally:
        db.close()


def inspect_archive(archive, audit=False, moves=None):
    objects, markers, seen = {}, set(), set()
    with tempfile.TemporaryDirectory() as tmp, tarfile.open(fileobj=archive, mode="r|") as tar:
        (Path(tmp) / "db").mkdir()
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
                if name in ("db/kinframe.db", "db/kinframe.db-wal"):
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
        require({"db/kinframe.db", "objects"} <= seen, "Incomplete data directory")
        check_database(Path(tmp) / "db/kinframe.db", objects, markers, audit, moves)


# Run the same tar commands on the host or as the non-root Compose app user.
CREATE = """
set -eu
test -s db/kinframe.db && test -d objects || { echo 'Missing db/kinframe.db or objects' >&2; exit 1; }
set -- db/kinframe.db
if [ -f db/kinframe.db-wal ]; then set -- "$@" db/kinframe.db-wal; fi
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


# Input is restricted to the generated key pattern above. A new directory
# keeps moves reversible without overwriting earlier quarantine runs.
MOVE = """
set -eu
umask 077
mkdir "$1"
while IFS= read -r key; do
    src="objects/$key"
    test -f "$src" && test ! -L "$src" || exit 1
    mkdir -p "$1/${key%/*}"
    mv "$src" "$1/$key"
done
"""


def transfer(directory, archive, restore, quarantine=False):
    prefix = ""
    command = RESTORE if restore else CREATE
    if directory is None:
        active = subprocess.check_output(COMPOSE + [
            "ps", "--services", "--status", "running", "--status", "paused",
            "--status", "restarting", "app", "worker"
        ])
        require(not active.strip(), "Stop app and worker first")
        prefix = """
        set -eu
        case "$STORAGE_BACKEND:$DATA_DIR:${STORAGE_PATH%/}:${DATABASE_PATH:-/data/db/kinframe.db}" in
          fs:/data:/data/objects:/data/db/kinframe.db) ;;
          *) echo 'Expected default filesystem layout' >&2; exit 1 ;;
        esac
        cd /data
        """
        args = COMPOSE + ["run", "--rm", "--no-deps", "-T", "--entrypoint", "sh", "app"]
    else:
        if restore:
            directory.mkdir(parents=True, exist_ok=True)
        args = ["sh"]
    command = prefix + command
    if archive is None:
        moves = [] if quarantine else None
        # Stream through the verifier, keeping only the SQLite copy on disk.
        with subprocess.Popen(args + ["-c", command], cwd=directory,
                              stdout=subprocess.PIPE) as proc:
            inspect_archive(proc.stdout, audit=True, moves=moves)
            proc.stdout.close()
            require(proc.wait() == 0, "Could not read the full data directory")
        if moves:
            folder = "quarantine-" + uuid.uuid4().hex
            print(f"Moving {len(moves)} superseded derivatives to {folder}", flush=True)
            subprocess.run(args + ["-c", prefix + MOVE, "sh", folder], cwd=directory,
                           input="".join(key + "\n" for key in moves), text=True, check=True)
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
    parser.add_argument("operation", choices=["create", "verify", "restore", "check", "quarantine"])
    parser.add_argument("snapshot", type=Path, nargs="?")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--data-dir", type=Path, help="Stopped native installation or fresh restore directory")
    mode.add_argument("--compose", action="store_true", help="Stopped Docker Compose project")
    args = parser.parse_args()
    if (args.operation in ("check", "quarantine")) != (args.snapshot is None):
        parser.error("Provide a snapshot only for create, verify or restore")
    if args.operation != "verify" and not (args.compose or args.data_dir):
        parser.error("Choose --compose or --data-dir")
    try:
        if args.operation in ("check", "quarantine"):
            transfer(args.data_dir, None, False, quarantine=args.operation == "quarantine")
        else:
            backup(args.operation, args.snapshot, args.data_dir)
    except (OSError, ValueError, sqlite3.Error, tarfile.TarError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Backup operation failed: {exc}")


if __name__ == "__main__":
    main()
