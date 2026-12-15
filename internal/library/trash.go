package library

import (
	"context"
	"net/http"
)

func (r album) hidden() bool {
	switch r.State {
	case "album-trash", "deleting", "delete-failed", "deleted":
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
		if al.State != "hot" && al.State != "glacier" {
			return invalid
		}
		if al.State == "glacier" && !ui.Manage {
			return denied
		}
		al.Previous = al.State
		al.State = "album-trash"
		al.schedule(30 * 86400)
	case "album-undo":
		if al.State != "album-trash" || al.Due <= now() {
			return invalid
		}
		al.finish(al.Previous)
	case "album-purge":
		if !ui.Manage || r.PostFormValue("confirm") != al.Name {
			return denied
		}
		if al.State != "album-trash" && al.State != "delete-failed" {
			return invalid
		}
		al.Previous = al.State
		al.State = "deleting"
		al.schedule(0)
	default:
		return invalid
	}
	if err := a.save(r.Context(), ui.Space, al); err != nil {
		return err
	}
	if al.State == "deleting" {
		a.notify(r.Context(), al)
	}
	http.Redirect(w, r, "/?space="+al.Space, 303)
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
		case "deleted":
			continue
		case "uploading", "purging":
			album.Waiting = true
		case "purge-failed":
			if album.Previous != "delete-failed" {
				return invalid
			}
			fallthrough
		default:
			m.State = "purging"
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
		album.Previous = "album-trash"
		album.Waiting = false
		album.schedule(60)
	default:
		album.finish("deleted")
		album.Expires = now() + 3600
	}
	return nil
}
