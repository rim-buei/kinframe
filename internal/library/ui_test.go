package library

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestGalleryPermissions(t *testing.T) {
	ui := screen{
		User:    session{User: "U-user", Name: "Alex"},
		Space:   membership{metadata: metadata{SK: "S-family"}, Name: "Family"},
		Album:   album{task: task{metadata: metadata{SK: "A-trip"}, State: stateHot}, Name: "Summer"},
		Path:    "/?space=S-family&album=A-trip",
		Next:    "next",
		Targets: []album{{task: task{metadata: metadata{SK: "A-dest"}}, Name: "Autumn", CaptureDates: &captureDates{First: "2025-09-03", Last: "2025-09-08"}}},
		Media: []mediaItem{
			{task: task{metadata: metadata{SK: "M-photo"}, State: stateReady}, Name: "Beach.jpg", Captured: "2025-08-12 14:30:00"},
			{task: task{metadata: metadata{SK: "M-video"}, State: stateReady}, Name: "Trip.mp4", Kind: "video"},
			{task: task{metadata: metadata{SK: "M-trash"}, State: "trash"}, Name: "Removed.jpg"},
		},
	}
	for _, tc := range []struct {
		role, state  string
		edit, manage bool
	}{
		{"viewer", stateHot, false, false}, {"editor", stateHot, true, false}, {"admin", stateHot, true, true}, {"admin", stateGlacier, true, true},
		{"viewer", stateGlacier, false, false}, {"editor", stateGlacier, true, false},
	} {
		t.Run(tc.role+"-"+tc.state, func(t *testing.T) {
			ui.Space.Role = tc.role
			ui.Edit, ui.Manage, ui.Album.State = tc.edit, tc.manage, tc.state
			ui.Album.Cover = "M-photo"
			var out bytes.Buffer
			if err := page.Execute(&out, ui); err != nil {
				t.Fatal(err)
			}
			if tc.edit {
				header, _, _ := strings.Cut(out.String(), `class="media-grid"`)
				if !strings.Contains(header, `class="gallery-trash" href="/?space=S-family&amp;album=A-trip&amp;view=trash"`) ||
					strings.Count(out.String(), `class="gallery-trash"`) != 1 {
					t.Error("expected a single trash link above the album grid")
				}
			}
			before, panel, ok := strings.Cut(out.String(), `<section id="share"`)
			if !ok || strings.Contains(before, `aria-label="Manage sharing links"`) != tc.manage ||
				strings.Contains(panel, `aria-label="Manage sharing links"`) {
				t.Error("only managers should have a direct link outside the share panel")
			}
			hot := tc.state == stateHot
			wantReset := 0
			if tc.edit {
				wantReset = 2 // Album settings and the current cover's menu.
			}
			if got := strings.Count(out.String(), `value="unset-cover"`); got != wantReset {
				t.Errorf("got %d cover reset controls, want %d", got, wantReset)
			}
			// Changing a cover from the thumbnail menu and resetting it from
			// either entry point must explain the same impact before submitting.
			if tc.edit {
				if strings.Count(out.String(), "Existing sharing links will still work") != 3 ||
					!strings.Contains(out.String(), `data-subject="Trip.mp4" data-confirm="Anyone with a new sharing link`) ||
					strings.Count(out.String(), `data-confirm="Return to automatic cover selection?`) != 2 {
					t.Error("missing cover change confirmation")
				}
			}
			wantPicks := 2
			if picks := strings.Count(out.String(), `form="selection"`); picks != wantPicks {
				t.Errorf("got %d selectable items, want %d", picks, wantPicks)
			}
			settings := tc.edit
			for token, want := range map[string]bool{
				`class="photo-actions"`: true, `id="photo-sheet"`: true, `data-select-item`: true, `<time>2025-08-12 14:30:00</time>`: true,
				`data-copy-album`: hot && tc.edit, `data-copy-selected`: hot && tc.edit, `id="copy-items"`: hot && tc.edit,
				`data-exit`: true, `data-actions`: true, `data-all`: true,
				`value="share-selection"`: true, "Share selection": true, `data-move`: hot && tc.edit,
				`id="move-items"`: hot && tc.edit, `placeholder="Search albums by name"`: hot && tc.edit, `<fieldset disabled aria-label="Destination album">`: hot && tc.edit,
				`name="target" required value="A-dest"><span translate="no">Autumn</span><span class="album-info">Sep 3–8, 2025</span>`: hot && tc.edit,
				fmt.Sprintf(`data-limit="%d"`, exportLimit):    hot,
				fmt.Sprintf(`data-limit="%d"`, selectionLimit): true,
				`data-viewer-trash`:                            hot && tc.edit, `data-zoom`: false, `data-info`: true,
				`role="switch"`: tc.manage, `data-settings>`: settings, `value="rename"`: tc.edit, `value="album-trash"`: hot && tc.edit || tc.manage,
				`class="usage"`:         settings,
				`class="gallery-trash"`: tc.edit, `class="select-mode"`: false, `class="select-start"`: false, `data-edit-date`: tc.edit, ">Photos and videos": false,
				`aria-label="Select Beach.jpg"`: true, `aria-label="Select Trip.mp4"`: true,
				"Share album": true, "Share link": true, "Save files": hot, "Clear selection": true, "Save / Share": false, "Create 14-day link": false,
				">Original</a>": false, `data-original="/?space=S-family&amp;album=A-trip&amp;file=M-photo&amp;view=original"`: hot, `href="/?space=S-family&amp;album=A-trip&amp;file=M-video&amp;view=original"`: hot,
				"data-photo": true, "data-video": hot, "view=original": hot, "view=preview": true,
				"Removed.jpg": false, "M-trash&amp;view": false, "/zip.js": hot && tc.edit, "/upload.js": hot && tc.edit,
				`value="archive"`: hot && tc.manage, `value="restore"`: !hot && tc.manage,
				`id="selection"`: true, "#ZgotmplZ": false, "data-save-current": hot, "data-save": hot, "data-download": false, "Save image": hot, "view=download": false, "data-save-item": hot, "Save video": hot, "value=\"zip\"": hot,
			} {
				if strings.Contains(out.String(), token) != want {
					t.Errorf("expected %q present: %t", token, want)
				}
			}
		})
	}
}

