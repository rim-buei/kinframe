package library

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/rim-buei/kinframe/internal/storage"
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
	redirect := func(to string) error { http.Redirect(w, r, to, 303); return nil }
	if action == "logout" {
		ui.User.Expires = now() - 1
		if err = a.save(ctx, ui.User); err != nil {
			return err
		}
		cookie(w, "__Host-session", "", -1)
		return redirect("/")
	}
	if invite != "" {
		inv, err := get[invitation](ctx, a, "invite", digest(invite))
		if err != nil {
			return err
		}
		if inv.State != "open" {
			return missing
		}
		ui.Invite = invite
		if action == "accept" {
			inv.State = "used"
			member := membership{metadata: metadata{PK: uid, SK: inv.Space}, Space: inv.Space, Name: inv.Name, Role: inv.Role, User: uid}
			mirror := membership{metadata: metadata{PK: inv.Space, SK: uid}, Name: ui.User.Name, User: uid, Role: inv.Role}
			if err = a.save(ctx, inv, member, mirror); err != nil {
				return err
			}
			return redirect("/?space=" + inv.Space)
		}
		return page.Execute(w, ui)
	}
	owner, err := get[administrator](ctx, a, "instance", "owner")
	if err != nil && !errors.Is(err, missing) {
		return err
	}
	ui.Admin = owner.User == uid
	name := strings.TrimSpace(r.PostFormValue("name"))
	if len(name) > 240 {
		return invalid
	}
	sp, al := q.Get("space"), q.Get("album")
	if sp == "" {
		if action == "space" && ui.Admin && name != "" {
			sp = "S-" + id()
			if err = a.save(ctx, membership{metadata: metadata{PK: uid, SK: sp}, Space: sp, Name: name, User: uid, Role: "owner"}); err != nil {
				return err
			}
			return redirect("/?space=" + sp)
		}
		if action != "" {
			return denied
		}
		ui.Spaces, ui.Next, err = list[membership](ctx, a, uid, "S-", q.Get("after"))
		ui.Path = "/?"
	} else {
		if !strings.HasPrefix(sp, "S-") {
			return invalid
		}
		ui.Space, err = get[membership](ctx, a, uid, sp)
		if err != nil {
			return err
		}
		ui.Manage = ui.Space.Role == "owner" || ui.Space.Role == "admin"
		ui.Edit = ui.Manage || ui.Space.Role == "editor"
		ui.Path = "/?space=" + sp
		if al == "" {
			switch action {
			case "membership":
				if ui.Space.Role != "owner" {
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
				case "admin", "editor", "viewer":
					member.Role = role
					mirror.Role = role
				default:
					return invalid
				}
				if err = a.save(ctx, member, mirror); err != nil {
					return err
				}
				return redirect(ui.Path)
			case "album":
				if !ui.Edit || name == "" {
					return denied
				}
				al = "A-" + id()
				if err = a.save(ctx, ui.Space, album{task: task{metadata: metadata{PK: sp, SK: al}, Space: sp, State: "hot"}, Album: al, Name: name}); err != nil {
					return err
				}
				return redirect(ui.Path + "&album=" + al)
			case "invite":
				role := r.PostFormValue("role")
				if !ui.Manage || (role != "editor" && role != "viewer" && !(role == "admin" && ui.Space.Role == "owner")) {
					return denied
				}
				token := id() + id()
				if err = a.save(ctx, ui.Space, invitation{metadata: metadata{PK: "invite", SK: digest(token), Expires: now() + 604800}, Name: ui.Space.Name, Space: sp, Role: role, State: "open"}); err != nil {
					return err
				}
				ui.Link = a.origin + "/?invite=" + token
			case "":
			default:
				return invalid
			}
			if ui.Space.Role == "owner" {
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
			}
			if ui.Manage {
				ui.Usage, err = get[spaceUsage](ctx, a, sp, "usage")
				if err != nil && !errors.Is(err, missing) {
					return err
				}
			}
			ui.Albums, ui.Next, err = list[album](ctx, a, sp, "A-", q.Get("after"))
		} else {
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
			if sk := q.Get("export"); sk != "" {
				if e := a.exportLink(ctx, &ui, sk); e != nil {
					return e
				}
			}
			if file := q.Get("file"); file != "" {
				return a.file(w, r, ui, file)
			}
			if ui.Edit && ui.Album.State == "hot" {
				choices, _, e := list[album](ctx, a, sp, "A-", "")
				if e != nil {
					return e
				}
				for _, choice := range choices {
					if choice.SK != al && choice.State == "hot" {
						ui.Targets = append(ui.Targets, choice)
					}
				}
			}
			ui.Media, ui.Next, err = list[mediaItem](ctx, a, al, "M-", q.Get("after"))
			ui.Busy = ui.Album.Work != ""
			for _, m := range ui.Media {
				if m.State == "uploading" {
					ui.Busy = true
				}
			}
		}
	}
	if err != nil {
		return err
	}
	return page.Execute(w, ui)
}

