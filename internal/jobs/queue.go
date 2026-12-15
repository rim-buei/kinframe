package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	database "github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/media"
)

// JobType is album_archive or album_restore.
type JobType string

const (
	TypeAlbumArchive JobType = "album_archive"
	TypeAlbumRestore JobType = "album_restore"
)

// Status values for jobs.status.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

// Job is a row from the jobs table.
type Job struct {
	ID                       string
	Type                     JobType
	AlbumID                  string
	SpaceID                  string
	Status                   Status
	ProgressPct              int
	Total, Completed, Failed int
	Error                    string
	Attempts                 int
	RunAfter                 time.Time
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

var (
	errIncompleteRollback = errors.New("archive rollback incomplete")
	ErrJobConflict        = errors.New("album or job state has changed")
	ErrNoJob              = errors.New("no job available")
)

// Queue creates and leases SQLite-backed jobs.
type Queue struct {
	db *sql.DB
}

// NewQueue wraps the database.
func NewQueue(db *sql.DB) *Queue { return &Queue{db: db} }

// EnqueueArchive and EnqueueRestore claim the album before inserting a job.
// The caller's album snapshot may already be stale.
func (q *Queue) EnqueueArchive(ctx context.Context, album media.Album) (Job, error) {
	return q.enqueue(ctx, album, TypeAlbumArchive)
}

func (q *Queue) EnqueueRestore(ctx context.Context, album media.Album) (Job, error) {
	return q.enqueue(ctx, album, TypeAlbumRestore)
}

type transition struct {
	from, running, to media.ArchiveState
}

func (typ JobType) transition() (transition, error) {
	switch typ {
	case TypeAlbumArchive:
		return transition{media.ArchiveHot, media.ArchiveArchiving, media.ArchiveGlacier}, nil
	case TypeAlbumRestore:
		return transition{media.ArchiveGlacier, media.ArchiveRestoring, media.ArchiveHot}, nil
	default:
		return transition{}, fmt.Errorf("unknown job type %q", typ)
	}
}

const jobColumns = "id, type, album_id, space_id, status, progress_pct, error, attempts, run_after, created_at, updated_at"

func (q *Queue) enqueue(ctx context.Context, album media.Album, typ JobType) (Job, error) {
	tr, err := typ.transition()
	if err != nil {
		return Job{}, err
	}
	id := uuid.NewString()
	var job Job
	err = database.WithTx(ctx, q.db, func(tx *sql.Tx) error {
		if err := updateOne(ctx, tx, `
UPDATE albums SET archive_state=?, archive_job_id=?, updated_at=datetime('now')
WHERE id=? AND space_id=? AND archive_state=? AND deleted_at IS NULL
AND EXISTS (SELECT 1 FROM spaces WHERE id=albums.space_id AND deleted_at IS NULL)
AND NOT EXISTS (SELECT 1 FROM jobs WHERE album_id=albums.id AND status IN ('queued','running'))
`, tr.running, id, album.ID, album.SpaceID, tr.from); err != nil {
			return err
		}
		var scanErr error
		job, scanErr = scanJob(tx.QueryRowContext(ctx, `
INSERT INTO jobs (id,type,album_id,space_id,status)
VALUES (?,?,?,?,'queued') RETURNING `+jobColumns, id, typ, album.ID, album.SpaceID))
		if scanErr != nil {
			return scanErr
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO job_objects(job_id,object_key) SELECT ?,object_key FROM media WHERE album_id=? AND deleted_at IS NULL", id, album.ID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		job.Total = int(n)
		return err
	})
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

func updateOne(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	result, err := tx.ExecContext(ctx, query, args...)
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
	return nil
}

func (q *Queue) Get(ctx context.Context, id string) (Job, error) {
	j, err := scanJob(q.db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM jobs WHERE id=?", id))
	if err != nil {
		return j, err
	}
	err = q.db.QueryRowContext(ctx, "SELECT count(*),count(*) FILTER(WHERE status='succeeded'),count(*) FILTER(WHERE status='failed') FROM job_objects WHERE job_id=?", id).Scan(&j.Total, &j.Completed, &j.Failed)
	return j, err
}

const leaseTimeout = 5 * time.Minute

// LeaseOne replays abandoned jobs from the start. The attempt number fences
// progress and completion writes from the previous worker.
func (q *Queue) LeaseOne(ctx context.Context) (Job, error) {
	return scanJob(q.db.QueryRowContext(ctx, `
UPDATE jobs SET status='running', attempts=attempts+1, updated_at=datetime('now')
WHERE id=(SELECT id FROM jobs WHERE
 (status='queued' AND run_after<=datetime('now'))
 OR (status='running' AND updated_at<=datetime('now',?))
 ORDER BY created_at,sequence LIMIT 1)
RETURNING `+jobColumns, fmt.Sprintf("-%d seconds", int(leaseTimeout.Seconds()))))
}

func (q *Queue) checkLease(ctx context.Context, job Job) error {
	var owned bool
	err := q.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM jobs
 WHERE id=? AND status='running' AND attempts=?)`, job.ID, job.Attempts).Scan(&owned)
	if err == nil && !owned {
		return ErrJobConflict
	}
	return err
}

// A nil progress value renews the lease during slow object operations.
func (q *Queue) renew(ctx context.Context, job Job, progress *int) error {
	result, err := q.db.ExecContext(ctx, `
UPDATE jobs SET progress_pct=COALESCE(?,progress_pct), updated_at=datetime('now')
WHERE id=? AND status='running' AND attempts=?
`, progress, job.ID, job.Attempts)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrJobConflict
	}
	return err
}

// finish changes both rows or neither. A late worker cannot overwrite a newer job.
func (q *Queue) finish(ctx context.Context, job Job, failure error) error {
	tr, err := job.Type.transition()
	if err != nil {
		return err
	}
	status, state := StatusSucceeded, tr.to
	var message any
	if failure != nil {
		status, state, message = StatusFailed, tr.from, "Storage operation failed"
		if errors.Is(failure, errIncompleteRollback) {
			state = media.ArchiveGlacier
		}
	}
	return database.WithTx(ctx, q.db, func(tx *sql.Tx) error {
		if err := updateOne(ctx, tx, `
UPDATE jobs SET status=?, error=?, updated_at=datetime('now'),
 progress_pct=CASE WHEN ?='succeeded' THEN 100 ELSE progress_pct END
WHERE id=? AND album_id=? AND type=? AND status='running' AND attempts=?
`, status, message, status, job.ID, job.AlbumID, job.Type, job.Attempts); err != nil {
			return err
		}
		return updateOne(ctx, tx, `
UPDATE albums SET archive_state=?, updated_at=datetime('now')
WHERE id=? AND archive_job_id=? AND archive_state=?
`, state, job.AlbumID, job.ID, tr.running)
	})
}

type scannable interface {
	Scan(dest ...any) error
}

func scanJob(row scannable) (Job, error) {
	var j Job
	var typ, status string
	var errMsg sql.NullString
	err := row.Scan(&j.ID, &typ, &j.AlbumID, &j.SpaceID, &status, &j.ProgressPct, &errMsg, &j.Attempts, database.Time(&j.RunAfter), database.Time(&j.CreatedAt), database.Time(&j.UpdatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNoJob
	}
	if err != nil {
		return Job{}, err
	}
	j.Type = JobType(typ)
	j.Status = Status(status)
	j.Error = errMsg.String

	return j, nil
}
