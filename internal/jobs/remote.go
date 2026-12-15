package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	database "github.com/rim-buei/kinframe/internal/db"
	"time"

	"github.com/rim-buei/kinframe/internal/storage"
)

type remoteArchive interface {
	ReconcileOriginal(ctx context.Context, key, target string) (string, error)
}

var errWaiting = errors.New("waiting for Glacier retrieval")

func (q *Queue) deferRemote(ctx context.Context, j Job, interrupted bool) error {
	delay := "+10 minutes"
	if interrupted {
		delay = "+0 seconds"
	}
	result, err := q.db.ExecContext(ctx, `UPDATE jobs SET status='queued',run_after=datetime('now',?),updated_at=datetime('now')
 WHERE id=? AND status='running' AND attempts=?`, delay, j.ID, j.Attempts)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrJobConflict
	}
	return err
}

// Checkpoints are fenced by the same lease as the job. Recheck S3 after
// a lost response, but skip completed copies on later polling rounds.
func (w *Worker) runRemote(ctx context.Context, j Job, remote remoteArchive) error {
	target := storage.ClassStandard
	if j.Type == TypeAlbumArchive {
		target = w.cfg.GlacierStorageClass
		if target == "" {
			target = storage.ClassGlacier
		}
	}
	rows, err := w.queue.db.QueryContext(ctx, `SELECT m.object_key,coalesce(s.completed_job_id,'')=?
 FROM media m LEFT JOIN original_storage s ON m.object_key=s.object_key
 WHERE m.album_id=? AND m.deleted_at IS NULL ORDER BY m.id`, j.ID, j.AlbumID)
	if err != nil {
		return err
	}
	var keys []string
	completed := 0
	for rows.Next() {
		var key string
		var done bool
		if err := rows.Scan(&key, &done); err != nil {
			rows.Close()
			return err
		}
		if done {
			completed++
		} else {
			keys = append(keys, key)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	total := len(keys) + completed
	progress := j.ProgressPct
	for _, key := range keys {
		if err := w.queue.checkLease(ctx, j); err != nil {
			return err
		}
		op, cancel := context.WithTimeout(ctx, 4*time.Minute)
		class, opErr := remote.ReconcileOriginal(op, key, target)
		cancel()
		if opErr != nil {
			return w.recordFailure(ctx, j, key, fmt.Errorf("reconcile original: %w", opErr))
		}
		var checkpoint any
		if class == target {
			checkpoint = j.ID
			completed++
		}
		err = database.WithTx(ctx, w.queue.db, func(tx *sql.Tx) error {
			result, err := tx.ExecContext(ctx, `INSERT INTO original_storage(object_key,storage_class,completed_job_id)
 SELECT ?,?,? WHERE EXISTS(SELECT 1 FROM jobs WHERE id=? AND status='running' AND attempts=?)
 ON CONFLICT(object_key) DO UPDATE SET storage_class=excluded.storage_class,completed_job_id=excluded.completed_job_id`, key, class, checkpoint, j.ID, j.Attempts)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrJobConflict
			}
			if checkpoint != nil {
				return updateOne(ctx, tx, "UPDATE job_objects SET status='succeeded' WHERE job_id=? AND object_key=?", j.ID, key)
			}
			return nil
		})
		if err != nil {
			return err
		}
		pct := completed * 100 / total
		if pct > progress && pct < 100 {
			if err := w.queue.renew(ctx, j, &pct); err != nil {
				return err
			}
			progress = pct
		}
	}
	if completed < total {
		return errWaiting
	}
	return nil
}