func TestPublicAssets(t *testing.T) {
	for path, mime := range map[string]string{"/site.webmanifest": "application/manifest+json", "/favicon.svg": "image/svg+xml", "/styles.css": "text/css", "/dark.css": "text/css", "/gallery.js": "text/javascript", "/save.js": "text/javascript", "/zip.js": "text/javascript", "/upload.js": "text/javascript"} {
		w := httptest.NewRecorder()
		new(app).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.Len() == 0 || w.Header().Get("Content-Type") != mime {
			t.Errorf("invalid asset %s", path)
		}
	}
}

func TestIconCachePolicy(t *testing.T) {
	for policy, paths := range map[string][]string{
		"public, max-age=86400": {"/favicon.svg", "/icon-180.png", "/icon-192.png", "/icon-512.png"},
		"private, no-store":     {"/", "/styles.css", "/gallery.js", "/site.webmanifest", "/?space=S-test&album=A-test&file=M-test&view=original"},
	} {
		for _, path := range paths {
			w := httptest.NewRecorder()
			new(app).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if got := w.Result().Header.Get("Cache-Control"); got != policy {
				t.Errorf("%s: Cache-Control = %q, want %q", path, got, policy)
			}
		}
	}
}

func TestLoginHTMLResponse(t *testing.T) {
	w := httptest.NewRecorder()
	new(app).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if got := w.Result().Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if !bytes.HasPrefix(w.Body.Bytes(), []byte("<!doctype html>")) {
		t.Error("expected doctype at byte zero")
	}
	if !strings.Contains(w.Body.String(), "<title>Sign in · Kinframe</title>") {
		t.Error("expected capitalized product name in page title")
	}
}

func TestSharedAlbumLogin(t *testing.T) {
	path := "/?space=S-" + id() + "&album=A-" + id()
	w := httptest.NewRecorder()
	new(app).ServeHTTP(w, httptest.NewRequest("GET", path+"&after=private", nil))
	if !strings.Contains(w.Body.String(), `href="/login`+strings.ReplaceAll(path[1:], "&", "&amp;")+`"`) || strings.Contains(w.Body.String(), "private") {
		t.Fatal("login did not preserve only the album destination")
	}
}

