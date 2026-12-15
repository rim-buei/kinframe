package jobs

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
)

type fakeRemote struct {
	storage.ObjectStore
	calls map[string]int
	fail  bool
}

func (f *fakeRemote) ReconcileOriginal(_ context.Context, key, target string) (string, error) {
	f.calls[key]++
	if f.fail && key == "b" {
		return "", errors.New("copy failed")
	}
	if target == storage.ClassStandard && key == "b" && f.calls[key] == 2 {
		return storage.ClassGlacier, nil
	}
	return target, nil
}
func TestRemoteCheckpoint(t *testing.T) {
	for _, fail := range []bool{false, true} {
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "s3.db")
		database, err := db.OpenS3(path, "family", "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = database.Exec(`INSERT INTO accounts(id,provider,provider_subject,email)VALUES('u','google','u','u@example.org');
 INSERT INTO spaces(id,name,created_by_account_id)VALUES('s','s','u');
 INSERT INTO albums(id,space_id,title,created_by_account_id)VALUES('album','s','album','u');
 INSERT INTO media(id,album_id,space_id,kind,object_key,byte_size,content_type,sha256_hex,uploaded_by_account_id)
 SELECT k,'album','s','photo',k,100,'image/jpeg',lower(hex(zeroblob(32))),'u' FROM (SELECT 'a' k UNION ALL SELECT 'b');`)
		if err != nil {
			t.Fatal(err)
		}
		remote := &fakeRemote{calls: make(map[string]int), fail: fail}
		worker := NewWorker(config.Config{}, database, slog.Default(), remote)
		album, err := worker.media.GetAlbum(ctx, "album")
		if err != nil {
			t.Fatal(err)
		}
		archive, err := worker.queue.EnqueueArchive(ctx, album)
		if err != nil {
			t.Fatal(err)
		}
		if err = worker.tick(ctx); (err != nil) != fail {
			t.Fatal(err)
		}
		album, err = worker.media.GetAlbum(ctx, "album")
		if err != nil || album.ArchiveState != media.ArchiveGlacier {
			t.Fatal(album, err)
		}
		archive, err = worker.queue.Get(ctx, archive.ID)
		if err != nil || archive.Total != 2 || archive.Completed+archive.Failed != 2 || (archive.Failed == 1) != fail {
			t.Fatal(archive, err)
		}
		remote.fail = false
		job, err := worker.queue.EnqueueRestore(ctx, album)
		if err != nil {
			t.Fatal(err)
		}
		if err = worker.tick(ctx); err != nil {
			t.Fatal(err)
		}
		job, err = worker.queue.Get(ctx, job.ID)
		if err != nil || job.Status != StatusQueued || job.ProgressPct != 50 {
			t.Fatal(job, err)
		}
		if _, err = worker.queue.LeaseOne(ctx); !errors.Is(err, ErrNoJob) {
			t.Fatal(err)
		}
		if err = database.Close(); err != nil {
			t.Fatal(err)
		}
		database, err = db.OpenS3(path, "family", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = database.Exec("UPDATE jobs SET run_after=datetime('now') WHERE id=?", job.ID); err != nil {
			t.Fatal(err)
		}
		worker = NewWorker(config.Config{}, database, slog.Default(), remote)
		if err = worker.tick(ctx); err != nil {
			t.Fatal(err)
		}
		album, err = worker.media.GetAlbum(ctx, "album")
		if err != nil || album.ArchiveState != media.ArchiveHot || remote.calls["a"] != 2 || remote.calls["b"] != 3 {
			t.Fatal(album, remote.calls, err)
		}
		database.Close()
	}
}
