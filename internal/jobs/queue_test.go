package jobs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func setupArchive(t *testing.T) (context.Context, *Queue, *media.Store, *storage.FSStore, *Worker) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	database := testutil.Family(t, dir)
	fs, err := storage.NewFSStore(filepath.Join(dir, "obj"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		DatabasePath:        filepath.Join(dir, "t.db"),
		MaxUploadBytes:      1024 * 1024,
		GlacierStorageClass: storage.ClassGlacier,
	}
	ms := media.NewStore(database, fs, cfg.MaxUploadBytes)
	q := NewQueue(database)
	w := NewWorker(cfg, database, slog.New(slog.NewTextHandler(io.Discard, nil)), fs)
	w.interval = time.Millisecond
	return ctx, q, ms, fs, w
}

func TestArchiveRestoreKeepsDerivatives(t *testing.T) {
	ctx, q, ms, fs, w := setupArchive(t)
	al, err := ms.CreateAlbum(ctx, "sp1", "Trip", "", "a1")
	if err != nil {
		t.Fatal(err)
	}
	raw := testutil.JPEG(t)
	item, err := ms.UploadMedia(ctx, media.UploadOptions{
		AlbumID: al.ID, UploadedByAccountID: "a1", Filename: "a.jpg",
		ContentType: "image/jpeg", Size: int64(len(raw)), Body: bytes.NewReader(raw),
	})
	if err != nil {
		t.Fatal(err)
	}

	job, err := q.EnqueueArchive(ctx, al)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.tick(ctx); err != nil {
		t.Fatal(err)
	}
	job, err = q.Get(ctx, job.ID)
	if err != nil || job.Status != StatusSucceeded {
		t.Fatalf("job: %+v %v", job, err)
	}
	al, _ = ms.GetAlbum(ctx, al.ID)
	if al.ArchiveState != media.ArchiveGlacier {
		t.Fatalf("state %s", al.ArchiveState)
	}
	class, err := fs.StorageClassOf(item.OriginalKey)
	if err != nil || class != storage.ClassGlacier {
		t.Fatalf("class %s %v", class, err)
	}
	// Original blocked; thumb still readable.
	if _, _, err := ms.OpenObject(ctx, item, "original"); err != media.ErrOriginalArchived {
		t.Fatalf("original: %v", err)
	}
	rc, _, err := ms.OpenObject(ctx, item, "thumb")
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()

	job2, err := q.EnqueueRestore(ctx, al)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.tick(ctx); err != nil {
		t.Fatal(err)
	}
	job2, _ = q.Get(ctx, job2.ID)
	if job2.Status != StatusSucceeded {
		t.Fatalf("restore job %+v", job2)
	}
	al, _ = ms.GetAlbum(ctx, al.ID)
	if al.ArchiveState != media.ArchiveHot {
		t.Fatalf("state %s", al.ArchiveState)
	}
	rc, _, err = ms.OpenObject(ctx, item, "original")
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
}

func TestConcurrentJobLifecycle(t *testing.T) {
	ctx, q, ms, _, worker := setupArchive(t)
	other, err := db.Open(worker.cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	al, err := ms.CreateAlbum(ctx, "sp1", "Trip", "", "a1")
	if err != nil {
		t.Fatal(err)
	}
	compete := func(op func(*Queue) (Job, error), expected error) Job {
		t.Helper()
		type result struct {
			job Job
			err error
		}
		results := make(chan result, 2)
		start := make(chan struct{})
		for _, queue := range []*Queue{q, NewQueue(other)} {
			go func() {
				<-start
				job, err := op(queue)
				results <- result{job, err}
			}()
		}
		close(start)
		a, b := <-results, <-results
		if a.err != nil {
			a, b = b, a
		}
		if a.err != nil || !errors.Is(b.err, expected) {
			t.Fatalf("got %v and %v, want one %v", a.err, b.err, expected)
		}
		return a.job
	}
	queued := compete(func(queue *Queue) (Job, error) { return queue.EnqueueArchive(ctx, al) }, ErrJobConflict)
	leased := compete(func(queue *Queue) (Job, error) { return queue.LeaseOne(ctx) }, ErrNoJob)
	if leased.ID != queued.ID || leased.Attempts != 1 {
		t.Fatal(leased)
	}
	if err = q.finish(ctx, leased, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = q.EnqueueArchive(ctx, al); !errors.Is(err, ErrJobConflict) {
		t.Fatalf("stale snapshot: %v", err)
	}
	if err = q.finish(ctx, leased, errors.New("late failure")); !errors.Is(err, ErrJobConflict) {
		t.Fatalf("late finish: %v", err)
	}
	al, err = ms.GetAlbum(ctx, al.ID)
	if err != nil || al.ArchiveState != media.ArchiveGlacier {
		t.Fatal(al, err)
	}
	if _, err = q.EnqueueRestore(ctx, al); err != nil {
		t.Fatal(err)
	}
	if err = worker.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err = ms.DeleteAlbum(ctx, al.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = q.EnqueueArchive(ctx, al); !errors.Is(err, ErrJobConflict) {
		t.Fatal("queued deleted album", err)
	}
}

type restoreFailure struct{ storage.ObjectStore }

func (restoreFailure) RestoreObject(context.Context, string, int, string) error {
	return errors.New("private storage detail")
}

func TestRestoreFailure(t *testing.T) {
	ctx, q, ms, fs, w := setupArchive(t)
	al, err := ms.CreateAlbum(ctx, "sp1", "Trip", "", "a1")
	if err != nil {
		t.Fatal(err)
	}
	raw := testutil.JPEG(t)
	_, err = ms.UploadMedia(ctx, media.UploadOptions{AlbumID: al.ID, UploadedByAccountID: "a1", Filename: "x.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(raw)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.EnqueueArchive(ctx, al); err != nil {
		t.Fatal(err)
	}
	if err = w.tick(ctx); err != nil {
		t.Fatal(err)
	}
	al, err = ms.GetAlbum(ctx, al.ID)
	if err != nil {
		t.Fatal(err)
	}
	job, err := q.EnqueueRestore(ctx, al)
	if err != nil {
		t.Fatal(err)
	}
	w.store = restoreFailure{fs}
	if err = w.tick(ctx); err == nil {
		t.Fatal("failed restore reported success")
	}
	job, err = q.Get(ctx, job.ID)
	if err != nil || job.Status != StatusFailed || job.Error != "Storage operation failed" {
		t.Fatal(job, err)
	}
	al, err = ms.GetAlbum(ctx, al.ID)
	if err != nil || al.ArchiveState != media.ArchiveGlacier {
		t.Fatal(al, err)
	}
}
