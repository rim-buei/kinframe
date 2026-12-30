package library

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

func (a *app) invitePage(w http.ResponseWriter, r *http.Request, ui screen, invite, action string) error {
	ctx := r.Context()
	uid := ui.User.User
	inv, err := get[invitation](ctx, a, "invite", digest(invite))
	if err != nil {
		return err
	}
	if inv.State != stateOpen {
		return missing
	}
	profile, err := a.spaceProfile(ctx, inv.Space, inv.Name)
	if err != nil {
		return err
	}
	inv.Name = profile.Name
	ui.Invite = invite
	if action == "accept" {
		// A previously issued link cannot outlive the issuer's authority.
		if inv.Issuer == "" || inv.Issuer == uid {
			return denied
		}
		issuer, err := get[membership](ctx, a, inv.Issuer, inv.Space)
		if err != nil {
			return err
		}
		if !issuer.canInvite(inv.Role) {
			return denied
		}
		inv.State = stateUsed
		member := membership{metadata: metadata{PK: uid, SK: inv.Space}, Space: inv.Space, Name: inv.Name, Role: inv.Role, User: uid}
		mirror := membership{metadata: metadata{PK: inv.Space, SK: uid}, Name: ui.User.Name, User: uid, Role: inv.Role}
		if err = a.save(ctx, checkRevision(issuer), inv, member, mirror); err != nil {
			return err
		}
		return a.redirect(w, r, "/?space="+inv.Space)
	}
	return a.localizedPage(w, r, ui)
}

func (a *app) spacesPage(w http.ResponseWriter, r *http.Request, ui screen, action, name string) error {
	ctx := r.Context()
	uid := ui.User.User
	owner, err := get[administrator](ctx, a, "instance", "owner")
	if err != nil && !errors.Is(err, missing) {
		return err
	}
	ui.Admin = owner.User == uid
	if action == "space" && ui.Admin && name != "" {
		sp := "S-" + id()
		if err = a.save(ctx, membership{metadata: metadata{PK: uid, SK: sp}, Space: sp, Name: name, User: uid, Role: roleOwner}, spaceUsage{metadata: metadata{PK: sp, SK: "usage"}}); err != nil {
			return err
		}
		return a.redirect(w, r, "/?space="+sp)
	}
	if action != "" {
		return denied
	}
	ui.Spaces, ui.Next, err = list[membership](ctx, a, uid, "S-", r.URL.Query().Get("after"))
	ui.Path = "/?spaces=1"
	if err != nil {
		return err
	}
	for i, m := range ui.Spaces {
		if m.Role == roleOwner {
			continue
		}
		profile, e := a.spaceProfile(ctx, m.SK, m.Name)
		if e != nil {
			return e
		}
		ui.Spaces[i].Name = profile.Name
	}
	return a.localizedPage(w, r, ui)
}