func TestProxyMount(t *testing.T) {
	a := app{prefix: "/photos", origin: "https://example.com"}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	for _, s := range []string{`href="/photos/icon-180.png"`, `href="/photos/site.webmanifest"`, `href="/photos/favicon.svg"`, `src="/photos/favicon.svg"`, `>Kinframe</a>`, `href="/photos/styles.css"`, `href="/photos/login?invite=`, `href="/photos/"`} {
		if !strings.Contains(w.Body.String(), s) {
			t.Errorf("missing %s", s)
		}
	}
	w = httptest.NewRecorder()
	ui := screen{User: session{User: "user"}, Space: membership{metadata: metadata{SK: "S-family"}}, Album: album{task: task{metadata: metadata{SK: "A-trip"}, State: stateHot}}, Path: "/?space=S-family&album=A-trip"}
	if err := a.renderPage(w, ui); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`data-share="/photos/?space=S-family&amp;album=A-trip"`, `src="/photos/gallery.js"`, `src="/photos/favicon.svg"`, `>Kinframe</a>`, `action="/photos/"`} {
		if !strings.Contains(w.Body.String(), s) {
			t.Errorf("missing %s", s)
		}
	}
	c := w.Result().Cookies()[0]
	if c.Path != "/photos/" || !c.Secure || !c.HttpOnly || !strings.HasPrefix(c.Name, "__Secure-kinframe-") {
		t.Fatal("cookie scope")
	}
}

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1 kB", 1500: "1.5 kB", 999949: "999.9 kB", 999950: "1 MB", 12345678: "12.3 MB", 1e9: "1 GB", 1e12: "1 TB", 1e15: "1 PB", 1e18: "1 EB",
	} {
		if got := formatSize(n); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestFilterResultCounts(t *testing.T) {
	ui := screen{User: session{User: "user"}, Album: album{task: task{metadata: metadata{SK: "A-1"}, State: stateHot}}, Filter: mediaFilter{Kind: "photo"}, MediaTotal: 1234}
	for lang, label := range map[string]string{"ja": "1,234件", "en": "1,234 matches"} {
		var out strings.Builder
		if err := localizedTemplate(lang).Execute(&out, ui); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), label) || !strings.Contains(out.String(), `data-total="1234"`) {
			t.Error("expected localized match count and numeric viewer total", lang)
		}
	}
}

func TestHomeIcons(t *testing.T) {
	for _, size := range []int{180, 192, 512} {
		w := httptest.NewRecorder()
		new(app).ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/icon-%d.png", size), nil))
		cfg, err := png.DecodeConfig(w.Body)
		if err != nil || cfg.Width != size || cfg.Height != size || w.Header().Get("Content-Type") != "image/png" {
			t.Errorf("invalid %dpx icon: %v", size, err)
		}
	}
}

