package httpapi

import (
	"strings"
	"testing"
)

func TestStorageBreakdown(t *testing.T) {
	s := albumServer(t)
	if _, err := s.db.Exec(`INSERT INTO media_derivatives(id,media_id,kind,sha256_hex,object_key,byte_size,width,height) VALUES('t','p','thumb',lower(hex(zeroblob(32))),'t',5,1,1),('v','p','preview',lower(hex(zeroblob(32))),'v',10,1,1);
 UPDATE memberships SET role='admin'`); err != nil {
		t.Fatal(err)
	}
	const path = "/spaces/family/storage"
	for _, want := range []string{"115 B in this space, including 0 B", "115 B in this space, including 115 B"} {
		w := albumRequest(s, "GET", path, "u")
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) || !strings.Contains(w.Body.String(), "available on the shared") {
			t.Fatal(w.Body.String())
		}
		if err := s.library.Media.SoftDeleteMedia(t.Context(), "a", "p"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE memberships SET role='editor'"); err != nil {
		t.Fatal(err)
	}
	if w := albumRequest(s, "GET", path, "u"); w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestStorageByClass(t *testing.T) {
	s := albumServer(t)
	s.usesS3 = true
	s.freeBytes = nil
	if _, err := s.db.Exec(`CREATE TABLE s3_originals(object_key TEXT PRIMARY KEY, storage_class TEXT);
 INSERT INTO s3_originals VALUES('photo.jpg','DEEP_ARCHIVE');
 INSERT INTO media_derivatives(id,media_id,kind,sha256_hex,object_key,byte_size,width,height)
 VALUES('t','p','thumb',lower(hex(zeroblob(32))),'t',5,1,1)`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		w := albumRequest(s, "GET", "/spaces/family/storage", "u")
		for _, want := range []string{"Standard</th><td>5 B", "Glacier Deep Archive</th><td>100 B", "100 B archived", "105 B in this space"} {
			if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
				t.Fatal(w.Code, want)
			}
		}
		if err := s.library.Media.SoftDeleteMedia(t.Context(), "a", "p"); err != nil {
			t.Fatal(err)
		}
	}
}
