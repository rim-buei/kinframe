// Package testutil provides isolated test fixtures.
package testutil

import (
	"bytes"
	"database/sql"
	"image"
	"image/color"
	"image/jpeg"
	"path/filepath"
	"testing"

	"github.com/rim-buei/kinframe/internal/db"
)

func Database(t testing.TB, dir string) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	return database
}

func Family(t testing.TB, dir string) *sql.DB {
	t.Helper()
	database := Database(t, dir)
	_, err := database.Exec(`
INSERT INTO accounts (id,provider,provider_subject,email,display_name) VALUES ('a1','google','s1','a@example.com','A');
INSERT INTO spaces (id,name,slug,created_by_account_id) VALUES ('sp1','S','s','a1');
INSERT INTO memberships (id,space_id,account_id,role) VALUES ('m1','sp1','a1','owner');`)
	if err != nil {
		t.Fatal(err)
	}
	return database
}

func JPEG(t testing.TB) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 3), G: uint8(y * 4), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