func TestArchiveControls(t *testing.T) {
	ui := screen{User: session{User: "user"}, Album: album{task: task{metadata: metadata{SK: "A-test"}, State: stateHot}}, Edit: true, Manage: true,
		Media: []mediaItem{{task: task{metadata: metadata{SK: "M-video"}, State: stateReady}, Kind: "video", Name: "movie.mp4"}}}
	render := func() string {
		t.Helper()
		var buf bytes.Buffer
		if err := page.Execute(&buf, ui); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	html := render()
	if strings.Count(html, `name="archive-class"`) != 3 || !strings.Contains(html, `value="GLACIER" checked`) {
		t.Fatal("expected three classes with Flexible Retrieval selected")
	}
	for _, opt := range archiveOptions {
		if japanese[opt.Access] == "" || japanese[opt.Minimum] == "" {
			t.Error("missing translation for", opt.Name)
		}
	}
	ui.Album.State = stateGlacier
	if html = render(); !strings.Contains(html, "Glacier Flexible Retrieval") || strings.Contains(html, "data-video") {
		t.Fatal("legacy archive must require restore")
	}
	ui.Album.ArchiveClass = "GLACIER_IR"
	for _, manage := range []bool{true, false} {
		ui.Edit, ui.Manage = manage, manage
		html = render()
		for token, want := range map[string]bool{
			"Glacier Instant Retrieval": true, "data-video": true, "data-save-item": true, "data-save-current": true, `value="zip"`: true,
			`value="restore"`: manage, `value="archive"`: false, `value="set-cover"`: manage, `value="trash"`: false, `id="upload"`: false,
		} {
			if strings.Contains(html, token) != want {
				t.Errorf("manage=%t: %q present should be %t", manage, token, want)
			}
		}
	}
	ui.Album.Work, ui.Busy, ui.Album.Pinned = workPending, true, true
	for _, state := range []string{stateArchiving, stateRestoring} {
		ui.Album.State = state
		if ui.Album.OriginalsAvailable() {
			t.Error("originals unlocked during transition")
		}
		for _, role := range []string{"viewer", "editor", "admin"} {
			ui.Edit, ui.Manage = role != "viewer", role == "admin"
			html = render()
			for token, want := range map[string]bool{
				"data-settings>": ui.Edit, "Storage usage": ui.Edit,
				"You can change settings when processing finishes.": ui.Edit,
				"pin-description\" disabled":                        ui.Manage, "aria-checked=\"true\"": ui.Manage,
				"S3 Standard → Glacier Instant Retrieval": ui.Manage && state == stateArchiving,
				"Glacier Instant Retrieval → S3 Standard": ui.Manage && state == stateRestoring,
				"data-save-current":                       false, "data-edit-date": false, "data-open-upload": false,
				"value=\"share-selection\"": false, "value=\"restore\"": false, "value=\"rename\"": false,
				"value=\"archive\"": false, "value=\"album-trash\"": false, "value=\"set-cover\"": false,
			} {
				if strings.Contains(html, token) != want {
					t.Errorf("%s %s: %q present should be %t", state, role, token, want)
				}
			}
		}
	}
}

func TestAccountedUsage(t *testing.T) {
	var u spaceUsage
	for _, m := range []mediaItem{
		{task: task{State: stateReady}, Accounted: true, Size: 100, PreviewBytes: 10},
		{task: task{State: stateTrash}, Accounted: true, Size: 200, PreviewBytes: 20, Kind: "video"},
		{task: task{State: statePurging}, Accounted: true, Size: 300, PreviewBytes: 30, Kind: "video"},
		{task: task{State: stateFailed}, Size: 400, Kind: "photo"},
		{task: task{State: stateDeleted}, Size: 500, Kind: "video"},
	} {
		u.add(m)
	}
	if u.Photos != 1 || u.Videos != 2 || u.Total() != 660 {
		t.Fatal(u)
	}
}

func TestSpaceSettings(t *testing.T) {
	ui := screen{User: session{User: "U-test"}, Space: membership{metadata: metadata{SK: "S-test"}, Role: roleOwner}, Usage: spaceUsage{Size: 1200000, PreviewBytes: 300000, Photos: 1234567, Videos: 42}}
	var out bytes.Buffer
	if err := page.Execute(&out, ui); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Space settings", "Photos</dt><dd>1,234,567", "Videos</dt><dd>42", "1.2 MB", "300 kB", "1.5 MB", "Counts and storage include items in trash."} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("missing %s", s)
		}
	}
}

func TestMemberControls(t *testing.T) {
	ui := screen{
		User:    session{User: "U-owner", Name: "Alex"},
		Space:   membership{metadata: metadata{SK: "S-family"}, Name: "Family"},
		Members: []membership{{User: "U-guest", Name: "Kim", Role: roleEditor}},
		Link:    "https://example.org/?invite=token", InviteRole: roleEditor,
		Manage: true, Edit: true,
	}
	for _, role := range []string{roleOwner, roleAdmin} {
		ui.Space.Role = role
		var buf bytes.Buffer
		if err := page.Execute(&buf, ui); err != nil {
			t.Fatal(err)
		}
		html := buf.String()
		for _, want := range []string{`action="#members"`, `id="invite-url"`, `value="editor" selected`} {
			if !strings.Contains(html, want) {
				t.Errorf("%s missing %s", role, want)
			}
		}
		for _, control := range []string{`value="admin"`, `value="membership"`, `value="remove"`, `U-guest`} {
			if strings.Contains(html, control) != (role == roleOwner) {
				t.Errorf("%s unexpected visibility of %s", role, control)
			}
		}
		if strings.Contains(html, `<option value="remove"`) {
			t.Fatal("removal must be separate from role changes")
		}
	}
}

