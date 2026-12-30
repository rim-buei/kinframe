package library

import (
	"net/http"
	"time"
)

const selectionLifetime = 14 * 86400

func (s sharingLink) Expiry() time.Time {
	return time.Unix(s.Expires, 0).UTC()
}

func (a *app) sharingLinks(w http.ResponseWriter, r *http.Request, ui screen) error {
	if !ui.Manage {
		return denied
	}
	ui.LinksView = true
	ui.Link = a.origin + a.prefix + "/s/"
	// Expired selections may still be waiting for TTL cleanup. Look ahead
	// one active link so expired rows never create an empty page.
	after, cutoff := r.URL.Query().Get("after"), now()
	for {
		rows, next, err := list[sharingLink](r.Context(), a, ui.Album.SK, "H-", after)
		if err != nil {
			return err
		}
		ui.appendLiveLinks(rows, cutoff)
		if ui.Next != "" || next == "" {
			return a.localizedPage(w, r, ui)
		}
		after = next
	}
}

func (ui *screen) appendLiveLinks(rows []sharingLink, cutoff int64) {
	for _, link := range rows {
		if !link.Full() && link.Expires <= cutoff {
			continue
		}
		if len(ui.Links) == 48 {
			ui.Next = ui.Links[len(ui.Links)-1].SK
			return
		}
		ui.Links = append(ui.Links, link)
	}
}

func (a *app) revokeLink(w http.ResponseWriter, r *http.Request, ui screen) error {
	if !ui.Manage {
		return denied
	}
	code := r.PostFormValue("code")
	if !shortCode.MatchString(code) {
		return invalid
	}
	target, err := get[shortTarget](r.Context(), a, "short", code)
	if err != nil {
		return err
	}
	if target.Album != ui.Album.SK || target.Space != ui.Space.SK {
		return missing
	}
	link, err := get[sharingLink](r.Context(), a, target.Album, target.Link)
	if err != nil {
		return err
	}
	if link.Code != code {
		return missing
	}
	writes := append([]item{checkRevision(ui.Space), checkRevision(ui.Album)}, link.deletes()...)
	if err := a.save(r.Context(), writes...); err != nil {
		return err
	}
	return a.redirect(w, r, ui.listPage("links"))
}
