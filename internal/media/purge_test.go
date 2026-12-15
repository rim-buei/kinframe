package media

import (
	"context"
	"errors"
	"testing"

	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestPurgeAndRetry(t *testing.T) {
	ctx := t.Context()
	s, sp, user := setupMedia(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.CreateAlbum(ctx, sp, "Holiday", "", user)
	check(err)
	item := uploadPhoto(t, s, a.ID, user, testutil.JPEG(t))
	live := uploadPhoto(t, s, a.ID, user, testutil.JPEG(t))
	check(s.SoftDeleteMedia(ctx, a.ID, item.ID))
	if !errors.Is(s.PurgeMedia(ctx, "other", []string{item.ID}), ErrNotFound) ||
		!errors.Is(s.PurgeMedia(ctx, sp, []string{item.ID, live.ID}), ErrNotFound) ||
		!errors.Is(s.PurgeAlbum(ctx, sp, a.ID), ErrNotFound) {
		t.Fatal("unsafe purge allowed")
	}
	check(s.PurgeMedia(ctx, sp, []string{item.ID}))
	if !errors.Is(s.RestoreMedia(ctx, sp, []string{item.ID}), ErrNotFound) {
		t.Fatal("restored purged item")
	}
	fs := s.objects
	s.objects = failedDelete{fs}
	if err := s.CleanupObjects(ctx); err == nil {
		t.Fatal("expected storage failure")
	}
	s.objects = fs
	var n int
	check(s.db.QueryRow("SELECT count(*) FROM object_cleanup").Scan(&n))
	if n != 3 {
		t.Fatal(n)
	}
	_, err = s.db.Exec("UPDATE object_cleanup SET retry_at=datetime('now')")
	check(err)
	check(s.CleanupObjects(ctx))
	for _, key := range []string{item.OriginalKey, item.ThumbKey, item.PreviewKey} {
		if rc, err := fs.Get(ctx, key); err == nil {
			rc.Close()
			t.Fatal("object retained", key)
		}
	}
	rc, err := fs.Get(ctx, live.OriginalKey)
	check(err)
	rc.Close()
}

func TestTrashRetention(t *testing.T) {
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
	b, err := s.CreateAlbum(ctx, sp, "Home", "", user)
	check(err)
	old := uploadPhoto(t, s, b.ID, user, testutil.JPEG(t))
	fresh := uploadPhoto(t, s, b.ID, user, testutil.JPEG(t))
	previous := uploadPhoto(t, s, a.ID, user, testutil.JPEG(t))
	uploadPhoto(t, s, a.ID, user, testutil.JPEG(t))
	check(s.SoftDeleteMedia(ctx, a.ID, previous.ID))
	check(s.DeleteAlbum(ctx, a.ID))
	check(s.SoftDeleteMedia(ctx, b.ID, old.ID))
	_, err = s.db.Exec("UPDATE media SET deleted_at=datetime('now','-31 days') WHERE deleted_at IS NOT NULL")
	check(err)
	check(s.SoftDeleteMedia(ctx, b.ID, fresh.ID))
	check(s.ExpireTrash(ctx, 0))
	check(s.ExpireTrash(ctx, 32))
	_, err = s.GetMedia(ctx, old.ID)
	check(err)
	check(s.ExpireTrash(ctx, 30))
	if _, err := s.GetMedia(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_, err = s.GetMedia(ctx, previous.ID)
	check(err)
	_, err = s.db.Exec("UPDATE albums SET deleted_at=datetime('now','-31 days') WHERE id=?", a.ID)
	check(err)
	check(s.ExpireTrash(ctx, 30))
	if !errors.Is(s.RestoreAlbum(ctx, sp, a.ID), ErrNotFound) {
		t.Fatal("album retained")
	}
	if _, err := s.GetMedia(ctx, previous.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	check(s.RestoreMedia(ctx, sp, []string{fresh.ID}))
	check(s.CleanupObjects(ctx))
}

type failedDelete struct{ storage.ObjectStore }

func (failedDelete) Delete(context.Context, string) error { return errors.New("delete failed") }