func TestViewerDetails(t *testing.T) {
	m := mediaItem{task: task{metadata: metadata{SK: "M-1704067200000-test"}, State: stateReady}, Kind: "video", Name: "Holiday.mov", MIME: "video/quicktime", Size: 3200000, Captured: "2020-01-01 11:30:00", CapturedOverride: "2021-01-01 11:30:00"}
	ui := screen{User: session{User: "U-me"}, Space: membership{metadata: metadata{SK: "S-home"}}, Album: album{task: task{metadata: metadata{SK: "A-trip"}, State: stateHot}}, Media: []mediaItem{m}, Selection: "selection"}
	var out bytes.Buffer
	if err := page.Execute(&out, ui); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{`data-uploaded="2024-01-01T00:00:00.000Z"`, `data-camera="2020-01-01 11:30:00"`, `data-captured="2021-01-01 11:30:00"`, `data-format="video/quicktime"`, `data-filesize="3.2 MB"`, `data-info`} {
		if !strings.Contains(out.String(), token) {
			t.Error("missing", token)
		}
	}
	if strings.Contains(out.String(), "data-viewer-trash") {
		t.Error("shared selection has a trash action")
	}
	if strings.Contains(out.String(), `value="share-selection"`) || strings.Contains(out.String(), "data-move") {
		t.Error("shared selection offers to share a subset or move items")
	}
}

func TestEmptyTrash(t *testing.T) {
	ui := screen{User: session{User: "U-member"}, Space: membership{metadata: metadata{SK: "S-home"}}, Album: album{task: task{metadata: metadata{SK: "A-home", Rev: 8}, State: stateHot}}, Trash: true, Edit: true, Manage: true}
	render := func(want bool) {
		t.Helper()
		var out bytes.Buffer
		if err := japanesePage.Execute(&out, ui); err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"ゴミ箱を空にする", "すべて完全に削除", `value="empty-trash"`, `name="confirm" value="8"`} {
			if strings.Contains(out.String(), marker) != want {
				t.Errorf("expected %q present: %t", marker, want)
			}
		}
	}
	render(false)
	ui.Media = []mediaItem{{task: task{State: statePurgeFailed}, FailedImport: true}}
	render(false)
	ui.Media = []mediaItem{{task: task{State: stateTrash}}}
	render(true)
	ui.Manage = false
	render(false)
	ui.Manage = true
	ui.Album.State = stateGlacier
	render(false)
	ui.Album.State = stateHot
	ui.TrashJob = trashJob{task: task{Work: workPending}, ThroughRev: 8}
	render(false)
	ui.Media = nil
	ui.TrashJob.Retrying = true
	var out bytes.Buffer
	if err := japanesePage.Execute(&out, ui); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "未完了の項目の削除を再試行") || strings.Contains(out.String(), `class="empty"`) {
		t.Error("retrying trash should not show an empty state")
	}
	ui.TrashJob.finish(stateFailed)
	ui.TrashJob.Partial = true
	render(false) // The failed item has already been retried individually.
}

func TestTrashCutoff(t *testing.T) {
	job := trashJob{ThroughRev: 5}
	for _, tc := range []struct {
		state              string
		rev                int64
		failedImport, want bool
	}{
		{stateTrash, 0, false, true},
		{stateTrash, 5, false, true},
		{stateTrash, 6, false, false},
		{statePurgeFailed, 1, false, true},
		{statePurgeFailed, 1, true, false},
		{stateReady, 1, false, false},
		{statePurging, 1, false, false},
		{stateFailed, 0, false, false},
	} {
		if job.Includes(mediaItem{task: task{State: tc.state}, TrashRev: tc.rev, FailedImport: tc.failedImport}) != tc.want {
			t.Error(tc)
		}
	}
}

