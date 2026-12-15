package main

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
	User, Space, Album        record
	Rows, Members, Targets    []record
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
		ui.User, err = a.get(ctx, "session", digest(c.Value))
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
		inv, err := a.get(ctx, "invite", digest(invite))
		if err != nil {
			return err
		}
		if inv.State != "open" {
			return missing
		}
		ui.Invite = invite
		if action == "accept" {
			inv.State = "used"
			member := record{PK: uid, SK: inv.Space, Space: inv.Space, Name: inv.Name, Role: inv.Role, User: uid}
			mirror := record{PK: inv.Space, SK: uid, Name: ui.User.Name, User: uid, Role: inv.Role}
			if err = a.save(ctx, inv, member, mirror); err != nil {
				return err
			}
			return redirect("/?space=" + inv.Space)
		}
		return page.Execute(w, ui)
	}
	owner, err := a.get(ctx, "instance", "owner")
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
			if err = a.save(ctx, record{PK: uid, SK: sp, Space: sp, Name: name, User: uid, Role: "owner"}); err != nil {
				return err
			}
			return redirect("/?space=" + sp)
		}
		if action != "" {
			return denied
		}
		ui.Rows, ui.Next, err = a.list(ctx, uid, "S-", q.Get("after"))
		ui.Path = "/?"
	} else {
		if !strings.HasPrefix(sp, "S-") {
			return invalid
		}
		ui.Space, err = a.get(ctx, uid, sp)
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
				member, err := a.get(ctx, user, sp)
				if err != nil {
					return err
				}
				mirror, err := a.get(ctx, sp, user)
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
				if err = a.save(ctx, ui.Space, record{PK: sp, SK: al, Album: al, Space: sp, Name: name, State: "hot"}); err != nil {
					return err
				}
				return redirect(ui.Path + "&album=" + al)
			case "invite":
				role := r.PostFormValue("role")
				if !ui.Manage || (role != "editor" && role != "viewer" && !(role == "admin" && ui.Space.Role == "owner")) {
					return denied
				}
				token := id() + id()
				if err = a.save(ctx, ui.Space, record{PK: "invite", SK: digest(token), Name: ui.Space.Name, Space: sp, Role: role, State: "open", Expires: now() + 604800}); err != nil {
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
					rows, next, e := a.list(ctx, sp, "U-", cursor)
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
			ui.Rows, ui.Next, err = a.list(ctx, sp, "A-", q.Get("after"))
		} else {
			if !strings.HasPrefix(al, "A-") {
				return invalid
			}
			ui.Album, err = a.get(ctx, sp, al)
			if err != nil {
				return err
			}
			ui.Path += "&album=" + al
			if action != "" {
				return a.change(w, r, ui, action, name)
			}
			if file := q.Get("file"); file != "" {
				return a.file(w, r, ui, file)
			}
			if ui.Edit && ui.Album.State == "hot" {
				choices, _, e := a.list(ctx, sp, "A-", "")
				if e != nil {
					return e
				}
				for _, choice := range choices {
					if choice.SK != al && choice.State == "hot" {
						ui.Targets = append(ui.Targets, choice)
					}
				}
			}
			ui.Rows, ui.Next, err = a.list(ctx, al, "M-", q.Get("after"))
			ui.Busy = ui.Album.Work != ""
			for _, m := range ui.Rows {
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
	m, err := a.get(r.Context(), ui.Album.SK, sk)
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
		m := record{PK: al.SK, SK: fmt.Sprintf("M-%013d-%s", time.Now().UnixMilli(), id()), Space: al.Space, Album: al.SK, User: ui.User.User, Name: name, Kind: kind, MIME: mime, Size: n, State: "uploading"}
		m.schedule(960)
		signed, err := a.signer.PresignPostObject(ctx, &s3.PutObjectInput{Bucket: &a.bucket, Key: aws.String("incoming/" + m.SK)}, func(o *s3.PresignPostOptions) {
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
		m, err := a.get(ctx, al.SK, sk)
		if err != nil {
			return err
		}
		switch action {
		case "complete":
			if m.State != "uploading" || m.User != ui.User.User || m.Attempts != 0 {
				return denied
			}
			m.schedule(0)
			if err = a.save(ctx, m); err != nil {
				return err
			}
			a.notify(ctx, m)
			w.WriteHeader(202)
			return nil
		case "move":
			target := r.PostFormValue("target")
			if !strings.HasPrefix(target, "A-") || target == al.SK || al.State != "hot" || m.State != "ready" {
				return invalid
			}
			dest, err := a.get(ctx, al.Space, target)
			if err != nil {
				return err
			}
			if dest.State != "hot" {
				return denied
			}
			moved := m
			moved.PK = target
			moved.Album = target
			moved.Rev = 0
			m.remove = true
			if err = a.save(ctx, ui.Space, al, dest, m, moved); err != nil {
				return err
			}
			http.Redirect(w, r, ui.Path, 303)
			return nil
		case "trash":
			if al.State != "hot" || m.State != "ready" {
				return denied
			}
			m.State = "trash"
			m.schedule(30 * 86400)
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
		if action == "purge" {
			a.notify(ctx, m)
		}
	}
	http.Redirect(w, r, ui.Path, 303)
	return nil
}
func (a *app) notify(ctx context.Context, r record) {
	if err := a.send(ctx, r); err != nil {
		log.Printf("scheduled retry for %s: %T", r.SK, err)
	}
}
