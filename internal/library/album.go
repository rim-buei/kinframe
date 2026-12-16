package library

import (
	"net/http"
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
	if action != "" {
		return a.change(w, r, ui, action, name)
	}
	if ui.Album.hidden() {
		return missing
	}
	if q.Get("view") == "upload-status" {
		return a.uploadStatus(w, r, ui)
	}
	if q.Get("view") == "cover" {
		return a.cover(w, r, al)
	}
	if sk := q.Get("export"); sk != "" {
		if e := a.exportLink(ctx, &ui, sk); e != nil {
			return e
		}
	}
	if file := q.Get("file"); file != "" {
		return a.file(w, r, ui, file)
	}
	if ui.Edit && ui.Album.State == stateHot {
		choices, _, e := list[album](ctx, a, sp, "A-", "")
		if e != nil {
			return e
		}
		for _, choice := range choices {
			if choice.SK != al && choice.State == stateHot {
				ui.Targets = append(ui.Targets, choice)
			}
		}
	}
	ui.Media, ui.Next, err = list[mediaItem](ctx, a, al, "M-", q.Get("after"))
	ui.Busy = ui.Album.Work != ""
	for _, m := range ui.Media {
		if m.State == stateUploading {
			ui.Busy = true
		}
	}
	if err != nil {
		return err
	}
	return a.renderPage(w, ui)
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
	if action == "zip" || action == "move" || action == "trash" {
		return a.selection(w, r, ui, action)
	}
	if !ui.Edit {
		return denied
	}
	switch action {
	case "rename":
		if al.State != stateHot || name == "" {
			return invalid
		}
		al.Name = name
		if err := a.save(ctx, ui.Space, al); err != nil {
			return err
		}
	case "archive", "restore":
		if !ui.Manage {
			return denied
		}
		if action == "archive" && al.State == stateHot {
			al.State = stateArchiving
		} else if action == "restore" && (al.State == stateGlacier || al.State == stateFailed) {
			al.State = stateRestoring
		} else {
			return invalid
		}
		al.schedule(0)
		if err := a.save(ctx, ui.Space, al); err != nil {
			return err
		}
		a.notify(ctx, al)
	case "upload":
		return a.upload(w, r, ui, name)
	default:
		return a.changeMedia(w, r, ui, action)
	}
	return a.redirect(w, r, ui.Path)
}