func TestPermanentDeletionPrompts(t *testing.T) {
	al := album{task: task{metadata: metadata{SK: "A-old"}, State: stateAlbumTrash}, Name: "Summer & Fall"}
	ui := screen{User: session{User: "U-me"}, Space: membership{metadata: metadata{SK: "S-home"}}, Edit: true, Manage: true, Albums: []album{al}}
	check := func(want ...string) {
		t.Helper()
		var out bytes.Buffer
		if err := page.Execute(&out, ui); err != nil {
			t.Fatal(err)
		}
		if strings.Count(out.String(), `id="confirmation"`) != 1 {
			t.Error("expected one shared confirmation dialog")
		}
		for _, marker := range want {
			if !strings.Contains(out.String(), marker) {
				t.Error("missing", marker)
			}
		}
	}
	ui.Trash = true
	check(`data-delete data-title="Summer &amp; Fall"`, `required name="confirm"`, `value="album-purge">Delete album forever`)
	ui.Trash, ui.Album = true, al
	ui.Album.State = stateHot
	ui.Media = []mediaItem{{task: task{State: stateTrash, Due: now() + 86400}, Name: "one.jpg"}}
	check(`class="media-grid trash-grid"`, `alt="one.jpg"`, `&amp;view=thumb`, `data-delete data-subject="one.jpg"`, `value="purge">Delete forever`, `value="empty-trash">Delete all items forever`)
	ui.Media[0].Kind = "video"
	check(`class="trash-tile video-tile"`, `id="photo-sheet"`, `value="undo"`)
}

func TestRedirectReceipt(t *testing.T) {
	a := app{prefix: "/photos"}
	token := id()
	for _, tc := range []struct {
		method, receipt, want string
	}{
		{"POST", token, token},
		{"POST", "", ""},
		{"POST", "bad&view=trash", ""},
		{"GET", token, ""},
	} {
		r := httptest.NewRequest(tc.method, "/?space=S-test", nil)
		r.PostForm = map[string][]string{"receipt": {tc.receipt}}
		w := httptest.NewRecorder()
		if err := a.redirect(w, r, "/?space=S-test#members"); err != nil {
			t.Fatal(err)
		}
		target, err := w.Result().Location()
		if err != nil || target.Path != "/photos/" || target.Fragment != "members" ||
			target.Query().Get("space") != "S-test" || target.Query().Get("receipt") != tc.want || target.Query().Has("view") {
			t.Fatalf("unexpected redirect for %v: %v (%v)", tc, target, err)
		}
	}
}

func TestActionIcons(t *testing.T) {
	var defs bytes.Buffer
	if err := page.ExecuteTemplate(&defs, "icons", nil); err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`{{template "icon" "([^"]+)"}}`).FindAllStringSubmatch(markup, -1)
	if len(names) == 0 {
		t.Fatal("no icon references found")
	}
	for _, match := range names {
		id := "icon-" + match[1]
		if strings.Count(defs.String(), `id="`+id+`"`) != 1 {
			t.Errorf("missing or duplicate definition of %s", id)
		}
		var svg bytes.Buffer
		if err := page.ExecuteTemplate(&svg, "icon", match[1]); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(svg.String(), `href="#`+id+`"`) || !strings.Contains(svg.String(), `aria-hidden="true"`) {
			t.Errorf("unexpected icon markup: %s", svg.String())
		}
	}
}

func TestListNavigation(t *testing.T) {
	a := app{prefix: "/photos"}
	const albumPath = "/?space=S-family&album=A-trip"
	const base = "/photos/?space=S-family&amp;album=A-trip"
	ui := screen{
		User: session{User: "U-me"}, Space: membership{metadata: metadata{SK: "S-family"}},
		Album: album{task: task{metadata: metadata{SK: "A-trip"}, State: stateHot}}, Path: albumPath, After: "M-earlier", Trash: true,
	}
	render := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		if err := a.renderPage(w, ui); err != nil {
			t.Fatal(err)
		}
		return w.Body.String()
	}
	if ui.listPage("trash") != albumPath+"&view=trash&after=M-earlier" ||
		!strings.Contains(render(), `rel="first" href="`+base+`&amp;view=trash"`) {
		t.Fatal("missing trash cursor or first page link on an empty last page")
	}
	ui.Trash, ui.LinksView, ui.After = false, true, "H-earlier"
	ui.Links = []sharingLink{{metadata: metadata{SK: "H-picked"}, Code: "picked", Items: []string{"M-photo"}}}
	if ui.listPage("links") != albumPath+"&view=links&after=H-earlier" {
		t.Fatal("lost cursor when revoking a link")
	}
	body := render()
	for _, marker := range []string{
		`rel="first" href="` + base + `&amp;view=links"`,
		`href="` + base + `"`,
		`href="` + base + `&amp;set=picked&amp;from=links"`,
	} {
		if !strings.Contains(body, marker) {
			t.Error("missing", marker)
		}
	}
	ui.Filter.Kind, ui.GalleryAfter, ui.Next = "video", "M-page", "H-next"
	if ui.listPage("links") != albumPath+"&kind=video&view=links&galleryAfter=M-page&after=H-earlier" ||
		!strings.Contains(render(), `rel="next" href="`+base+`&amp;kind=video&amp;view=links&amp;galleryAfter=M-page&amp;after=H-next"`) {
		t.Fatal("link pagination must keep its own cursor separate from the gallery cursor")
	}
	ui.Filter.Kind, ui.GalleryAfter, ui.Next = "", "", ""
	ui.Path, ui.LinksView, ui.Selection = albumPath, false, "picked"
	for _, fromLinks := range []bool{true, false} {
		ui.FromLinks = fromLinks
		body = render()
		if strings.Contains(body, `data-back-links`) != ui.FromLinks ||
			!strings.Contains(body, `data-share="/photos/s/picked"`) ||
			strings.Contains(body, "H-earlier") || strings.Contains(body, `rel="first"`) {
			t.Fatal("incorrect preview navigation or shared URL")
		}
	}
}