func (a *app) file(w http.ResponseWriter, r *http.Request, ui screen, sk string) error {
	if !strings.HasPrefix(sk, "M-") {
		return invalid
	}
	m, err := get[mediaItem](r.Context(), a, ui.Album.SK, sk)
	if err != nil {
		return err
	}
	if m.State != "ready" {
		return denied
	}
	var key string
	switch r.URL.Query().Get("view") {
	case "thumb":
		key = storage.ThumbKey(m.Space, m.SK)
	case "preview":
		key = storage.PreviewKey(m.Space, m.SK)
	case "original":
		if ui.Album.State != "hot" {
			return denied
		}
		key = storage.OriginalKey(m.Space, m.SK)
	default:
		return invalid
	}
	dest, err := a.objects.PresignGet(r.Context(), key, 10*time.Minute)
	if err != nil {
		return err
	}
	http.Redirect(w, r, dest, 302)
	return nil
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
		if al.State != "hot" || name == "" {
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
		if action == "archive" && al.State == "hot" {
			al.State = "archiving"
		} else if action == "restore" && (al.State == "glacier" || al.State == "failed") {
			al.State = "restoring"
		} else {
			return invalid
		}
		al.schedule(0)
		if err := a.save(ctx, ui.Space, al); err != nil {
			return err
		}
		a.notify(ctx, al)
	case "upload":
		if al.State != "hot" || name == "" {
			return invalid
		}
		n, err := strconv.ParseInt(r.PostFormValue("size"), 10, 64)
		if err != nil || n < 1 || n > 100<<20 {
			return invalid
		}
		mime := r.PostFormValue("mime")
		kind := "photo"
		if strings.HasPrefix(mime, "video/") {
			kind = "video"
		} else if !strings.HasPrefix(mime, "image/") {
			return invalid
		}
		m := mediaItem{task: task{metadata: metadata{PK: al.SK, SK: fmt.Sprintf("M-%013d-%s", time.Now().UnixMilli(), id())}, Space: al.Space, State: "uploading"}, Album: al.SK, User: ui.User.User, Name: name, Kind: kind, MIME: mime, Size: n}
		m.schedule(960)
		signed, err := a.signer.PresignPostObject(ctx, &s3.PutObjectInput{Bucket: &a.bucket, Key: aws.String("incoming/" + m.PK + "/" + m.SK)}, func(o *s3.PresignPostOptions) {
			o.Expires = 15 * time.Minute
			o.Conditions = []any{[]any{"content-length-range", n, n}}
		})
		if err != nil {
			return err
		}
		if err = a.save(ctx, ui.Space, al, m); err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json")
		return json.NewEncoder(w).Encode(map[string]any{"url": signed.URL, "fields": signed.Values, "id": m.SK})
	default:
		sk := r.PostFormValue("item")
		if !strings.HasPrefix(sk, "M-") {
			return invalid
		}
		m, err := get[mediaItem](ctx, a, al.SK, sk)
		if err != nil {
			return err
		}
		switch action {
		case "cleanup":
			if !ui.Manage || (m.State != "failed" && m.State != "purge-failed") {
				return denied
			}
			m.State = "purging"
			m.schedule(0)
		case "undo", "purge":
			if al.State != "hot" || m.State != "trash" || m.Due <= now() {
				return denied
			}
			if action == "purge" {
				if !ui.Manage {
					return denied
				}
				m.State = "purging"
				m.schedule(0)
			} else {
				m.finish("ready")
			}
		default:
			return invalid
		}
		if err = a.save(ctx, ui.Space, al, m); err != nil {
			return err
		}
		if m.State == "purging" {
			a.notify(ctx, m)
		}
	}
	http.Redirect(w, r, ui.Path, 303)
	return nil
}
func (a *app) notify(ctx context.Context, r item) {
	if err := a.send(ctx, r); err != nil {
		log.Printf("scheduled retry for %s: %T", r.meta().SK, err)
	}
}
