package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestTimestamp(t *testing.T) {
	var stamp time.Time
	for _, raw := range []string{"2026-12-13 01:02:03", "2026-12-13T01:02:03Z"} {
		if err := Time(&stamp).Scan(raw); err != nil || stamp.Format(time.DateTime) != "2026-12-13 01:02:03" {
			t.Fatal(stamp, err)
		}
	}
	if Time(&stamp).Scan(nil) == nil || Time(&stamp).Scan("invalid") == nil {
		t.Fatal("invalid timestamp accepted")
	}
	optional := &stamp
	if err := OptionalTime(&optional).Scan(nil); err != nil || optional != nil {
		t.Fatal(optional, err)
	}
}

func TestOpenFreshAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "family #1.db")
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.Exec("INSERT INTO accounts(id,provider,provider_subject,email) VALUES ('a','google','a','a@example.org')"); err != nil {
		t.Fatal(err)
	}
	database.Close()
	database, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var count int
	if err = database.QueryRow("SELECT count(*) FROM accounts").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestRejectIncompatibleDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "other.db")
	original, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	if _, err = original.Exec("CREATE TABLE unrelated(value TEXT)"); err != nil {
		t.Fatal(err)
	}
	if opened, err := Open(path); err == nil {
		opened.Close()
		t.Fatal("accepted unrelated database")
	}
	var names string
	if err = original.QueryRow("SELECT group_concat(name) FROM sqlite_schema").Scan(&names); err != nil || names != "unrelated" {
		t.Fatal(names, err)
	}
}

func TestConcurrentFirstStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	results := make(chan error, 2)
	for range 2 {
		go func() {
			database, err := Open(path)
			if err == nil {
				err = database.Close()
			}
			results <- err
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}

func TestS3DestinationBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "remote.db")
	database, err := OpenS3(path, "family", "")
	if err != nil {
		t.Fatal(err)
	}
	database.Close()
	if other, err := OpenS3(path, "elsewhere", ""); err == nil {
		other.Close()
		t.Fatal("bucket mismatch accepted")
	}
	if local, err := Open(path); err == nil {
		local.Close()
		t.Fatal("S3 database opened as filesystem")
	}
}

func TestRejectIncompatibleVersion(t *testing.T) {
	for _, pragma := range []string{"PRAGMA user_version=0", "PRAGMA user_version=2", "PRAGMA application_id=1"} {
		path := filepath.Join(t.TempDir(), "library.db")
		database, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var version int
		if err := database.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != SchemaVersion {
			t.Fatal(version, err)
		}
		if _, err := database.Exec(pragma); err != nil {
			t.Fatal(err)
		}
		database.Close()
		if reopened, err := Open(path); err == nil {
			reopened.Close()
			t.Fatal("accepted", pragma)
		}
	}
}
