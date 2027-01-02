package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/validation"
)

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// The scheduled sweep recovers interrupted jobs and missed queue submissions.
func (a *app) sweep(ctx context.Context) error {
	out, err := a.db.Query(ctx, &dynamodb.QueryInput{TableName: &a.table, IndexName: aws.String("DueWork"), KeyConditionExpression: aws.String("#w = :w AND #d <= :t"), ExpressionAttributeNames: map[string]string{"#w": "Work", "#d": "Due"}, ExpressionAttributeValues: attrs{":w": str(workPending), ":t": number(now())}, Limit: aws.Int32(100)})
	if err != nil {
		return err
	}
	var rows []metadata
	if err = av.UnmarshalListOfMaps(out.Items, &rows); err != nil {
		return err
	}
	for _, r := range rows {
		if err = a.send(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) handleWork(ctx context.Context, event events.SQSEvent) error {
	if len(event.Records) == 0 {
		return a.sweep(ctx)
	}
	for _, msg := range event.Records {
		body := strings.Trim(msg.Body, `"`)
		key, upload := strings.CutPrefix(body, "incoming/")
		pk, sk, ok := strings.Cut(key, "/")
		if !ok {
			return invalid
		}
		var err error
		switch {
		case sk == emptyTrashKey && !upload:
			err = runTask(ctx, a, pk, sk, false, a.emptyTrashPage)
		case sk == autoArchiveKey && !upload:
			err = runSteps(ctx, func() (bool, error) { return a.autoArchivePage(ctx, pk) })
		case strings.HasPrefix(sk, "M-"):
			err = runTask(ctx, a, pk, sk, upload, a.mediaStep)
		case strings.HasPrefix(sk, "A-") && !upload:
			err = runTask(ctx, a, pk, sk, false, a.albumStep)
		case strings.HasPrefix(sk, "Z-") && !upload:
			err = runTask(ctx, a, pk, sk, false, a.export)
		default:
			return invalid
		}
		if err != nil {
			return err
		}
	}
	return nil
}

const maxAttempts = 5

func permanentFailure(state string, err error) bool {
	var input validation.Error
	switch state {
	case stateUploading:
		return errors.Is(err, invalid) || errors.As(err, &input)
	case stateExport:
		return errors.Is(err, missing) || errors.Is(err, denied) || errors.Is(err, invalid)
	}
	return false
}

func failureState(state string) string {
	switch state {
	case stateDeleting:
		return stateDeleteFailed
	case statePurging:
		return statePurgeFailed
	default:
		return stateFailed
	}
}

// Persist the cleanup claim before deleting any objects. A lost queue
// message or timeout is recovered by the same sweep as ordinary purges.
func failTask(row interface {
	job() *task
	finish(string)
}) {
	if m, ok := row.(*mediaItem); ok && m.State == stateUploading && !m.Accounted {
		m.CopyFrom = nil
		m.finish(statePurging)
		m.FailedImport = true
		m.schedule(0)
		return
	}
	row.finish(failureState(row.job().State))
}

// Only the scheduled sweep dispatches work from the worker to SQS. Each
// successful step commits its cursor before requesting another local step.
// A budget stop therefore leaves a due, unclaimed job for the next sweep.
const maxWorkerSteps = 32

func timeLeft(ctx context.Context, minimum time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || time.Until(deadline) >= minimum
}

func runSteps(ctx context.Context, next func() (bool, error)) error {
	for range maxWorkerSteps {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !timeLeft(ctx, time.Minute) {
			break
		}
		more, err := next()
		if err != nil || !more {
			return err
		}
	}
	return nil
}

type taskPointer[T item] interface {
	*T
	job() *task
	finish(string)
}

func runTask[T item, P taskPointer[T]](ctx context.Context, a *app, pk, sk string, upload bool, step func(context.Context, P) error) error {
	return runSteps(ctx, func() (bool, error) {
		more, err := runStep(ctx, a, pk, sk, upload, step)
		// Only the initial S3 notification may reopen an interrupted upload.
		upload = false
		return more, err
	})
}

// Claim a revision before performing side effects. Roll back in-memory changes
// on failure so the next attempt starts at the last committed checkpoint.
func runStep[T item, P taskPointer[T]](ctx context.Context, a *app, pk, sk string, upload bool, step func(context.Context, P) error) (bool, error) {
	row, err := loadItem[T](ctx, a, pk, sk)
	if errors.Is(err, missing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	r := P(&row).job()
	// A long POST can finish after the sweep found no staged object. Only a
	// new S3 event can reopen it, and only while the album still accepts uploads.
	if upload && r.State == stateInterrupted && r.Expires > now() {
		al, err := get[album](ctx, a, r.Space, pk)
		if errors.Is(err, missing) || (err == nil && al.State != stateHot) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		r.State, r.Expires = stateUploading, 0
		r.schedule(0)
		if err := a.save(ctx, al, row); err != nil {
			return false, err
		}
		r.Rev++
	}
	if upload && r.State != stateUploading {
		return false, nil
	}
	firstUpload := upload && r.Attempts == 0
	if r.Work != workPending || (r.Due > now() && !firstUpload) {
		return false, nil
	}
	// TTL deletion is asynchronous. Retire expired exports immediately so
	// the earliest 100 due keys cannot crowd out newer work.
	if r.Expires != 0 && r.Expires <= now() {
		P(&row).finish(stateFailed)
		return false, a.save(ctx, row)
	}
	if r.State == stateAlbumTrash {
		r.State = stateDeleting
	}
	if r.State == stateTrash {
		r.State = statePurging
	}
	// A hard Lambda timeout leaves the claim in place. Count abandoned
	// leases too, even if the previous invocation never reached commit.
	if r.Attempts >= maxAttempts {
		failTask(P(&row))
		if err := a.save(ctx, row); err != nil {
			return false, err
		}
		log.Printf("task_exhausted state=%s item=%s reason=expired_lease", r.State, r.SK)
		return r.Work == workPending, nil
	}
	r.Due = now() + 360
	r.Attempts++
	if err = a.save(ctx, row); err != nil {
		return false, err
	}
	r.Rev++
	original := row
	// Reserve time for the final transaction after a slow AWS request.
	timeout := 270 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline)-15*time.Second)
	}
	stepCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	exhausted := false
	if err = step(stepCtx, &row); err != nil {
		log.Printf("task_error state=%s attempt=%d type=%T", r.State, r.Attempts, err)
		row = original
		permanent := permanentFailure(r.State, err)
		if permanent || r.Attempts >= maxAttempts {
			exhausted = !permanent
			failTask(P(&row))
		} else {
			r.schedule(120)
		}
	} else {
		r.Attempts = 0
	}
	before, after := usageOf(original), usageOf(row)
	if before == after {
		err = a.save(ctx, row)
	} else {
		delta := spaceUsage{Size: after.Size - before.Size, PreviewBytes: after.PreviewBytes - before.PreviewBytes, Photos: after.Photos - before.Photos, Videos: after.Videos - before.Videos}
		if m, ok := any(&row).(*mediaItem); ok && delta.Size > 0 {
			err = a.publishImport(ctx, m, delta)
		} else {
			err = retryUsageCommit(ctx, r.SK, func() error {
				return a.commit(ctx, r.Space, delta, row)
			})
		}
	}
	if err != nil {
		return false, err
	}
	if exhausted {
		log.Printf("task_exhausted state=%s item=%s reason=step_error", r.State, r.SK)
	}
	return r.Work == workPending && r.Due <= now(), nil
}

