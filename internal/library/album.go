package library

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
)

func (a *app) albumPage(w http.ResponseWriter, r *http.Request, ui screen, al, action, name string) error {
	ctx := r.Context()
	q := r.URL.Query()
	sp := ui.Space.SK
	var err error
	if !strings.HasPrefix(al, "A-") {
		return invalid
	}
	ui.Album, err = get[album](ctx, a, sp, al)
	if err != nil {
		return err
	}
	ui.Path += "&album=" + al
	view := q.Get("view")
	if !q.Has("set") && (view == "" || view == "timeline" || view == "trash" || view == "links") {
		ui.FromLinks = ui.Manage && q.Get("from") == "links" && view != "links"
		ui.GalleryAfter = ui.After
		if view == "trash" || view == "links" {
			ui.GalleryAfter = q.Get("galleryAfter")
		}
		ui.Filter, err = parseMediaFilter(q)
		if err != nil {
			return err
		}
	}
	if action != "" {
		return a.change(w, r, ui, action, name)
	}
	if q.Get("view") == "trash-cover" {
		if !ui.Edit || ui.Album.State != stateAlbumTrash || ui.Album.Due <= now() {
			return missing
		}
		return a.cover(w, r, ui.Album)
	}
	if ui.Album.hidden() {
		return missing
	}
	if q.Get("view") == "links" {
		return a.sharingLinks(w, r, ui)
	}
	ui.Trash = q.Get("view") == "trash"
	if ui.Trash && !ui.Edit {
		return denied
	}
	if q.Get("view") == "upload-status" {
		return a.uploadStatus(w, r, ui)
	}
	if q.Get("view") == "cover" {
		return a.cover(w, r, ui.Album)
	}
	if sk := q.Get("export"); sk != "" {
		if e := a.exportLink(ctx, &ui, sk); e != nil {
			return e
		}
	}
	if q.Get("part") == "status" && !ui.Trash {
		if q.Has("watch") {
			return a.uploadStatus(w, r, ui)
		}
		state := ui.Album.State
		if ui.ExportState != "" {
			state = ui.ExportState
		}
		w.Header().Set("Content-Type", "application/json")
		return json.NewEncoder(w).Encode(state)
	}
	if file := q.Get("file"); file != "" {
		return a.file(w, r, ui, file)
	}
	// Additional batches only need the grid and upload status, not the
	// album picker, sharing preview, archive settings or space profile.
	if q.Get("view") == "timeline" {
		if q.Has("set") || q.Get("after") == "" {
			return invalid
		}
		ui.TimelineOnly = true
		if err := a.timelinePage(ctx, &ui, q.Get("after")); err != nil {
			return err
		}
		return a.localizedPage(w, r, ui)
	}

	if q.Has("set") {
		ui.FromLinks = ui.Manage && q.Get("from") == "links"
		ui.Selection = q.Get("set")
		if ui.Trash {
			return missing
		}
		link, e := get[sharingLink](ctx, a, al, "H-"+ui.Selection)
		if e != nil {
			return e
		}
		ui.SelectionExpiry = link.Expiry()
		ui.Media, err = a.selectedMedia(ctx, al, link.Items, true)
		if err != nil {
			return err
		}
		ui.MediaTotal = len(ui.Media)
		ui.PreviewItem = link.preview(ui.Album)
		if ui.PreviewItem != ui.Album.Cover && !slices.ContainsFunc(ui.Media, func(m mediaItem) bool { return m.SK == ui.PreviewItem }) {
			ui.PreviewItem = ""
		}
		ui.CoverOutsideSelection = ui.PreviewItem != "" && !slices.Contains(link.Items, ui.PreviewItem)
		ui.Edit, ui.Manage = false, false
	} else if !ui.Trash && ui.Edit && ui.Album.State == stateHot {
		for cursor := ""; ; {
			choices, next, e := list[album](ctx, a, sp, "A-", cursor)
			if e != nil {
				return e
			}
			for _, choice := range choices {
				if choice.SK != al && choice.State == stateHot {
					ui.Targets = append(ui.Targets, choice)
				}
			}
			if next == "" {
				break
			}
			cursor = next
		}
		slices.SortFunc(ui.Targets, func(a, b album) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	}
	if ui.Trash {
		job, e := get[trashJob](ctx, a, al, emptyTrashKey)
		if e != nil && !errors.Is(e, missing) {
			return e
		}
		ui.TrashJob = job
		if q.Get("part") == "status" {
			if job.State != "" {
				w.Header().Set("X-Job-State", job.Status())
			}
			if job.Work != "" {
				w.WriteHeader(http.StatusAccepted)
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
			return nil
		}
		if err := a.trashPage(ctx, &ui, q.Get("after")); err != nil {
			return err
		}
		if q.Get("part") == "grid" {
			ui.TrashOnly = true
			return a.localizedPage(w, r, ui)
		}
	} else if ui.Selection == "" {
		err = a.timelinePage(ctx, &ui, q.Get("after"))
	}
	ui.Busy = ui.Album.Work != "" || len(ui.PendingUploads) > 0
	if err != nil {
		return err
	}
	if len(ui.Media) > 0 && len(ui.Targets) > 0 {
		if err := a.loadAlbumDates(ctx, ui.Targets); err != nil {
			return err
		}
	}
	if !ui.Trash && ui.Selection == "" {
		if ui.Album.Cover != "" {
			ui.PreviewItem = ui.Album.Cover
		}
		ui.PreviewKey, err = a.seal.Seal([]byte(previewScope(ui.Album) + ui.PreviewItem))
		if err != nil {
			return err
		}
	}
	if ui.Manage && !ui.Trash {
		if err = a.loadArchivePolicy(r, &ui); err != nil {
			return err
		}
	}
	if ui.Space.Role != roleOwner {
		profile, e := a.spaceProfile(ctx, sp, ui.Space.Name)
		if e != nil {
			return e
		}
		ui.Space.Name = profile.Name
	}
	return a.localizedPage(w, r, ui)
}

func (al *album) setCover(sk string) {
	al.Cover = sk
	// Rotate even when restoring automatic selection so old previews stay invalid.
	al.CoverToken = id()
}

func (a *app) change(w http.ResponseWriter, r *http.Request, ui screen, action, name string) error {
	ctx := r.Context()
	al := ui.Album
	if strings.HasPrefix(action, "album-") {
		return a.albumTrash(w, r, ui, action)
	}
	if al.hidden() {
		return missing
	}
	if action == "pin" || action == "unpin" {
		// The worker commits storage transitions on this same album revision.
		if !ui.Manage || al.Work != "" || r.URL.Query().Has("set") {
			return denied
		}
		// Pinning changes placement independently of the last edit time.
		if pin := action == "pin"; al.Pinned != pin {
			al.Pinned = pin
			if err := a.save(ctx, checkRevision(ui.Space), al); err != nil {
				return err
			}
		}
		return a.settingSaved(w, r, ui.GalleryReturn())
	}
	if action == "copy-choices" || action == "copy-preview" || action == "copy-items" {
		return a.copyAction(w, r, ui, action, name)
	}
	al.touch()
	if action == "edit-date" {
		return a.editDate(w, r, ui)
	}
	if action == "auto-archive" {
		return a.saveArchivePolicy(w, r, ui)
	}
	if action == "prepare-link" {
		return a.prepareLink(w, r, ui)
	}
	if action == "revoke-link" {
		return a.revokeLink(w, r, ui)
	}
	if action == "share-selection" || action == "zip" || action == "move" || action == "trash" {
		return a.selection(w, r, ui, action)
	}
	if !ui.Edit {
		return denied
	}
	switch action {
	case "empty-trash":
		return a.emptyTrash(w, r, ui)
	case "set-cover", "unset-cover":
		if !ui.CanEditMetadata() || r.URL.Query().Has("set") {
			return denied
		}
		sk := r.PostFormValue("item")
		if !strings.HasPrefix(sk, "M-") {
			return invalid
		}
		if action == "unset-cover" {
			if al.Cover != sk {
				return staleSelection
			}
			al.setCover("")
			if err := a.save(ctx, checkRevision(ui.Space), al); err != nil {
				return err
			}
			return a.settingSaved(w, r, ui.GalleryReturn())
		}
		m, err := get[mediaItem](ctx, a, al.SK, sk)
		if err != nil {
			return err
		}
		if m.State != stateReady {
			return denied
		}
		al.setCover(sk)
		if err := a.save(ctx, checkRevision(ui.Space), al, checkRevision(m)); err != nil {
			return err
		}
	case "rename":
		if !ui.CanEditMetadata() || r.URL.Query().Has("set") || name == "" {
			return invalid
		}
		al.Name = name
		if err := a.save(ctx, checkRevision(ui.Space), al); err != nil {
			return err
		}
		return a.settingSaved(w, r, ui.GalleryReturn())
	case "archive", "restore":
		if !ui.Manage {
			return denied
		}
		if action == "archive" && al.State == stateHot {
			al.ArchiveClass = archiveOptionFor(r.PostFormValue("archive-class")).Class
			if al.ArchiveClass == "" {
				return invalid
			}
			al.State = stateArchiving
		} else if action == "restore" && (al.State == stateGlacier || al.State == stateFailed) {
			al.State = stateRestoring
		} else {
			return invalid
		}
		al.schedule(0)
		if err := a.save(ctx, checkRevision(ui.Space), al); err != nil {
			return err
		}
		a.notify(ctx, al)
	case "upload":
		return a.upload(w, r, ui, name)
	default:
		return a.changeMedia(w, r, ui, action)
	}
	return a.redirect(w, r, ui.GalleryReturn())
}

// Filter before paginating so deleted rows do not take up gallery slots.
// Bound reads for large albums with sparse trash or many tombstones.
func (a *app) mediaPage(ctx context.Context, al, after string, limit int, include func(mediaItem) bool) ([]mediaItem, string, error) {
	var items []mediaItem
	for range 8 {
		rows, next, err := list[mediaItem](ctx, a, al, "M-", after)
		if err != nil {
			return nil, "", err
		}
		for _, m := range rows {
			if !include(m) {
				continue
			}
			if len(items) == limit {
				return items, items[len(items)-1].SK, nil
			}
			items = append(items, m)
		}
		if next == "" || len(items) == limit {
			return items, next, nil
		}
		after = next
	}
	return items, after, nil
}

func (ui screen) visibleMedia(m mediaItem) bool {
	return m.State == stateReady || (ui.Edit && (m.State == stateUploading || m.State == stateFailed))
}
