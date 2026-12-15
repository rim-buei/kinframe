import hashlib
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import unittest

from backup import backup, transfer


class RecoveryTest(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.data = self.root / "data"
        self.snapshot = self.root / "backup"
        self.restore = self.root / "restore"
        objects = self.data / "objects"
        objects.mkdir(parents=True)
        (self.data / "db").mkdir()
        self.db = sqlite3.connect(self.data / "db/kinframe.db")
        self.addCleanup(self.db.close)
        schema = Path(__file__).resolve().parents[1] / "internal/db/schema.sql"
        self.db.executescript(schema.read_text())
        self.db.execute("INSERT INTO storage_destination VALUES(1,'fs','','')")
        self.db.commit()
        self.db.execute("PRAGMA journal_mode=WAL")
        self.db.executescript("""
            INSERT INTO accounts(id,provider,provider_subject,email) VALUES ('u','google','u','test@example.org');
            INSERT INTO spaces(id,name,slug,created_by_account_id) VALUES ('s','Space','space','u');
            INSERT INTO albums(id,space_id,title,archive_state,created_by_account_id) VALUES ('a','s','Album','glacier','u');
        """)
        self.db.execute("""
            INSERT INTO media(id,album_id,space_id,kind,object_key,byte_size,content_type,uploaded_by_account_id,sha256_hex)
            VALUES ('m','a','s','photo','original',8,'image/jpeg','u',?)
        """, (hashlib.sha256(b"original").hexdigest(),))
        self.db.execute("""
            INSERT INTO media_derivatives(id,media_id,kind,object_key,byte_size,width,height,sha256_hex)
            VALUES ('t','m','thumb','thumb',5,1,1,?),('p','m','preview','preview',7,1,1,?)
        """, (hashlib.sha256(b"thumb").hexdigest(), hashlib.sha256(b"preview").hexdigest()))
        self.db.commit()
        for name in ("original", "thumb", "preview"):
            (objects / name).write_text(name)
        (objects / "original.storage_class").write_text("GLACIER\n")
        (self.data / ".env").write_text("private")

    def test_restore_with_uncheckpointed_wal(self):
        self.assertGreater((self.data / "db/kinframe.db-wal").stat().st_size, 0)
        backup("create", self.snapshot, self.data)
        backup("verify", self.snapshot, None)
        backup("restore", self.snapshot, self.restore)
        self.assertFalse((self.restore / ".env").exists())
        db = sqlite3.connect(self.restore / "db/kinframe.db")
        self.addCleanup(db.close)
        self.assertEqual(db.execute("SELECT id FROM media").fetchall(), [("m",)])
        for path in (self.data / "objects").iterdir():
            self.assertEqual(path.read_bytes(), (self.restore / "objects" / path.name).read_bytes())

    def test_recover_trash_and_cleanup_queue(self):
        self.db.executescript("""
            UPDATE spaces SET deleted_at=datetime('now');
            UPDATE albums SET deleted_at=datetime('now'), archive_state='hot';
            UPDATE media SET deleted_at=datetime('now'), deleted_with_album=1;
            INSERT INTO object_cleanup(object_key) VALUES ('pending'), ('already-gone');
        """)
        (self.data / "objects/pending").write_bytes(b"pending")
        (self.data / "objects/original.storage_class").unlink()
        backup("create", self.snapshot, self.data)
        backup("restore", self.snapshot, self.restore)
        restored = sqlite3.connect(self.restore / "db/kinframe.db")
        self.addCleanup(restored.close)
        self.assertEqual(restored.execute("SELECT deleted_with_album FROM media").fetchone(), (1,))
        self.assertEqual(restored.execute("SELECT object_key FROM object_cleanup ORDER BY 1").fetchall(),
                         [("already-gone",), ("pending",)])
        self.assertTrue((self.restore / "objects/pending").exists())
        self.assertEqual((self.restore / "objects/original").read_bytes(), b"original")

    def test_damaged_trashed_original(self):
        self.db.executescript("UPDATE media SET deleted_at=datetime('now');")
        (self.data / "objects/original").write_bytes(b"modified")
        with self.assertRaisesRegex(ValueError, "original"):
            backup("create", self.snapshot, self.data)

    def test_cleanup_must_not_target_referenced_object(self):
        self.db.executescript("INSERT INTO object_cleanup(object_key) VALUES ('preview');")
        with self.assertRaisesRegex(ValueError, "Cleanup queue"):
            backup("create", self.snapshot, self.data)

    def test_quarantine_superseded_derivative(self):
        key = "spaces/s/media/m/thumbnail"
        objects = self.data / "objects"
        old = objects / (key + ".jpg")
        old.parent.mkdir(parents=True)
        old.write_bytes(b"old")
        current = key + ".upright.jpg"
        (objects / "thumb").rename(objects / current)
        self.db.execute("UPDATE media_derivatives SET object_key=? WHERE id='t'", (current,))
        self.db.commit()
        with self.assertRaisesRegex(ValueError, "Superseded derivative"):
            transfer(self.data, None, False)
        (objects / "unknown").write_bytes(b"keep")
        with self.assertRaisesRegex(ValueError, "Unreferenced object"):
            transfer(self.data, None, False, quarantine=True)
        self.assertTrue(old.exists())
        self.db.executescript("INSERT INTO object_cleanup(object_key) VALUES ('unknown');")
        transfer(self.data, None, False, quarantine=True)
        self.assertEqual((objects / "unknown").read_bytes(), b"keep")
        self.assertFalse(old.exists())
        self.assertEqual(next(self.data.glob("quarantine-*/" + key + ".jpg")).read_bytes(), b"old")
        transfer(self.data, None, False)

    def test_read_only_check(self):
        self.db.executescript("INSERT INTO object_cleanup(object_key) VALUES ('queued');")
        objects = self.data / "objects"
        (objects / "queued").write_text("pending")
        transfer(self.data, None, False)
        (objects / "lost").write_text("keep")
        (objects / "missing.storage_class").write_text("GLACIER")
        (objects / "original").write_text("modified")
        (objects / "thumb").unlink()
        with self.assertRaises(ValueError) as result:
            transfer(self.data, None, False)
        for message in ("Unreferenced object", "Orphan archive marker", "original", "derivatives"):
            self.assertIn(message, str(result.exception))
        self.assertEqual((objects / "lost").read_text(), "keep")
        self.assertNotIn("queued", str(result.exception))

    def test_no_overwrite(self):
        backup("create", self.snapshot, self.data)
        with self.assertRaises(FileExistsError):
            backup("create", self.snapshot, self.data)
        self.restore.mkdir()
        (self.restore / ".keep").touch()
        with self.assertRaises(subprocess.CalledProcessError):
            backup("restore", self.snapshot, self.restore)
        self.assertFalse((self.restore / "db/kinframe.db").exists())

    def test_corruption_stops_before_restore(self):
        backup("create", self.snapshot, self.data)
        with (self.snapshot / "kinframe.tar").open("ab") as f:
            f.write(b"bad")
        with self.assertRaisesRegex(ValueError, "checksum"):
            backup("restore", self.snapshot, self.restore)
        self.assertFalse(self.restore.exists())

    def test_missing_archive_marker(self):
        (self.data / "objects/original.storage_class").unlink()
        with self.assertRaisesRegex(ValueError, "Archive state"):
            backup("create", self.snapshot, self.data)
        self.assertFalse((self.snapshot / "kinframe.sha256").exists())

    def test_same_size_derivative_damage(self):
        (self.data / "objects/preview").write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "damaged derivatives"):
            backup("create", self.snapshot, self.data)
        with self.assertRaisesRegex(ValueError, "damaged derivatives"):
            transfer(self.data, None, False)

    def test_incompatible_version(self):
        self.db.executescript("PRAGMA user_version = 2;")
        with self.assertRaisesRegex(ValueError, "Incompatible database schema version"):
            backup("create", self.snapshot, self.data)
        self.assertFalse((self.snapshot / "kinframe.sha256").exists())

    def test_incompatible_snapshot(self):
        self.db.executescript("DROP INDEX media_cover;")
        self.snapshot.mkdir()
        archive = self.snapshot / "kinframe.tar"
        with archive.open("wb") as dst:
            transfer(self.data, dst, False)
        checksum = hashlib.sha256(archive.read_bytes()).hexdigest()
        (self.snapshot / "kinframe.sha256").write_text(checksum + "  kinframe.tar\n")
        with self.assertRaisesRegex(ValueError, "Incompatible database schema"):
            backup("restore", self.snapshot, self.restore)
        self.assertFalse(self.restore.exists())

    def test_derivatives_must_stay_available(self):
        (self.data / "objects/thumb.storage_class").write_text("GLACIER")
        with self.assertRaisesRegex(ValueError, "Unexpected archive marker"):
            transfer(self.data, None, False)

    def test_missing_preview(self):
        (self.data / "objects/preview").unlink()
        with self.assertRaisesRegex(ValueError, "derivatives"):
            backup("create", self.snapshot, self.data)

    def test_reject_links(self):
        (self.data / "objects/link").symlink_to(self.data / ".env")
        with self.assertRaisesRegex(ValueError, "link"):
            backup("create", self.snapshot, self.data)

    def test_changed_original(self):
        (self.data / "objects/original").write_bytes(b"modified")
        with self.assertRaisesRegex(ValueError, "original"):
            backup("create", self.snapshot, self.data)


if __name__ == "__main__":
    unittest.main()
