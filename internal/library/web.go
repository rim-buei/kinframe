package library

import (
	_ "embed"
	"errors"
	"html/template"
	"net/http"
	"strings"
)

//go:embed index.html
var markup string

//go:embed upload.js
var script string
var page = template.Must(template.New("library").Parse(markup))

type screen struct {
	Usage                     spaceUsage
	ExportState, ExportURL    string
	User                      session
	Space                     membership
	Album                     album
	Spaces, Members           []membership
	Albums, Targets           []album
	Media                     []mediaItem
	Admin, Manage, Edit, Busy bool
	Link, Invite, Next, Path  string
}

func (a *app) route(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	switch r.Method + " " + r.URL.Path {
	case "GET /healthz":
		w.WriteHeader(204)
		return nil
	case "GET /upload.js":
		w.Header().Set("Content-Type", "text/javascript")
		_, err := w.Write([]byte(script))
		return err
	case "GET /login":
		return a.login(w, r)
	case "GET /auth/callback/google":
		return a.callback(w, r)
	case "GET /", "POST /":
	default:
		return missing
	}
	q := r.URL.Query()
	invite := q.Get("invite")
	c, err := r.Cookie("__Host-session")
	var ui screen
	if err == nil {
		ui.User, err = get[session](ctx, a, "session", digest(c.Value))
	}
	if err != nil {
		if !errors.Is(err, missing) && !errors.Is(err, http.ErrNoCookie) {
			return err
		}
		if r.Method == "POST" {
			return denied
		}
		ui.Invite = invite
		return page.Execute(w, ui)
	}
	uid := ui.User.User
	action := ""
	if r.Method == "POST" {
		action = r.PostFormValue("action")
		if action == "" {
			return invalid
		}
	}
	if action == "logout" {
		ui.User.Expires = now() - 1
		if err = a.save(ctx, ui.User); err != nil {
			return err
		}
		cookie(w, "__Host-session", "", -1)
		return redirect(w, r, "/")
	}
	if invite != "" {
		return a.invitePage(w, r, ui, invite, action)
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if len(name) > 240 {
		return invalid
	}
	sp, al := q.Get("space"), q.Get("album")
	if sp == "" {
		return a.spacesPage(w, r, ui, action, name)
	}
	if !strings.HasPrefix(sp, "S-") {
		return invalid
	}
	ui.Space, err = get[membership](ctx, a, uid, sp)
	if err != nil {
		return err
	}
	ui.Manage = ui.Space.canManage()
	ui.Edit = ui.Space.canEdit()
	ui.Path = "/?space=" + sp
	if al == "" {
		return a.spacePage(w, r, ui, action, name)
	}
	return a.albumPage(w, r, ui, al, action, name)
}

func redirect(w http.ResponseWriter, r *http.Request, to string) error {
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}
