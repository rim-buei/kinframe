package jobs

import (
	"errors"
	"testing"

	"github.com/rim-buei/kinframe/internal/media"
)

func TestRecoverAbandonedJob(t *testing.T) {
	ctx, q, m, _, w := setupArchive(t)
	a, err := m.CreateAlbum(ctx, "sp1", "Trip", "", "a1")
	if err != nil {
		t.Fatal(err)
	}
	created, err := q.EnqueueArchive(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	old, err := q.LeaseOne(ctx)
	if err != nil {
		t.Fatal(err)
	}
	expire := func() {
		t.Helper()
		if _, err := q.db.Exec("UPDATE jobs SET updated_at=datetime('now','-1 day') WHERE id=?", old.ID); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	if err = q.renew(ctx, old, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = q.LeaseOne(ctx); !errors.Is(err, ErrNoJob) {
		t.Fatal("live worker displaced", err)
	}
	expire()
	replacement := NewQueue(q.db)
	job, err := replacement.LeaseOne(ctx)
	if err != nil || job.ID != created.ID || job.Attempts != 2 {
		t.Fatal(job, err)
	}
	if err = q.renew(ctx, old, nil); !errors.Is(err, ErrJobConflict) {
		t.Fatal("late renewal", err)
	}
	if err = q.finish(ctx, old, nil); !errors.Is(err, ErrJobConflict) {
		t.Fatal("late finish", err)
	}
	expire()
	if err = w.tick(ctx); err != nil {
		t.Fatal(err)
	}
	a, err = m.GetAlbum(ctx, a.ID)
	if err != nil || a.ArchiveState != media.ArchiveGlacier {
		t.Fatal(a, err)
	}
}
