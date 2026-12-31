package library

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
)

const selectionLimit = 200
const exportLimit = 300 << 20

// A move needs two writes per item plus the membership, both albums and
// space usage. Trash and date edits need one per item plus two fixed writes.
const moveBatch = (100 - 4) / 2
const editBatch = 100 - 2

// Preserve selection order and bound concurrent reads on the web request.
func (a *app) selectedMedia(ctx context.Context, album string, ids []string, skipMissing bool) ([]mediaItem, error) {
	if len(ids) == 0 || len(ids) > selectionLimit {
		return nil, invalid
	}
	seen := map[string]bool{}
	for _, sk := range ids {
		if seen[sk] || !strings.HasPrefix(sk, "M-") || len(sk) < 3 {
			return nil, invalid
		}
		seen[sk] = true
	}
	rows := make([]mediaItem, len(ids))
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	const parallel = 8
	for i := range min(parallel, len(ids)) {
		wg.Go(func() {
			for j := i; j < len(ids); j += parallel {
				rows[j], errs[j] = get[mediaItem](ctx, a, album, ids[j])
			}
		})
	}
	wg.Wait()
	ready := rows[:0]
	for i, m := range rows {
		if skipMissing && errors.Is(errs[i], missing) {
			continue
		}
		if errs[i] != nil {
			return nil, errs[i]
		}
		if m.State != stateReady {
			if skipMissing {
				continue
			}
			return nil, denied
		}
		ready = append(ready, m)
	}
	return ready, nil
}

func (a *app) selection(w http.ResponseWriter, r *http.Request, ui screen, action string) error {
	ctx := r.Context()
	al := ui.Album
	items := r.PostForm["item"]
	if action == "share-selection" {
		if !ui.CanShareSelection() || r.URL.Query().Has("set") {
			return denied
		}
	} else if !al.OriginalsAvailable() {
		return invalid
	}
	if (!ui.Edit || al.State != stateHot) && action != "zip" && action != "share-selection" {
		return denied
	}
	rows, err := a.selectedMedia(ctx, al.SK, items, false)
	if err != nil {
		return err
	}
	path := ui.Path
	if action == "share-selection" {
		token := newCode()
		cover := al.Cover
		if cover == "" {
			cover = rows[0].SK
		}
		link := sharingLink{metadata: metadata{PK: al.SK, SK: "H-" + token, Expires: now() + selectionLifetime}, Code: token, Items: items, Cover: cover, CoverToken: al.CoverToken}
		if err := a.saveLink(r, ui, link); err != nil {
			return err
		}
		return a.redirect(w, r, path+"&set="+token+"#share")
	}
	if action == "zip" {
		q := r.URL.Query()
		if q.Has("set") && !shortCode.MatchString(q.Get("set")) {
			return invalid
		}
		if !fitsExport(rows) {
			return invalid
		}
		job := exportJob{task: task{metadata: metadata{PK: al.SK, SK: "Z-" + id(), Expires: now() + 3600}, Space: al.Space, State: stateExport}, User: ui.User.User, Items: items}
		job.schedule(0)
		if err := a.save(ctx, checkRevision(ui.Space), checkRevision(al), job); err != nil {
			return err
		}
		a.notify(ctx, job)
		path = ui.GalleryReturn()
		if q.Has("set") {
			path += "&set=" + q.Get("set")
			if ui.Manage && q.Get("from") == "links" {
				path += "&from=links"
			}
		}
		path += "&export=" + job.SK
	} else {
		return a.writeSelection(w, r, ui, action, rows)
	}
	return a.redirect(w, r, path)
}

