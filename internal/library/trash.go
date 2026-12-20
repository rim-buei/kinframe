package library

import (
	"context"
	"net/http"
)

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
	http.Redirect(w, r, a.prefix+"/?space="+al.Space, 303)
	return nil
}

// Keep the album locked until all child records have confirmed object removal.
// A worker restart may replay any page without resetting a running lease.
func (a *app) deleteAlbumPage(ctx context.Context, album *album) error {
	rows, next, err := list[mediaItem](ctx, a, album.SK, "M-", album.Cursor)
	if err != nil {
		return err
	}
	for _, m := range rows {
		switch m.State {
		case stateDeleted:
			continue
		case stateUploading, statePurging:
			album.Waiting = true
		case statePurgeFailed:
			if album.Previous != stateDeleteFailed {
				return invalid
			}
			fallthrough
		default:
			m.State = statePurging
			m.schedule(0)
			if err := a.save(ctx, m); err != nil {
				return err
			}
			a.notify(ctx, m)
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
		// one batch per invocation, including legacy links without a TTL.
		links, more, err := list[sharedSelection](ctx, a, album.SK, "L-", "")
		if err != nil {
			return err
		}
		if len(links) > 0 {
			deletes := make([]item, 0, len(links))
			for _, link := range links {
				link.remove = true
				deletes = append(deletes, link)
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
