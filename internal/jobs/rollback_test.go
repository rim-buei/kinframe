package jobs

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

type failSecondTransition struct {
	storage.ObjectStore
	n int
}

func (f *failSecondTransition) TransitionStorageClass(ctx context.Context, key, cl string) error {
	f.n++
	if f.n == 2 {
		return errors.New("simulated I/O failure")
	}
	return f.ObjectStore.TransitionStorageClass(ctx, key, cl)
}

func TestPartialArchiveRestoresOriginals(t *testing.T) {
	ctx, q, m, fs, w := setupArchive(t)
	a, err := m.CreateAlbum(ctx, "sp1", "Trip", "", "a1")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		_, err = m.UploadMedia(ctx, media.UploadOptions{AlbumID: a.ID, UploadedByAccountID: "a1", Filename: "x.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(testutil.JPEG(t))})
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = q.EnqueueArchive(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	w.store = &failSecondTransition{ObjectStore: fs}
	if err = w.tick(ctx); err == nil {
		t.Fatal("expected failure")
	}
	a, err = m.GetAlbum(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := m.ListMedia(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || a.ArchiveState != media.ArchiveHot {
		t.Fatal(len(items), a.ArchiveState)
	}
	for _, item := range items {
		rc, _, e := m.OpenObject(ctx, item, "original")
		if e != nil {
			t.Errorf("state %s, original: %v", a.ArchiveState, e)
		} else {
			rc.Close()
		}
	}
}

func TestIncompleteRollbackAllowsRestore(t *testing.T) {
	ctx, q, m, _, w := setupArchive(t)
	a, err := m.CreateAlbum(ctx, "sp1", "Trip", "", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.EnqueueArchive(ctx, a); err != nil {
		t.Fatal(err)
	}
	j, err := q.LeaseOne(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.finish(ctx, j, errIncompleteRollback); err != nil {
		t.Fatal(err)
	}
	a, err = m.GetAlbum(ctx, a.ID)
	if err != nil || a.ArchiveState != media.ArchiveGlacier {
		t.Fatal(a, err)
	}
	if _, err = q.EnqueueRestore(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err = w.tick(ctx); err != nil {
		t.Fatal(err)
	}
}
