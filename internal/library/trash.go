package library

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

// DynamoDB's cursor can point to a page of entirely unrelated media.
// Offer another batch only when we actually find a 49th trash item.
func (a *app) trashPage(ctx context.Context, ui *screen, after string) error {
	in := &dynamodb.QueryInput{
		TableName: &a.table, ConsistentRead: aws.Bool(true), ScanIndexForward: aws.Bool(false),
		KeyConditionExpression:    aws.String("PK = :pk AND begins_with(SK, :prefix)"),
		FilterExpression:          aws.String("#state IN (:trash, :failed)"),
		ExpressionAttributeNames:  map[string]string{"#state": "State"},
		ExpressionAttributeValues: attrs{":pk": str(ui.Album.SK), ":prefix": str("M-"), ":trash": str(stateTrash), ":failed": str(statePurgeFailed)},
		Limit:                     aws.Int32(96),
	}
	if after != "" {
		if !strings.HasPrefix(after, "M-") {
			return invalid
		}
		in.ExclusiveStartKey = key(ui.Album.SK, after)
	}
	for {
		out, err := a.db.Query(ctx, in)
		if err != nil {
			return err
		}
		for _, row := range out.Items {
			if len(ui.Media) == 48 {
				ui.Next = ui.Media[47].SK
				return nil
			}
			var m mediaItem
			if err := av.UnmarshalMap(row, &m); err != nil {
				return err
			}
			ui.Media = append(ui.Media, m)
		}
		if len(out.LastEvaluatedKey) == 0 {
			return nil
		}
		in.ExclusiveStartKey = out.LastEvaluatedKey
		in.Limit = nil
	}
}

const emptyTrashKey = "empty-trash"

type trashJob struct {
	task
	ThroughRev                            int64
	Cursor                                string
	Verifying, Waiting, Retrying, Partial bool
}

func (job trashJob) Status() string {
	switch {
	case job.State == stateFailed && job.Partial:
		return "partial"
	case job.Work != "" && job.Retrying:
		return "retrying"
	default:
		return job.State
	}
}

func (ui screen) CanEmptyTrash() bool {
	job := trashJob{ThroughRev: ui.Album.Rev}
	return ui.Manage && ui.Album.State == stateHot && ui.TrashJob.Work == "" &&
		slices.ContainsFunc(ui.Media, job.Includes)
}

func (a *app) emptyTrash(w http.ResponseWriter, r *http.Request, ui screen) error {
	al := ui.Album
	if !ui.Manage || al.State != stateHot || r.URL.Query().Get("view") != "trash" || r.URL.Query().Has("set") {
		return denied
	}
	if r.PostFormValue("confirm") != strconv.FormatInt(al.Rev, 10) {
		return staleSelection
	}
	ctx := r.Context()
	prev, err := loadItem[trashJob](ctx, a, al.SK, emptyTrashKey)
	if err != nil && !errors.Is(err, missing) {
		return err
	}
	if prev.Work != "" {
		return staleSelection
	}
	job := trashJob{
		task:       task{metadata: metadata{PK: al.SK, SK: emptyTrashKey, Rev: prev.Rev}, Space: al.Space, State: emptyTrashKey},
		ThroughRev: al.Rev,
	}
	job.schedule(0)
	if err := a.save(ctx, checkRevision(ui.Space), al, job); err != nil {
		return err
	}
	a.notify(ctx, job)
	return a.redirect(w, r, ui.ListBase("trash"))
}

// Each move to trash records the new album revision. Zero denotes legacy
// trash. Restoring and trashing an item again puts it beyond this cutoff.
func (job trashJob) Includes(m mediaItem) bool {
	return m.TrashRev <= job.ThroughRev && !m.FailedImport &&
		(m.State == stateTrash || m.State == statePurgeFailed)
}

// Save the independent recovery task before touching S3. Process it here
// instead of sending a child message back to the triggering queue.
func (a *app) purgeMedia(ctx context.Context, m mediaItem) error {
	m.finish(statePurging)
	m.schedule(0)
	if err := a.save(ctx, m); err != nil {
		return err
	}
	_, err := runStep(ctx, a, m.PK, m.SK, false, a.mediaStep)
	return err
}