func TestTrashDaysLeft(t *testing.T) {
	for _, state := range []string{stateAlbumTrash, stateTrash} {
		for seconds, want := range map[int64]int64{-1: 0, 0: 0, 60: 1, 86400: 1, 86460: 2, 30 * 86400: 30} {
			row := task{State: state, Due: now() + seconds}
			if got := row.DaysLeft(); got != want {
				t.Fatalf("%s %d seconds: got %d want %d", state, seconds, got, want)
			}
		}
	}
}

func TestTrashMenusRequireAnAction(t *testing.T) {
	for _, tc := range []struct {
		state, album, work, marker string
		manage, menu               bool
	}{
		{stateTrash, stateHot, "", "Recover", false, true},
		{stateTrash, stateGlacier, "", "1 day left", true, false},
		{stateTrash, stateHot, workPending, "Processing", true, false},
		{statePurgeFailed, stateHot, "", "File deletion failed", false, false},
		{statePurgeFailed, stateHot, "", "Retry deletion", true, true},
	} {
		ui := screen{Album: album{task: task{metadata: metadata{SK: "A-one"}, State: tc.album}}, Manage: tc.manage,
			TrashJob: trashJob{task: task{Work: tc.work}}, Media: []mediaItem{{task: task{State: tc.state, Due: now() + 3600}}}}
		var out bytes.Buffer
		if err := page.ExecuteTemplate(&out, "trash-grid", ui); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), `class="photo-actions"`) != tc.menu || !strings.Contains(out.String(), tc.marker) {
			t.Errorf("unexpected trash controls for %+v: %s", tc, out.String())
		}
	}
}

func TestArchiveAccessLabels(t *testing.T) {
	for _, opt := range archiveOptions {
		al := album{task: task{metadata: metadata{SK: "A-trip"}, State: stateGlacier}, ArchiveClass: opt.Class}
		ui := screen{Album: al, Albums: []album{al}, Selection: "picked",
			Media: []mediaItem{{task: task{State: stateReady}, Kind: "video"}}}
		label := "Preview only"
		if opt.Class == "GLACIER_IR" {
			label = "Instant access"
		}
		for _, name := range []string{"album-grid", "album"} {
			for _, ja := range []bool{false, true} {
				tmpl, want := page, label
				if ja {
					tmpl, want = japanesePage, japanese[label]
				}
				var out bytes.Buffer
				if err := tmpl.ExecuteTemplate(&out, name, ui); err != nil {
					t.Fatal(err)
				}
				body := out.String()
				if want == "" || !strings.Contains(body, want) || !strings.Contains(body, opt.Name) {
					t.Errorf("%s ja=%t missing %q or %q", name, ja, want, opt.Name)
				}
				if name == "album" {
					for _, marker := range []string{`class="photo-actions"`, "data-save-item", "data-video"} {
						if strings.Contains(body, marker) != al.OriginalsAvailable() {
							t.Errorf("%s inconsistent availability of %s", opt.Name, marker)
						}
					}
					if strings.Contains(body, `<span class="preview-only">`+want+`</span>`) == al.OriginalsAvailable() {
						t.Errorf("%s incorrect viewer preview label", opt.Name)
					}
				}
			}
		}
	}
}

