package jobs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestWorkerExpiresTrashAndRemovesFiles(t *testing.T) {
	ctx, q, ms, fs, w := setupArchive(t)
	a, err := ms.CreateAlbum(ctx, "sp1", "Trip", "", "a1")
	if err != nil {
		t.Fatal(err)
	}
	item, err := ms.UploadMedia(ctx, media.UploadOptions{AlbumID: a.ID, UploadedByAccountID: "a1", Filename: "photo.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(testutil.JPEG(t))})
	if err != nil {
		t.Fatal(err)
	}
	if err := ms.SoftDeleteMedia(ctx, a.ID, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.db.Exec("UPDATE media SET deleted_at=datetime('now','-31 days') WHERE id=?", item.ID); err != nil {
		t.Fatal(err)
	}
	w.cfg.TrashRetentionDays = 30
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for {
		var remaining int
		if err := q.db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM media)+(SELECT count(*) FROM object_cleanup)").Scan(&remaining); err != nil {
			t.Fatal(err)
		}
		if remaining == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, key := range []string{item.OriginalKey, item.ThumbKey, item.PreviewKey} {
		rc, err := fs.Get(ctx, key)
		if rc != nil {
			rc.Close()
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected removal of %q, got %v", key, err)
		}
	}
}
