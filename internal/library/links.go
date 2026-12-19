package library

import (
	"net/http"
	"strings"
	"time"
)

const selectionLifetime = 14 * 86400

// Apply the legacy cutoff to reads even while the physical sweep is pending.
func (s sharedSelection) meta() metadata {
	m := s.metadata
	if m.Expires == 0 {
		m.Expires = legacySelectionDeadline
	}
	return m
}

func (s sharedSelection) Token() string { return strings.TrimPrefix(s.SK, "L-") }
func (s sharedSelection) Expiry() string {
	return "Expires " + time.Unix(s.meta().Expires, 0).UTC().Format("2006-01-02 15:04 UTC")
}

func (a *app) selectionLinks(w http.ResponseWriter, r *http.Request, ui screen) error {
	if !ui.Manage {
		return denied
	}
	ui.LinksView = true
	ui.Path += "&view=links"
	rows, next, err := list[sharedSelection](r.Context(), a, ui.Album.SK, "L-", r.URL.Query().Get("after"))
	if err != nil {
		return err
	}
	ui.Next = next
	for _, link := range rows {
		if link.meta().Expires > now() {
			ui.Links = append(ui.Links, link)
		}
	}
	return a.renderPage(w, ui)
}

func (a *app) revokeSelection(w http.ResponseWriter, r *http.Request, ui screen) error {
	if !ui.Manage {
		return denied
	}
	token := r.PostFormValue("token")
	if !previewToken.MatchString(token) {
		return invalid
	}
	link, err := get[sharedSelection](r.Context(), a, ui.Album.SK, "L-"+token)
	if err != nil {
		return err
	}
	link.remove = true
	if err := a.save(r.Context(), checkRevision(ui.Space), checkRevision(ui.Album), link); err != nil {
		return err
	}
	return a.redirect(w, r, ui.Path+"&view=links")
}