func TestLinkGroups(t *testing.T) {
	ui := screen{Links: []sharingLink{
		{metadata: metadata{SK: "H-first", Expires: selectionLifetime + 100}},
		{metadata: metadata{SK: "H-album.old"}, Code: "0123456789abcdef"},
		{metadata: metadata{SK: "H-album.new"}, CreatedAt: 200},
		{metadata: metadata{SK: "H-last", Expires: selectionLifetime + 300}},
	}}
	groups := ui.LinkGroups()
	if len(groups) != 2 || groups[0].Links[0].SK != "H-album.new" || groups[1].Links[0].SK != "H-last" || ui.Links[0].SK != "H-first" {
		t.Fatal("expected newest first per group without reordering the cursor", groups)
	}
	legacy := groups[0].Links[1]
	if !legacy.Created().IsZero() || legacy.Suffix() != "abcdef" || groups[1].Links[1].Created().Unix() != 100 {
		t.Fatal("incorrect legacy creation details")
	}
}

func TestLinkPaginationSkipsExpiredSelections(t *testing.T) {
	var ui screen
	const cutoff = 100
	expired := make([]sharingLink, 48)
	for i := range expired {
		expired[i].Expires = cutoff
	}
	ui.appendLiveLinks(expired, cutoff)
	if len(ui.Links) != 0 || ui.Next != "" {
		t.Fatal("expired selections occupied the first page")
	}
	active := make([]sharingLink, 48)
	for i := range active {
		active[i].SK = fmt.Sprintf("H-%02d", i)
		active[i].Expires = cutoff + 1
	}
	ui.appendLiveLinks(active, cutoff)
	ui.appendLiveLinks(expired, cutoff)
	if len(ui.Links) != 48 || ui.Next != "" {
		t.Fatal("expired selections created a phantom page")
	}
	ui.appendLiveLinks([]sharingLink{{metadata: metadata{SK: "H-album.full"}}}, cutoff)
	if len(ui.Links) != 48 || ui.Next != "H-47" {
		t.Fatal("expected a cursor at the last visible selection")
	}
}

func TestEmptyGalleryActions(t *testing.T) {
	for _, tc := range []struct {
		name         string
		ui           screen
		want, absent string
	}{
		{"album-grid", screen{Edit: true}, "data-open-create", "data-clear-search"},
		{"album-grid", screen{AlbumQuery: "winter", Edit: true}, "data-clear-search", "data-open-create"},
		{"album-grid", screen{}, "No albums here yet.", "data-open-create"},
		{"media-grid", screen{Album: album{task: task{State: stateHot}}, Edit: true}, "data-open-upload", "Clear filters"},
		{"media-grid", screen{Album: album{task: task{State: stateGlacier}}, Edit: true}, "No photos or videos", "data-open-upload"},
		{"media-grid", screen{Album: album{task: task{State: stateHot}}, Edit: true, Filter: mediaFilter{Kind: "video"}}, "Clear filters", "data-open-upload"},
	} {
		var out bytes.Buffer
		if err := page.ExecuteTemplate(&out, tc.name, tc.ui); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), tc.absent) {
			t.Errorf("%s expected %q without %q: %s", tc.name, tc.want, tc.absent, out.String())
		}
	}
}

func TestAlbumCardCounts(t *testing.T) {
	for _, tc := range []struct {
		photos, videos     int64
		lang, want, absent string
	}{
		{0, 0, "ja", "0件", "role=\"img\""},
		{0, 0, "en", "0 items", "role=\"img\""},
		{1250, 0, "ja", `aria-label="写真 1,250"`, "icon-video"},
		{0, 3, "en", `aria-label="Videos 3"`, "icon-cover"},
		{42, 7, "ja", `aria-label="動画 7"`, "0件"},
	} {
		ui := screen{Albums: []album{{task: task{State: stateGlacier}, Name: "Summer", CaptureDates: &captureDates{
			CountsReady: true, Photos: tc.photos, Videos: tc.videos,
		}}}}
		var out bytes.Buffer
		if err := localizedTemplate(tc.lang).ExecuteTemplate(&out, "album-grid", ui); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), tc.absent) {
			t.Errorf("expected %q without %q in %s", tc.want, tc.absent, out.String())
		}
	}
}
