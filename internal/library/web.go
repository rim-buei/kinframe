package library

import (
	"embed"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

//go:embed index.html
var markup string

//go:embed zip.js upload.js gallery.js save.js styles.css dark.css favicon.svg icon-*.png site.webmanifest
var assets embed.FS

type screen struct {
	MaxUploadMiB              int64
	SpacePolicy, Policy       archivePolicy
	ArchiveDate               time.Time
	Language, Preference      string
	Theme                     string
	SelectionExpiry           time.Time
	PreviewItem, PreviewKey   string
	CoverOutsideSelection     bool
	LinksView, FromLinks      bool
	After, GalleryAfter       string
	TimelineOnly, AlbumsOnly  bool
	RuleOnly                  bool
	Links                     []sharingLink
	Prefix                    string
	Sort, BrowseKey           string
	PreviewURL                string
	SharedAlbum               bool
	Selection                 string
	Trash, TrashOnly          bool
	TrashJob                  trashJob
	Usage                     spaceUsage
	ExportState, ExportURL    string
	User                      session
	Space                     membership
	Album                     album
	Spaces, Members           []membership
	Albums, Targets           []album
	Filter                    mediaFilter
	Cameras                   []cameraOption
	MediaDays                 map[string]mediaDay
	MediaTotal, MediaOffset   int
	PendingUploads            []string
	Media                     []mediaItem
	Admin, Manage, Edit, Busy bool
	Link, Invite, Next, Path  string
	InviteRole, AlbumQuery    string
}

func (a *app) route(w http.ResponseWriter, r *http.Request, ui *screen) error {
	ctx := r.Context()
	switch r.Method + " " + r.URL.Path {
	case "GET /healthz":
		w.WriteHeader(204)
		return nil
	case "GET /favicon.svg", "GET /zip.js", "GET /upload.js", "GET /gallery.js", "GET /save.js", "GET /styles.css", "GET /dark.css",
		"GET /icon-180.png", "GET /icon-192.png", "GET /icon-512.png", "GET /site.webmanifest":
		data, err := assets.ReadFile(r.URL.Path[1:])
		if err != nil {
			return err
		}
		// Firefox won't retain a no-store SVG favicon for bookmarks.
		const iconCache = "public, max-age=86400"
		contentType := "text/javascript"
		switch r.URL.Path {
		case "/favicon.svg":
			contentType = "image/svg+xml"
			w.Header().Set("Cache-Control", iconCache)
		case "/site.webmanifest":
			contentType = "application/manifest+json"
		case "/icon-180.png", "/icon-192.png", "/icon-512.png":
			contentType = "image/png"
			w.Header().Set("Cache-Control", iconCache)
		case "/styles.css", "/dark.css":
			contentType = "text/css"
		}
		w.Header().Set("Content-Type", contentType)
		_, err = w.Write(data)
		return err
	case "GET /login":
		return a.login(w, r)
	case "GET /auth/callback/google":
		return a.callback(w, r)
	case "GET /", "POST /":
	default:
		if r.Method != "GET" || !strings.HasPrefix(r.URL.Path, "/s/") {
			return missing
		}
	}
	q := r.URL.Query()
	invite := q.Get("invite")
	short := strings.HasPrefix(r.URL.Path, "/s/")
	if !short && (q.Has("preview") || q.Get("view") == "shared-cover" || (q.Has("set") && !shortCode.MatchString(q.Get("set")))) {
		return missing
	}
	c, err := r.Cookie(a.cookieName("__Host-session"))
	if err == nil {
		ui.User, err = get[session](ctx, a, "session", digest(c.Value))
	}
	if err != nil && !errors.Is(err, missing) && !errors.Is(err, http.ErrNoCookie) {
		return err
	}
	if short {
		return a.openShortLink(w, r, ui)
	}
	if err != nil {
		if r.Method == "POST" {
			return denied
		}
		ui.Invite = invite
		if path := sharedAlbumPath(r); path != "" {
			ui.SharedAlbum = true
			ui.Selection = q.Get("set")
			ui.Path = "/login" + path[1:]
		}
		return a.localizedPage(w, r, *ui)
	}
	uid := ui.User.User
	action := ""
	if r.Method == "POST" {
		action = r.PostFormValue("action")
		if action == "" {
			return invalid
		}
	}
	if action == "preferences" || action == "language" {
		return a.changePreferences(w, r, uid)
	}
	if action == "logout" {
		ui.User.Expires = now() - 1
		if err = a.save(ctx, ui.User); err != nil {
			return err
		}
		a.cookie(w, "__Host-session", "", -1)
		return a.redirect(w, r, "/")
	}
	if invite != "" {
		return a.invitePage(w, r, *ui, invite, action)
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if len(name) > 240 {
		return invalid
	}
	ui.After = q.Get("after")
	sp, al := q.Get("space"), q.Get("album")
	if sp == "" {
		if r.Method == "GET" && r.URL.RawQuery == "" {
			key := lastSpaceKey(uid)
			if c, e := r.Cookie(a.cookieName(key)); e == nil && spaceID.MatchString(c.Value) {
				_, e = get[membership](ctx, a, uid, c.Value)
				if e == nil {
					return a.redirect(w, r, "/?space="+c.Value)
				}
				if !errors.Is(e, missing) {
					return e
				}
				a.cookie(w, key, "", -1)
			}
		}
		return a.spacesPage(w, r, *ui, action, name)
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
	ui.BrowseKey = digest(uid + "/" + sp)[:16]
	if al == "" {
		return a.spacePage(w, r, *ui, action, name)
	}
	return a.albumPage(w, r, *ui, al, action, name)
}

// An album, its trash and its links have independent pagination cursors.
func (ui screen) GalleryReturn() string {
	path := ui.GalleryPath()
	if ui.GalleryAfter != "" {
		path += "&after=" + url.QueryEscape(ui.GalleryAfter)
	}
	return path
}

func (ui screen) ListBase(view string) string {
	path := ui.GalleryPath() + "&view=" + view
	if ui.GalleryAfter != "" {
		path += "&galleryAfter=" + url.QueryEscape(ui.GalleryAfter)
	}
	return path
}

func (ui screen) PagerPath() string {
	if ui.Trash {
		return ui.ListBase("trash")
	}
	if ui.LinksView {
		return ui.ListBase("links")
	}
	return ui.GalleryPath()
}

func (ui screen) listPage(view string) string {
	path := ui.ListBase(view)
	if ui.After != "" {
		path += "&after=" + url.QueryEscape(ui.After)
	}
	return path
}

// Inline settings use the same validation and writes as the native forms.
func (a *app) settingSaved(w http.ResponseWriter, r *http.Request, to string) error {
	if r.PostFormValue("inline") != "1" {
		return a.redirect(w, r, to)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var receiptID = regexp.MustCompile("^" + uuidPattern + "$")

func (a *app) redirect(w http.ResponseWriter, r *http.Request, to string) error {
	// Return a tab-local acknowledgement only for successful form submissions.
	if receipt := r.PostForm.Get("receipt"); r.Method == http.MethodPost && receiptID.MatchString(receipt) {
		if dest, err := url.Parse(to); err == nil {
			q := dest.Query()
			q.Set("receipt", receipt)
			dest.RawQuery = q.Encode()
			to = dest.String()
		}
	}
	http.Redirect(w, r, a.prefix+to, http.StatusSeeOther)
	return nil
}

func lastSpaceKey(uid string) string { return "__Host-space-" + digest(uid)[:16] }

func (a *app) renderPage(w http.ResponseWriter, ui screen) error {
	ui.MaxUploadMiB = a.uploadLimitMiB()
	ui.Prefix = a.prefix
	if ui.Path != "" {
		ui.Path = a.prefix + ui.Path
	}
	if ui.Space.SK != "" {
		a.cookie(w, lastSpaceKey(ui.User.User), ui.Space.SK, 180*86400)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tmpl := page
	if ui.Language == "ja" {
		tmpl = japanesePage
	}
	if ui.RuleOnly {
		return tmpl.ExecuteTemplate(w, "auto-archive", ui)
	}
	if ui.TrashOnly {
		return tmpl.ExecuteTemplate(w, "trash-grid", ui)
	}
	if ui.AlbumsOnly {
		return tmpl.ExecuteTemplate(w, "album-grid", ui)
	}
	if ui.TimelineOnly {
		return tmpl.ExecuteTemplate(w, "timeline", ui)
	}
	return tmpl.Execute(w, ui)
}

func (ui screen) UploadLimitLabel() string { return formatSize(ui.MaxUploadMiB << 20) }

func formatSize(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	size := float64(n)
	// Promote values that would round to 1000.0 in the current unit.
	for _, unit := range []string{"kB", "MB", "GB", "TB", "PB", "EB"} {
		size /= 1000
		if size < 999.95 {
			return strings.TrimSuffix(fmt.Sprintf("%.1f", size), ".0") + " " + unit
		}
	}
	return fmt.Sprintf("%d B", n)
}
