package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// CopyFrom exists only while the independent destination objects are being built.
type copySource struct {
	Space, Album, Media string
	Rev                 int64
}

func (ui screen) CanCopy() bool {
	return ui.Space.canEdit() && ui.Album.OriginalsAvailable() && !ui.Trash && ui.Selection == ""
}

type copyChoice struct{ ID, Name, Dates string }

func (a *app) copyChoices(ctx context.Context, ui screen, dest string) ([]copyChoice, error) {
	choices := []copyChoice{}
	for cursor := ""; ; {
		var next string
		if dest == "" {
			rows, n, err := list[membership](ctx, a, ui.User.User, "S-", cursor)
			if err != nil {
				return nil, err
			}
			next = n
			for _, m := range rows {
				if m.SK == ui.Space.SK || !m.canEdit() {
					continue
				}
				p, err := a.spaceProfile(ctx, m.SK, m.Name)
				if err != nil {
					return nil, err
				}
				choices = append(choices, copyChoice{ID: m.SK, Name: p.Name})
			}
		} else {
			rows, n, err := list[album](ctx, a, dest, "A-", cursor)
			if err != nil {
				return nil, err
			}
			next = n
			rows = slices.DeleteFunc(rows, func(al album) bool { return al.State != stateHot })
			if err := a.loadAlbumDates(ctx, rows); err != nil {
				return nil, err
			}
			for _, al := range rows {
				choices = append(choices, copyChoice{al.SK, al.Name, al.CaptureDates.Label(ui.Language)})
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	slices.SortFunc(choices, func(x, y copyChoice) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return choices, nil
}

const copyBatch = (100 - 4) / 2 // two writes per item plus two memberships and two albums

func (a *app) copyAction(w http.ResponseWriter, r *http.Request, ui screen, action, name string) error {
	if !ui.CanCopy() || r.URL.Query().Has("set") || r.URL.Query().Get("view") == "trash" {
		return denied
	}
	ctx := r.Context()
	dest := r.PostFormValue("destination")
	var member membership
	var err error
	if dest != "" {
		if !spaceID.MatchString(dest) || dest == ui.Space.SK {
			return invalid
		}
		member, err = get[membership](ctx, a, ui.User.User, dest)
		if err != nil {
			return err
		}
		if !member.canEdit() {
			return denied
		}
	}
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	if action == "copy-choices" {
		if err := a.resolveLanguage(r, &ui); err != nil {
			return err
		}
		choices, err := a.copyChoices(ctx, ui, dest)
		if err != nil {
			return err
		}
		return enc.Encode(choices)
	}
	if dest == "" {
		return invalid
	}
	ids := r.PostForm["item"]
	if len(ids) > copyBatch {
		return invalid
	}
	var rows []mediaItem
	var next string
	if action == "copy-preview" && r.PostFormValue("whole") == "1" {
		cursor := r.PostFormValue("cursor")
		if len(ids) > 0 || (cursor != "" && !strings.HasPrefix(cursor, "M-")) {
			return invalid
		}
		rows, next, err = a.mediaPage(ctx, ui.Album.SK, cursor, copyBatch, func(m mediaItem) bool { return m.State == stateReady })
	} else {
		rows, err = a.selectedMedia(ctx, ui.Album.SK, ids, false)
	}
	if err != nil {
		return err
	}
	for _, m := range rows {
		if m.Space != ui.Space.SK || len(m.SHA256) != 64 {
			return invalid
		}
	}
	if action == "copy-preview" {
		candidates, err := a.copyPreview(ctx, dest, rows)
		if err != nil {
			return err
		}
		return enc.Encode(map[string]any{"items": candidates, "next": next})
	}
	target := r.PostFormValue("target")
	if target == "" {
		if name == "" {
			return invalid
		}
		target = "A-" + id()
	} else if !albumID.MatchString(target) || name != "" {
		return invalid
	}
	copies, err := a.queueCopies(ctx, ui, member, target, name, rows)
	if err != nil {
		return err
	}
	a.notifyCopies(ctx, copies)
	return enc.Encode(map[string]string{"target": target, "url": a.prefix + "/?space=" + dest + "&album=" + target})
}

type copyCandidate struct {
	ID, Hash  string
	Bytes     int64
	Duplicate bool
}

// Never expose the destination's matching item IDs. The worker repeats this
// advisory check and publishes using the same hash claim as normal uploads.
func (a *app) copyPreview(ctx context.Context, dest string, rows []mediaItem) ([]copyCandidate, error) {
	out := make([]copyCandidate, len(rows))
	errs := make([]error, len(rows))
	var wg sync.WaitGroup
	for i := range min(8, len(rows)) {
		wg.Go(func() {
			for j := i; j < len(rows); j += 8 {
				m := rows[j]
				m.Space = dest
				dup, err := a.duplicate(ctx, &m)
				errs[j] = err
				out[j] = copyCandidate{m.SK, m.SHA256, m.Size + m.PreviewBytes, dup}
			}
		})
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

func (a *app) queueCopies(ctx context.Context, ui screen, member membership, target, name string, rows []mediaItem) ([]mediaItem, error) {
	copies := make([]mediaItem, len(rows))
	for i, m := range rows {
		key := fmt.Sprintf("M-%013d-%s", time.Now().UnixMilli(), id())
		c := mediaItem{
			task:  task{metadata: metadata{PK: target, SK: key}, Space: member.SK, State: stateUploading},
			Album: target, User: ui.User.User, Name: m.Name, Kind: m.Kind, MIME: m.MIME, Size: m.Size,
			CopyFrom: &copySource{m.Space, m.PK, m.SK, m.Rev}}
		c.schedule(0)
		copies[i] = c
	}
	for attempt := 0; ; attempt++ {
		al := album{task: task{metadata: metadata{PK: member.SK, SK: target}, Space: member.SK, State: stateHot}, Album: target, Name: name}
		if name == "" {
			var err error
			al, err = get[album](ctx, a, member.SK, target)
			if err != nil {
				return nil, err
			}
			if al.State != stateHot {
				return nil, denied
			}
		}
		al.touch()
		writes := []item{checkRevision(ui.Space), checkRevision(member), checkRevision(ui.Album), al}
		for i, m := range rows {
			writes = append(writes, checkRevision(m), copies[i])
		}
		err := a.save(ctx, writes...)
		if err == nil || !writeConflict(err) || attempt >= 4 {
			return copies, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After((20 * time.Millisecond) << attempt):
		}
	}
}

// The due-work sweep recovers individual failures and interrupted submissions.
func (a *app) notifyCopies(ctx context.Context, copies []mediaItem) {
	for batch := range slices.Chunk(copies, 10) {
		var entries []types.SendMessageBatchRequestEntry
		for _, m := range batch {
			entries = append(entries, types.SendMessageBatchRequestEntry{Id: aws.String(m.SK), MessageBody: aws.String(m.PK + "/" + m.SK)})
		}
		if _, err := a.queue.SendMessageBatch(ctx, &sqs.SendMessageBatchInput{QueueUrl: &a.queueURL, Entries: entries}); err != nil {
			return
		}
	}
}

func (a *app) copyMedia(ctx context.Context, m *mediaItem) error {
	ref := m.CopyFrom
	if ref.Space == m.Space {
		return invalid
	}
	for _, sp := range []string{ref.Space, m.Space} {
		member, err := get[membership](ctx, a, m.User, sp)
		if err != nil {
			return copyError(err)
		}
		if !member.canEdit() {
			return invalid
		}
		m.copyChecks = append(m.copyChecks, checkRevision(member))
	}
	dest, err := get[album](ctx, a, m.Space, m.PK)
	if err != nil {
		return copyError(err)
	}
	if dest.State != stateHot {
		return invalid
	}
	al, err := get[album](ctx, a, ref.Space, ref.Album)
	if err != nil {
		return copyError(err)
	}
	if !al.OriginalsAvailable() {
		return invalid
	}
	src, err := get[mediaItem](ctx, a, ref.Album, ref.Media)
	if err != nil {
		return copyError(err)
	}
	if src.Space != ref.Space || src.Rev != ref.Rev || src.State != stateReady || len(src.SHA256) != 64 {
		return invalid
	}
	m.copyChecks = append(m.copyChecks, checkRevision(al), checkRevision(src))
	m.SHA256 = src.SHA256
	dup, err := a.duplicate(ctx, m)
	if err != nil {
		return err
	}
	m.CopyFrom = nil
	if dup {
		m.skipDuplicate()
		return nil
	}
	keys := m.objectKeys()
	for i, key := range src.objectKeys() {
		if err := a.objects.Copy(ctx, key, keys[i]); err != nil {
			return err
		}
	}
	m.Captured, m.CapturedOverride, m.Details = src.Captured, src.CapturedOverride, src.Details
	m.PreviewBytes = src.PreviewBytes
	m.Accounted = true
	m.finish(stateReady)
	return nil
}

func copyError(err error) error {
	if errors.Is(err, missing) {
		return invalid
	}
	return err
}
