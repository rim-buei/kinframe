package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/rim-buei/kinframe/migrations"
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

func TestAlbumMigrationPreservesExistingRows(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpToContext(t.Context(), database, ".", 1); err != nil {
		t.Fatal(err)
	}
	_, err = database.Exec(`
INSERT INTO accounts(id,provider,provider_subject,email) VALUES ('a','google','a','a@example.org');
INSERT INTO spaces(id,name,slug,created_by_account_id) VALUES ('s','Family','family','a');
INSERT INTO albums(id,space_id,title,created_by) VALUES ('b','s','Trip','a');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	var title string
	if err = database.QueryRow("SELECT title FROM albums WHERE deleted_at IS NULL").Scan(&title); err != nil || title != "Trip" {
		t.Fatal(title, err)
	}
}