func (a *app) spacePage(w http.ResponseWriter, r *http.Request, ui screen, action, name string) error {
	ctx := r.Context()
	sp := ui.Space.SK
	profile, err := a.spaceProfile(ctx, sp, ui.Space.Name)
	if err != nil {
		return err
	}
	ui.Space.Name = profile.Name
	ui.Trash = r.URL.Query().Get("view") == "trash"
	if ui.Trash && (!ui.Edit || action != "") {
		return denied
	}
	switch action {
	case "auto-archive":
		return a.saveArchivePolicy(w, r, ui)
	case "rename-space":
		if ui.Space.Role != roleOwner {
			return denied
		}
		if name == "" {
			return invalid
		}
		profile.Name = name
		ui.Space.Name = name
		if err = a.save(ctx, ui.Space, profile); err != nil {
			return err
		}
		return a.redirect(w, r, ui.Path)
	case "membership":
		return a.changeMembership(w, r, ui)
	case "pin", "unpin":
		if !ui.Manage {
			return denied
		}
		key := r.PostFormValue("item")
		if !albumID.MatchString(key) {
			return invalid
		}
		al, err := get[album](ctx, a, sp, key)
		if err != nil {
			return err
		}
		if al.hidden() {
			return missing
		}
		if pin := action == "pin"; al.Pinned != pin {
			al.Pinned = pin
			if err := a.save(ctx, checkRevision(ui.Space), al); err != nil {
				return err
			}
		}
		// The old cursor may now refer to a different page.
		if !ui.Trash {
			ui.applyAlbumSort(a, w, r)
		}
		if term := strings.TrimSpace(r.URL.Query().Get("q")); term != "" {
			ui.Path += "&q=" + url.QueryEscape(term)
		}
		return a.redirect(w, r, ui.Path)
	case "album":
		if !ui.Edit || name == "" {
			return denied
		}
		al := "A-" + id()
		created := album{task: task{metadata: metadata{PK: sp, SK: al}, Space: sp, State: stateHot}, Album: al, Name: name}
		created.touch()
		created.CaptureDates = &captureDates{CountsReady: true}
		if err = a.save(ctx, checkRevision(ui.Space), created); err != nil {
			return err
		}
		return a.redirect(w, r, ui.Path+"&album="+al)
	case "invite":
		role := r.PostFormValue("role")
		if !ui.Space.canInvite(role) {
			return denied
		}
		token := id() + id()
		if err = a.save(ctx, checkRevision(ui.Space), invitation{metadata: metadata{PK: "invite", SK: digest(token), Expires: now() + 604800}, Issuer: ui.User.User, Name: ui.Space.Name, Space: sp, Role: role, State: stateOpen}); err != nil {
			return err
		}
		ui.InviteRole = role
		ui.Link = a.origin + a.prefix + "/?invite=" + token
	case "":
	default:
		return invalid
	}
	q := r.URL.Query()
	ui.AlbumsOnly = r.Method == "GET" && q.Get("view") == "albums"
	ui.AlbumQuery = strings.TrimSpace(q.Get("q"))
	if !ui.Trash && !ui.AlbumsOnly && ui.Space.Role == roleOwner {
		cursor := ""
		for {
			rows, next, e := list[membership](ctx, a, sp, "U-", cursor)
			if e != nil {
				return e
			}
			ui.Members = append(ui.Members, rows...)
			if next == "" {
				break
			}
			cursor = next
		}
		if err = a.loadArchivePolicy(r, &ui); err != nil {
			return err
		}
		ui.Usage, err = get[spaceUsage](ctx, a, sp, "usage")
		if err != nil && !errors.Is(err, missing) {
			return err
		}
	}
	ui.applyAlbumSort(a, w, r)
	for cursor := ""; ; {
		rows, next, err := list[album](ctx, a, sp, "A-", cursor)
		if err != nil {
			return err
		}
		ui.Albums = append(ui.Albums, rows...)
		if next == "" {
			break
		}
		cursor = next
	}
	if ui.Trash {
		ui.TrashOnly = q.Get("part") == "grid"
		ui.Sort = "updated"
		ui.sortAndPageAlbums(q.Get("after"))
		return a.localizedPage(w, r, ui)
	}
	ui.filterAlbums()
	// Only date ordering needs ranges outside the requested page.
	byCapture := ui.Sort == "captured" || ui.Sort == "captured-asc"
	if !byCapture {
		ui.sortAndPageAlbums(q.Get("after"))
	}
	if err := a.loadAlbumDates(ctx, ui.Albums); err != nil {
		return err
	}
	if byCapture {
		ui.sortAndPageAlbums(q.Get("after"))
	}
	return a.localizedPage(w, r, ui)
}

func (a *app) changeMembership(w http.ResponseWriter, r *http.Request, ui screen) error {
	ctx := r.Context()
	sp, uid := ui.Space.SK, ui.User.User
	if ui.Space.Role != roleOwner {
		return denied
	}
	user := r.PostFormValue("user")
	role := r.PostFormValue("role")
	if !strings.HasPrefix(user, "U-") || user == uid {
		return invalid
	}
	member, err := get[membership](ctx, a, user, sp)
	if err != nil {
		return err
	}
	mirror, err := get[membership](ctx, a, sp, user)
	if err != nil {
		return err
	}
	switch role {
	case "remove":
		member.remove = true
		mirror.remove = true
	case roleAdmin, roleEditor, roleViewer:
		member.Role = role
		mirror.Role = role
	default:
		return invalid
	}
	if err = a.save(ctx, member, mirror); err != nil {
		return err
	}
	return a.redirect(w, r, ui.Path+"#members")
}

// A shared name overrides membership and invite snapshots after the first rename.
func (a *app) spaceProfile(ctx context.Context, sp, fallback string) (spaceProfile, error) {
	p, err := get[spaceProfile](ctx, a, sp, "profile")
	if errors.Is(err, missing) {
		return spaceProfile{metadata: metadata{PK: sp, SK: "profile"}, Name: fallback}, nil
	}
	return p, err
}