// Validate the complete selection first. Each committed prefix is independent,
// and later batches must still match both album and membership revisions.
func (a *app) writeSelection(w http.ResponseWriter, r *http.Request, ui screen, action string, rows []mediaItem) error {
	ctx := r.Context()
	al := ui.Album
	var dest album
	batch := editBatch
	space := ""
	switch action {
	case "move":
		target := r.PostFormValue("target")
		if len(target) < 3 || !strings.HasPrefix(target, "A-") || target == al.SK {
			return invalid
		}
		var err error
		dest, err = get[album](ctx, a, al.Space, target)
		if err != nil {
			return err
		}
		if dest.State != stateHot {
			return denied
		}
		batch = moveBatch
		space = al.Space
	case "trash", "edit-date":
	default:
		return invalid
	}
	for start := 0; start < len(rows); start += batch {
		end := min(start+batch, len(rows))
		al.CaptureDates = nil
		if action != "edit-date" {
			al.touch()
			al.LastMediaChangeAt = now()
		}
		writes := []item{checkRevision(ui.Space), &al}
		if action == "move" {
			dest.touch()
			dest.CaptureDates = nil
			dest.LastMediaChangeAt = now()
			writes = append(writes, dest)
		}
		for _, m := range rows[start:end] {
			switch action {
			case "move":
				moved := m
				moved.PK, moved.Album, moved.Rev = dest.SK, dest.SK, 0
				writes = append(writes, moved)
				m.remove = true
			case "trash":
				m.State = stateTrash
				m.TrashRev = al.Rev + 1
				m.schedule(30 * 86400)
			}
			if action != "edit-date" && al.Cover == m.SK {
				al.setCover("")
			}
			writes = append(writes, m)
		}
		if err := a.commit(ctx, space, spaceUsage{}, writes...); err != nil {
			return err
		}
		al.Rev++
		if action == "move" {
			dest.Rev++
		}
		w.Header().Set("X-Selection-Completed", strconv.Itoa(end))
	}
	if r.PostFormValue("batch") == "1" {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	return a.redirect(w, r, ui.GalleryReturn())
}

// Keep large responses out of API Gateway. Check current membership and media
// state at both creation and download, even while the temporary ZIP exists.
func (a *app) checkExport(ctx context.Context, job exportJob) ([]mediaItem, error) {
	if _, err := get[membership](ctx, a, job.User, job.Space); err != nil {
		return nil, err
	}
	al, err := get[album](ctx, a, job.Space, job.PK)
	if err != nil {
		return nil, err
	}
	if !al.OriginalsAvailable() {
		return nil, denied
	}
	rows, err := a.selectedMedia(ctx, al.SK, job.Items, false)
	if err != nil {
		return nil, err
	}
	if !fitsExport(rows) {
		return nil, denied
	}
	return rows, nil
}

func fitsExport(rows []mediaItem) bool {
	var size int64
	for _, m := range rows {
		size += m.Size
	}
	return size <= exportLimit
}

// Reserve original download names before assigning suffixes, including
// names later in the ZIP. Avoid collisions on case-insensitive filesystems.
func zipNames(rows []mediaItem) []string {
	names := make([]string, len(rows))
	reserved := make(map[string]bool, len(rows))
	for i, m := range rows {
		name := media.MediaItem{ID: m.SK, ContentType: m.MIME, OriginalFilename: m.Name}
		names[i] = name.DownloadName()
		reserved[strings.ToLower(names[i])] = true
	}
	seen := make(map[string]bool, len(rows))
	for i, name := range names {
		key := strings.ToLower(name)
		if !seen[key] {
			seen[key] = true
			continue
		}
		ext := path.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		for n := 1; ; n++ {
			candidate := fmt.Sprintf("%s (%d)%s", stem, n, ext)
			k := strings.ToLower(candidate)
			if !reserved[k] {
				names[i] = candidate
				reserved[k] = true
				break
			}
		}
	}
	return names
}

func (a *app) export(ctx context.Context, job *exportJob) error {
	rows, err := a.checkExport(ctx, *job)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp("", "export-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	z := zip.NewWriter(file)
	names := zipNames(rows)
	for i, m := range rows {
		dst, err := z.CreateHeader(&zip.FileHeader{Name: names[i], Method: zip.Store})
		if err != nil {
			return err
		}
		src, err := a.objects.Get(ctx, storage.OriginalKey(m.Space, m.SK))
		if err != nil {
			return err
		}
		n, err := io.Copy(dst, io.LimitReader(src, m.Size+1))
		src.Close()
		if err != nil {
			return err
		}
		if n != m.Size {
			return io.ErrUnexpectedEOF
		}
	}
	if err = z.Close(); err != nil {
		return err
	}
	if _, err = file.Seek(0, 0); err != nil {
		return err
	}
	if err = a.objects.Put(ctx, "exports/"+job.SK+".zip", file, "application/zip"); err != nil {
		return err
	}
	job.finish(stateAvailable)
	return nil
}

func (a *app) exportLink(ctx context.Context, ui *screen, sk string) error {
	if len(sk) < 3 || sk[:2] != "Z-" {
		return invalid
	}
	job, err := get[exportJob](ctx, a, ui.Album.SK, sk)
	if err != nil {
		return err
	}
	if job.User != ui.User.User {
		return denied
	}
	ui.ExportState = job.State
	if job.State == stateAvailable {
		if _, err = a.checkExport(ctx, job); err != nil {
			return err
		}
		ui.ExportURL, err = a.objects.PresignGet(ctx, "exports/"+sk+".zip", 5*time.Minute)
	}
	return err
}