// Concurrent imports share the space counter and often the same album.
// Retry only the atomic write, keeping the completed S3 work and task lease.
func retryUsageCommit(ctx context.Context, sk string, commit func() error) error {
	const maxRetries = 7
	for retries := 0; ; retries++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := commit()
		if err == nil {
			if retries > 0 {
				log.Printf("usage_commit_recovered item=%s retries=%d", sk, retries)
			}
			return nil
		}
		if !transactionConflict(err, false) {
			return err
		}
		if retries == maxRetries {
			log.Printf("usage_commit_conflict item=%s retries=%d", sk, retries)
			return err
		}
		// Full jitter, with less than 2.54 seconds of total backoff.
		delay := rand.N((20 * time.Millisecond) << retries)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func usageOf(row item) spaceUsage {
	var usage spaceUsage
	if m, ok := row.(mediaItem); ok {
		usage.add(m)
	}
	return usage
}

func (a *app) albumStep(ctx context.Context, r *album) error {
	switch r.State {
	case stateDeleting:
		return a.deleteAlbumPage(ctx, r)
	case stateArchiving, stateRestoring:
		return a.transition(ctx, r)
	}
	return invalid
}

func (m mediaItem) objectKeys() []string {
	return []string{storage.OriginalKey(m.Space, m.SK), storage.ThumbKey(m.Space, m.SK), storage.PreviewKey(m.Space, m.SK)}
}

func (a *app) mediaStep(ctx context.Context, r *mediaItem) error {
	switch r.State {
	case stateUploading:
		if r.CopyFrom != nil {
			return a.copyMedia(ctx, r)
		}
		return a.ingest(ctx, r)
	case stateTrash, statePurging:
		keys := r.objectKeys()
		if r.FailedImport {
			keys = append(keys, "incoming/"+r.PK+"/"+r.SK)
		}
		for _, key := range keys {
			if err := a.objects.Delete(ctx, key); err != nil {
				return err
			}
		}
		r.Accounted = false
		if r.FailedImport {
			r.FailedImport = false
			if r.Duplicate {
				r.finish(stateDuplicate)
				r.Expires = now() + 3600
				return nil
			}
			r.finish(stateFailed)
			return nil
		}
		r.finish(stateDeleted)
		r.Expires = now() + 3600
		return nil
	}
	return invalid
}

func (a *app) ingest(ctx context.Context, r *mediaItem) error {
	if !a.validUploadSize(r.Size) {
		return invalid
	}
	key := "incoming/" + r.PK + "/" + r.SK
	src, err := a.objects.Get(ctx, key)
	if err != nil {
		start := r.UploadedAt()
		if start.IsZero() || now() < start.Unix()+int64(uploadCheckDelay/time.Second) {
			return err
		}
		absent, checkErr := a.objects.UploadMissing(ctx, key, err)
		if !absent {
			return checkErr
		}
		// A previous attempt may have written some final objects. Leave the
		// incoming key alone in case the browser is still sending its POST.
		if r.Attempts > 1 {
			for _, k := range r.objectKeys() {
				if err := a.objects.Delete(ctx, k); err != nil {
					return err
				}
			}
		}
		r.finish(stateInterrupted)
		r.Expires = now() + 86400
		return nil
	}
	defer src.Close()
	f, err := os.CreateTemp("", "import-*")
	if err != nil {
		return err
	}
	defer f.Close()
	// Release disk space even if a large import hits the Lambda timeout.
	if err := os.Remove(f.Name()); err != nil {
		return err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(src, r.Size+1))
	if err != nil {
		return err
	}
	if n != r.Size {
		return invalid
	}
	r.SHA256 = fmt.Sprintf("%x", sum.Sum(nil))
	duplicate, err := a.duplicate(ctx, r)
	if err != nil {
		return err
	}
	if duplicate {
		r.skipDuplicate()
		return nil
	}
	th, pr, mime, info, err := media.ProcessFile(ctx, f, n, media.Kind(r.Kind), r.MIME)
	if err != nil {
		return err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return err
	}
	if err = a.objects.Put(ctx, storage.OriginalKey(r.Space, r.SK), f, mime); err != nil {
		return err
	}
	if err = a.objects.Put(ctx, storage.ThumbKey(r.Space, r.SK), bytes.NewReader(th.JPEG), "image/jpeg"); err != nil {
		return err
	}
	if err = a.objects.Put(ctx, storage.PreviewKey(r.Space, r.SK), bytes.NewReader(pr.JPEG), "image/jpeg"); err != nil {
		return err
	}
	r.Accounted = true
	r.PreviewBytes = int64(len(th.JPEG) + len(pr.JPEG))
	r.MIME = mime
	r.Captured = info.Captured
	r.Details = &info.Details
	r.finish(stateReady)
	return nil
}

// Advance a bounded page. Wait for outstanding uploads and Glacier retrievals
// without keeping a Lambda invocation open.
func (a *app) transition(ctx context.Context, r *album) error {
	rows, next, err := list[mediaItem](ctx, a, r.SK, "M-", r.Cursor)
	if err != nil {
		return err
	}
	target, state := storage.ClassStandard, stateHot
	if r.State == stateArchiving {
		target = r.ArchiveOption().Class
		if target == "" {
			return invalid
		}
		state = stateGlacier
	}
	for i, m := range rows {
		if i > 0 && !timeLeft(ctx, 30*time.Second) {
			next = rows[i-1].SK
			break
		}
		if m.State == stateUploading {
			r.Waiting = true
			continue
		}
		if m.State != stateReady {
			continue
		}
		actual, err := a.objects.ReconcileOriginal(ctx, storage.OriginalKey(r.Space, m.SK), target)
		if err != nil {
			return err
		}
		if actual != target {
			r.Waiting = true
		}
	}
	if next != "" {
		r.Cursor = next
		r.schedule(0)
		return nil
	}
	if r.Waiting {
		r.Cursor = ""
		r.Waiting = false
		r.schedule(600)
		return nil
	}
	if state == stateHot {
		r.ArchiveClass = ""
		r.LastMediaChangeAt = now()
	}
	r.finish(state)
	return nil
}

func (a *app) notify(ctx context.Context, r item) {
	if err := a.send(ctx, r); err != nil {
		log.Printf("scheduled retry for %s: %T", r.meta().SK, err)
	}
}
