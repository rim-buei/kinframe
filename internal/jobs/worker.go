// Package jobs implements the SQLite-backed album archive/restore worker.
package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
)

// Worker leases jobs and transitions originals between hot and Glacier.
type Worker struct {
	cfg      config.Config
	logger   *slog.Logger
	store    storage.ObjectStore
	queue    *Queue
	media    *media.Store
	interval time.Duration
}

// NewWorker constructs a worker with the configured object store.
func NewWorker(cfg config.Config, db *sql.DB, logger *slog.Logger, store storage.ObjectStore) *Worker {
	return &Worker{
		cfg:      cfg,
		logger:   logger,
		store:    store,
		queue:    NewQueue(db),
		media:    media.NewStore(db, store, cfg.MaxUploadBytes),
		interval: 2 * time.Second,
	}
}

// Run loops until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	w.writeHeartbeat()
	cleanupCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.runCleanup(cleanupCtx)
	}()
	defer func() { cancel(); <-done }()

	for {
		select {
		case <-ctx.Done():
			w.logger.Info("worker stopping")
			return nil
		case <-ticker.C:
			w.writeHeartbeat()
			if err := w.tick(ctx); err != nil && !errors.Is(err, ErrNoJob) {
				w.logger.Warn("worker tick", "err", err)
			}
		}
	}
}

func (w *Worker) tick(ctx context.Context) error {
	job, err := w.queue.LeaseOne(ctx)
	if err != nil {
		return err
	}
	w.logger.Info("leased job", "id", job.ID, "type", job.Type, "album_id", job.AlbumID)
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(leaseTimeout / 5)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				if err := w.queue.renew(runCtx, job, nil); err != nil {
					if runCtx.Err() == nil {
						w.logger.Warn("renew job lease", "id", job.ID, "err", err)
					}
					stop()
					return
				}
				w.writeHeartbeat()
			}
		}
	}()
	runErr := w.runJob(runCtx, job)
	stop()
	<-done
	_, remote := w.store.(remoteArchive)
	if remote && (errors.Is(runErr, errWaiting) || ctx.Err() != nil && runErr != nil) {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return w.queue.deferRemote(finishCtx, job, ctx.Err() != nil)
	}
	if runErr != nil && job.Type == TypeAlbumArchive && !errors.Is(runErr, ErrJobConflict) && remote {
		// An archived S3 object cannot be rolled back synchronously. Leave
		// originals locked and allow the owner to request a full restore.
		runErr = errors.Join(runErr, errIncompleteRollback)
	} else if runErr != nil && job.Type == TypeAlbumArchive && !errors.Is(runErr, ErrJobConflict) {
		if rollbackErr := w.rollbackArchive(ctx, job); rollbackErr != nil {
			runErr = errors.Join(runErr, errIncompleteRollback, rollbackErr)
		}
	}
	// Graceful shutdown must still record the outcome of an already leased job.
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := w.queue.finish(finishCtx, job, runErr); err != nil {
		return fmt.Errorf("finish job %s: %w", job.ID, errors.Join(runErr, err))
	}
	if runErr != nil {
		return fmt.Errorf("job %s: %w", job.ID, runErr)
	}
	return nil
}

func (w *Worker) runJob(ctx context.Context, job Job) error {
	if remote, ok := w.store.(remoteArchive); ok {
		return w.runRemote(ctx, job, remote)
	}
	keys, err := w.media.ListOriginalKeys(ctx, job.AlbumID)
	if err != nil {
		return err
	}
	total := len(keys)
	lastProgress := 0

	glacierClass := w.cfg.GlacierStorageClass
	if glacierClass == "" {
		glacierClass = storage.ClassGlacier
	}

	for i, key := range keys {
		if err := w.queue.checkLease(ctx, job); err != nil {
			return err
		}
		switch job.Type {
		case TypeAlbumArchive:
			if err := w.store.TransitionStorageClass(ctx, key, glacierClass); err != nil {
				return w.recordFailure(ctx, job, key, err)
			}
		case TypeAlbumRestore:
			if err := w.store.RestoreObject(ctx, key, 7, "Standard"); err != nil {
				return w.recordFailure(ctx, job, key, err)
			}
			if err := w.queue.checkLease(ctx, job); err != nil {
				return err
			}
			if err := w.store.TransitionStorageClass(ctx, key, storage.ClassStandard); err != nil {
				return w.recordFailure(ctx, job, key, err)
			}
		default:
			return fmt.Errorf("unknown job type %s", job.Type)
		}
		if err := w.recordObject(ctx, job, key, "succeeded"); err != nil {
			return err
		}
		pct := ((i + 1) * 100) / total
		if pct > lastProgress && pct < 100 {
			if err := w.queue.renew(ctx, job, &pct); err != nil {
				return fmt.Errorf("update progress: %w", err)
			}
			lastProgress = pct
		}
	}
	return nil
}

func (w *Worker) writeHeartbeat() {
	if w.cfg.RuntimeDir == "" {
		return
	}
	path := filepath.Join(w.cfg.RuntimeDir, "worker.heartbeat")
	if err := os.WriteFile(path, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		w.logger.Warn("write worker heartbeat", "err", err)
	}
}

// Reconcile every original, including keys changed by an earlier attempt.
// Only advertise a hot album once all objects are back in standard storage.
func (w *Worker) rollbackArchive(parent context.Context, job Job) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Minute)
	defer cancel()
	keys, err := w.media.ListOriginalKeys(ctx, job.AlbumID)
	if err != nil {
		return err
	}
	var first error
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.queue.checkLease(ctx, job); err != nil {
			return err
		}
		if err := w.store.TransitionStorageClass(ctx, key, storage.ClassStandard); err != nil && first == nil {
			first = fmt.Errorf("rollback %s: %w", key, err)
		}
	}
	return first
}

// Keep storage cleanup independent of long-running archive jobs.
func (w *Worker) runCleanup(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		if err := w.media.ExpireTrash(ctx, w.cfg.TrashRetentionDays); err != nil {
			w.logger.Warn("expire trash", "err", err)
		}
		if err := w.media.CleanupObjects(ctx); err != nil {
			w.logger.Warn("clean up deleted objects", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Record the forward operation independently of any compensating rollback.
func (w *Worker) recordObject(ctx context.Context, j Job, key, status string) error {
	result, err := w.queue.db.ExecContext(ctx, "UPDATE job_objects SET status=? WHERE job_id=? AND object_key=? AND EXISTS(SELECT 1 FROM jobs WHERE id=? AND attempts=? AND status='running')", status, j.ID, key, j.ID, j.Attempts)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrJobConflict
	}
	return err
}

func (w *Worker) recordFailure(ctx context.Context, j Job, key string, cause error) error {
	return errors.Join(fmt.Errorf("process %s: %w", key, cause), w.recordObject(ctx, j, key, "failed"))
}