func (a *app) emptyTrashPage(ctx context.Context, job *trashJob) error {
	rows, next, err := list[mediaItem](ctx, a, job.PK, "M-", job.Cursor)
	if err != nil {
		return err
	}
	for i, m := range rows {
		if i > 0 && !timeLeft(ctx, 30*time.Second) {
			next = rows[i-1].SK
			break
		}
		// Each empty operation advances the album revision. Record its cutoff
		// with the child claim, so replaying a page never resets a child's
		// retry budget or includes unrelated purges.
		if m.PurgeBatch != 0 && m.PurgeBatch == job.ThroughRev {
			if job.Verifying && m.State != stateDeleted {
				if m.State == statePurging && m.Work == workPending {
					job.Waiting = true
				} else {
					job.Partial = true
				}
			}
			continue
		}
		if job.Verifying || !job.Includes(m) {
			continue
		}
		m.PurgeBatch = job.ThroughRev
		if err := a.purgeMedia(ctx, m); err != nil {
			return err
		}
	}
	job.Cursor = next
	switch {
	case next != "":
		job.schedule(0)
	case !job.Verifying:
		// A successful runStep may have persisted a retry. Check all pages
		// with consistent reads before reporting completion.
		job.Verifying = true
		job.schedule(0)
	case job.Waiting:
		job.Retrying = true
		job.Waiting, job.Partial = false, false
		job.schedule(120)
	case job.Partial:
		job.finish(stateFailed)
	default:
		job.finish(stateDeleted)
		job.Expires = now() + 3600
	}
	return nil
}

// Round up so the final partial day is still shown as recoverable.
func (t task) DaysLeft() int64 {
	if t.State != stateTrash && t.State != stateAlbumTrash {
		return 0
	}
	return max(0, (t.Due-now()+86399)/86400)
}

func (r album) hidden() bool {
	switch r.State {
	case stateAlbumTrash, stateDeleting, stateDeleteFailed, stateDeleted:
		return true
	}
	return false
}

func (a *app) albumTrash(w http.ResponseWriter, r *http.Request, ui screen, action string) error {
	al := ui.Album
	if !ui.Edit {
		return denied
	}
	switch action {
	case "album-trash":
		if al.State != stateHot && al.State != stateGlacier {
			return invalid
		}
		if al.State == stateGlacier && !ui.Manage {
			return denied
		}
		al.Previous = al.State
		al.State = stateAlbumTrash
		al.CoverToken = id()
		al.schedule(30 * 86400)
	case "album-undo":
		if al.State != stateAlbumTrash || al.Due <= now() {
			return invalid
		}
		al.finish(al.Previous)
		al.LastMediaChangeAt = now()
	case "album-purge":
		if !ui.Manage || r.PostFormValue("confirm") != al.Name {
			return denied
		}
		if al.State != stateAlbumTrash && al.State != stateDeleteFailed {
			return invalid
		}
		al.Previous = al.State
		al.State = stateDeleting
		al.schedule(0)
	default:
		return invalid
	}
	al.touch()
	if err := a.save(r.Context(), checkRevision(ui.Space), al); err != nil {
		return err
	}
	if al.State == stateDeleting {
		a.notify(r.Context(), al)
	}
	path := "/?space=" + al.Space
	if action != "album-trash" {
		path += "&view=trash"
	}
	return a.redirect(w, r, path)
}

// Keep the album locked until all child records have confirmed object removal.
// A worker restart may replay any page without resetting a running lease.
func (a *app) deleteAlbumPage(ctx context.Context, album *album) error {
	rows, next, err := list[mediaItem](ctx, a, album.SK, "M-", album.Cursor)
	if err != nil {
		return err
	}
	for i, m := range rows {
		if i > 0 && !timeLeft(ctx, 30*time.Second) {
			next = rows[i-1].SK
			break
		}
		switch m.State {
		case stateDeleted, stateDuplicate, stateInterrupted:
			continue
		case stateUploading, statePurging:
			album.Waiting = true
		case statePurgeFailed:
			if album.Previous != stateDeleteFailed {
				return invalid
			}
			fallthrough
		default:
			if err := a.purgeMedia(ctx, m); err != nil {
				return err
			}
			album.Waiting = true
		}
	}
	album.Cursor = next
	switch {
	case next != "":
		album.schedule(0)
	case album.Waiting:
		album.Previous = stateAlbumTrash
		album.Waiting = false
		album.schedule(60)
	default:
		// No new links can commit against a locked album revision. Drain
		// up to 48 links and their lookups per transaction (96 writes).
		links, more, err := list[sharingLink](ctx, a, album.SK, "H-", "")
		if err != nil {
			return err
		}
		if len(links) > 0 {
			deletes := make([]item, 0, 2*len(links))
			for _, link := range links {
				deletes = append(deletes, link.deletes()...)
			}
			if err := a.save(ctx, deletes...); err != nil {
				return err
			}
		}
		if more != "" {
			album.schedule(0)
			return nil
		}
		album.finish(stateDeleted)
		album.Expires = now() + 3600
	}
	return nil
}
