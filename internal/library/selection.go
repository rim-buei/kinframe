package library

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
)

const exportLimit = 300 << 20

func (a *app) selection(w http.ResponseWriter, r *http.Request, ui screen, action string) error {
	ctx := r.Context()
	al := ui.Album
	items := r.PostForm["item"]
	if !al.OriginalsAvailable() || len(items) == 0 || len(items) > 48 {
		return invalid
	}
	if (!ui.Edit || al.State != stateHot) && action != "zip" && action != "share-selection" {
		return denied
	}
	al.touch()
	if action == "move" || action == "trash" {
		al.LastMediaChangeAt = now()
	}
	writes := []item{checkRevision(ui.Space), &al}
	target := r.PostFormValue("target")
	if action == "move" {
		if len(target) < 3 || target[:2] != "A-" || target == al.SK {
			return invalid
		}
		dest, err := get[album](ctx, a, al.Space, target)
		if err != nil {
			return err
		}
		if dest.State != stateHot {
			return denied
		}
		dest.touch()
		dest.LastMediaChangeAt = now()
		writes = append(writes, dest)
	}
	seen := map[string]bool{}
	var size int64
	for _, sk := range items {
		if seen[sk] || len(sk) < 3 || sk[:2] != "M-" {
			return invalid
		}
		seen[sk] = true
		m, err := get[mediaItem](ctx, a, al.SK, sk)
		if err != nil {
			return err
		}
		if m.State != stateReady {
			return denied
		}
		switch action {
		case "share-selection":
			continue
		case "zip":
			size += m.Size
			continue
		case "move":
			moved := m
			moved.PK = target
			moved.Album = target
			moved.Rev = 0
			m.remove = true
			writes = append(writes, moved)
		case "trash":
			m.State = stateTrash
			m.schedule(30 * 86400)
		default:
			return invalid
		}
		if al.Cover == sk {
			al.Cover = ""
			al.CoverToken = id()
		}
		writes = append(writes, m)
	}
	path := ui.Path
	if action == "share-selection" {
		token := id()
		link := sharedSelection{metadata: metadata{PK: al.SK, SK: "L-" + token, Expires: now() + selectionLifetime}, Items: items}
		if err := a.save(ctx, checkRevision(ui.Space), checkRevision(al), link); err != nil {
			return err
		}
		return a.redirect(w, r, path+"&set="+token+"#share")
	}
	if action == "zip" {
		if size > exportLimit {
			return invalid
		}
		job := exportJob{task: task{metadata: metadata{PK: al.SK, SK: "Z-" + id(), Expires: now() + 3600}, Space: al.Space, State: stateExport}, User: ui.User.User, Items: items}
		job.schedule(0)
		if err := a.save(ctx, checkRevision(ui.Space), checkRevision(al), job); err != nil {
			return err
		}
		a.notify(ctx, job)
		path += "&export=" + job.SK
	} else if err := a.save(ctx, writes...); err != nil {
		return err
	}
	http.Redirect(w, r, a.prefix+path, 303)
	return nil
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
	var rows []mediaItem
	var size int64
	for _, sk := range job.Items {
		m, err := get[mediaItem](ctx, a, al.SK, sk)
		if err != nil {
			return nil, err
		}
		size += m.Size
		if m.State != stateReady || size > exportLimit {
			return nil, denied
		}
		rows = append(rows, m)
	}
	return rows, nil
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
	for i, m := range rows {
		name := media.MediaItem{ID: m.SK, ContentType: m.MIME, OriginalFilename: m.Name}
		dst, err := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%03d-%s", i+1, name.DownloadName()), Method: zip.Store})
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
