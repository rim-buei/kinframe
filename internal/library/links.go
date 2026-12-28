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
	ui.Path += "&view=links"
	rows, next, err := list[sharingLink](r.Context(), a, ui.Album.SK, "H-", r.URL.Query().Get("after"))
	if err != nil {
		return err
	}
	ui.Next = next
	for _, link := range rows {
		if link.Full() || link.Expires > now() {
			ui.Links = append(ui.Links, link)
		}
	}
	return a.localizedPage(w, r, ui)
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
