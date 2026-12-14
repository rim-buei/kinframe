package media

import (
	"errors"
	"testing"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestTrashRecovery(t *testing.T) {
	ctx := t.Context()
	s, sp, user := setupMedia(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.CreateAlbum(ctx, sp, "Trip", "", user)
	check(err)
	old := uploadPhoto(t, s, a.ID, user, testutil.JPEG(t))
	cover := uploadPhoto(t, s, a.ID, user, testutil.JPEG(t))
	check(s.SetCover(ctx, a.ID, old.ID))
	check(s.SoftDeleteMedia(ctx, a.ID, old.ID))
	check(s.SetCover(ctx, a.ID, cover.ID))
	check(s.DeleteAlbum(ctx, a.ID))
	entries, more, err := s.ListTrash(ctx, sp, 1)
	check(err)
	if more || len(entries) != 1 || entries[0].ID != a.ID || entries[0].Included != 1 || entries[0].Separate != 1 {
		t.Fatal(entries)
	}
	if !errors.Is(s.RestoreAlbum(ctx, "other", a.ID), ErrNotFound) || !errors.Is(s.RestoreMedia(ctx, sp, []string{old.ID}), ErrNotFound) {
		t.Fatal("invalid recovery allowed")
	}
	check(s.RestoreAlbum(ctx, sp, a.ID))
	got, err := s.GetMedia(ctx, cover.ID)
	check(err)
	if got.DeletedAt != nil || !got.IsCover {
		t.Fatal(got)
	}
	entries, _, err = s.ListTrash(ctx, sp, 1)
	check(err)
	if len(entries) != 1 || entries[0].ID != old.ID || !entries[0].HasThumb {
		t.Fatal(entries)
	}
	_, err = s.db.Exec("UPDATE albums SET max_items=1 WHERE id=?", a.ID)
	check(err)
	if !errors.Is(s.RestoreMedia(ctx, sp, []string{old.ID}), ErrAlbumLimit) {
		t.Fatal("ignored limit")
	}
	_, err = s.db.Exec("UPDATE albums SET max_items=NULL,archive_state='glacier' WHERE id=?", a.ID)
	check(err)
	if !errors.Is(s.RestoreMedia(ctx, sp, []string{old.ID}), ErrNotFound) {
		t.Fatal("restored into archived album")
	}
	_, err = s.db.Exec("UPDATE albums SET archive_state='hot' WHERE id=?", a.ID)
	check(err)
	for _, ids := range [][]string{{old.ID, old.ID}, {old.ID, cover.ID}} {
		if !errors.Is(s.RestoreMedia(ctx, sp, ids), ErrNotFound) {
			t.Fatal(ids)
		}
	}
	check(s.RestoreMedia(ctx, sp, []string{old.ID}))
}

func TestTrashPages(t *testing.T) {
	s, sp, user := setupMedia(t)
	ctx := t.Context()
	a, err := s.CreateAlbum(ctx, sp, "Old", "", user)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`WITH RECURSIVE nums(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM nums WHERE i<?)
 INSERT INTO media(id,album_id,space_id,kind,sha256_hex,object_key,byte_size,content_type,uploaded_by_account_id,deleted_at)
 SELECT i,?,?,'video',lower(hex(zeroblob(32))),i,10,'video/mp4',?,datetime('now') FROM nums`, DefaultPageSize+1, a.ID, sp, user)
	if err != nil {
		t.Fatal(err)
	}
	first, more, err := s.ListTrash(ctx, sp, 1)
	if err != nil || !more || len(first) != DefaultPageSize {
		t.Fatal(err, len(first))
	}
	last, more, err := s.ListTrash(ctx, sp, 2)
	if err != nil || more || len(last) != 1 {
		t.Fatal(err, last)
	}
	ids := []string{first[0].ID, last[0].ID}
	if !errors.Is(s.RestoreMedia(ctx, "other", ids), ErrNotFound) {
		t.Fatal("wrong space")
	}
	if err := s.RestoreMedia(ctx, sp, ids); err != nil {
		t.Fatal(err)
	}
}

func TestDeletedSpacePreservesTrash(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	a, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateAlbum(ctx, sp, "Home", "", user)
	if err != nil {
		t.Fatal(err)
	}
	photo := uploadPhoto(t, st, a.ID, user, testutil.JPEG(t))
	if err := st.SoftDeleteMedia(ctx, a.ID, photo.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAlbum(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec("UPDATE spaces SET deleted_at=datetime('now')"); err != nil {
		t.Fatal(err)
	}
	ids := []string{photo.ID}
	if _, err := st.CreateAlbum(ctx, sp, "New", "", user); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	for _, err := range []error{st.RestoreMedia(ctx, sp, ids), st.RestoreAlbum(ctx, sp, b.ID), st.PurgeMedia(ctx, sp, ids), st.PurgeAlbum(ctx, sp, b.ID)} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatal("expected hidden space", err)
		}
	}
	if _, err := st.db.Exec("UPDATE spaces SET deleted_at=NULL"); err != nil {
		t.Fatal(err)
	}
	if err := st.RestoreAlbum(ctx, sp, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RestoreMedia(ctx, sp, ids); err != nil {
		t.Fatal(err)
	}
}
