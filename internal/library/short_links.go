package library

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
)

var shortCode = regexp.MustCompile("^[A-Za-z0-9_-]{16}$")

func newCode() string {
	var buf [12]byte
	rand.Read(buf[:])
	return base64.RawURLEncoding.EncodeToString(buf[:])
}

// Only the immutable lookup lives outside the album partition. Always check
// the authoritative album link before revealing a cover or following it.
type shortTarget struct {
	metadata
	Space, Album, Link string
}

func (s sharingLink) Full() bool { return strings.HasPrefix(s.SK, "H-album.") }

func (s sharingLink) deletes() []item {
	s.remove = true
	rows := []item{s}
	// Expired lookup rows are independently collected by DynamoDB TTL.
	if s.Full() || s.Expires > now() {
		rows = append(rows, metadata{PK: "short", SK: s.Code, Rev: 1, remove: true})
	}
	return rows
}

func (s sharingLink) target(space string) shortTarget {
	return shortTarget{metadata: metadata{PK: "short", SK: s.Code, Expires: s.Expires}, Space: space, Album: s.PK, Link: s.SK}
}

func (a *app) saveLink(r *http.Request, ui screen, link sharingLink) error {
	link.CreatedAt = now()
	if !link.Full() {
		link.CreatedAt = link.Expires - selectionLifetime
	}
	return a.save(r.Context(), checkRevision(ui.Space), checkRevision(ui.Album), link, link.target(ui.Space.SK))
}

// Reuse a full album link only for the exact cover shown in the panel.
func (a *app) prepareLink(w http.ResponseWriter, r *http.Request, ui screen) error {
	ctx, al := r.Context(), ui.Album
	if r.URL.Query().Has("set") {
		return invalid
	}
	payload, err := a.seal.Open(r.PostFormValue("proof"))
	cover, ok := strings.CutPrefix(string(payload), previewScope(al))
	if err != nil || !ok {
		return staleSelection
	}
	if cover != "" {
		m, err := get[mediaItem](ctx, a, al.SK, cover)
		if err != nil {
			return err
		}
		if m.State != stateReady {
			return staleSelection
		}
	}
	key := "H-album." + digest(string(payload))
	for range 3 {
		link, err := get[sharingLink](ctx, a, al.SK, key)
		if errors.Is(err, missing) {
			link = sharingLink{metadata: metadata{PK: al.SK, SK: key}, Code: newCode(), Cover: cover, CoverToken: al.CoverToken}
			err = a.saveLink(r, ui, link)
			if writeConflict(err) {
				continue
			}
		}
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, err = io.WriteString(w, a.origin+a.prefix+"/s/"+link.Code)
		return err
	}
	return staleSelection
}

func (s sharingLink) preview(al album) string {
	if s.CoverToken != al.CoverToken {
		return ""
	}
	return s.Cover
}

func (a *app) openShortLink(w http.ResponseWriter, r *http.Request, ui *screen) error {
	code := strings.TrimPrefix(r.URL.Path, "/s/")
	if !shortCode.MatchString(code) {
		return missing
	}
	ctx := r.Context()
	target, err := get[shortTarget](ctx, a, "short", code)
	if err != nil {
		return err
	}
	link, err := get[sharingLink](ctx, a, target.Album, target.Link)
	if err != nil {
		return err
	}
	if link.Code != code {
		return missing
	}
	al, err := get[album](ctx, a, target.Space, target.Album)
	if err != nil {
		return err
	}
	if al.hidden() {
		return missing
	}
	image := r.URL.Query().Get("view") == "shared-cover"
	if !link.Full() {
		ui.Selection = code
	}
	if !image && ui.User.User != "" {
		if _, err = get[membership](ctx, a, ui.User.User, target.Space); err != nil {
			return err
		}
		path := "/?space=" + target.Space + "&album=" + target.Album
		if ui.Selection != "" {
			path += "&set=" + ui.Selection
		}
		return a.redirect(w, r, path)
	}
	if cover := link.preview(al); cover != "" {
		m, err := get[mediaItem](ctx, a, al.SK, cover)
		if err != nil && !errors.Is(err, missing) {
			return err
		}
		if err == nil && m.State == stateReady {
			if image {
				return a.serveThumb(w, r, al.Space, cover)
			}
			ui.PreviewURL = a.origin + a.prefix + "/s/" + code
		}
	}
	if image {
		return missing
	}
	ui.SharedAlbum = true
	ui.Path = "/login?short=" + code
	return a.localizedPage(w, r, *ui)
}
