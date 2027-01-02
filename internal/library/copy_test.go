package library

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/storage"
)

func TestCopyScope(t *testing.T) {
	ui := screen{Space: membership{Role: roleEditor}, Album: album{task: task{State: stateHot}}}
	if !ui.CanCopy() {
		t.Fatal("editor")
	}
	ui.Selection = "subset"
	if ui.CanCopy() {
		t.Fatal("shared selection")
	}
	ui.Selection = ""
	ui.Album.State = stateGlacier
	ui.Album.ArchiveClass = storage.ClassDeepArchive
	if ui.CanCopy() {
		t.Fatal("offline")
	}
	ui.Album.ArchiveClass = storage.ClassInstant
	if !ui.CanCopy() {
		t.Fatal("instant")
	}
	ui.Space.Role = roleViewer
	if ui.CanCopy() {
		t.Fatal("viewer")
	}
}

func testCopy(t *testing.T, a *app, src mediaItem) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	uid, token, dest := "U-"+id(), id(), "S-"+id()
	member := func(sp string) membership {
		return membership{metadata: metadata{PK: uid, SK: sp}, Space: sp, User: uid, Name: "Destination", Role: roleEditor}
	}
	check(a.save(ctx, session{metadata: metadata{PK: "session", SK: digest(token)}, User: uid}, member(src.Space), member(dest), spaceUsage{metadata: metadata{PK: dest, SK: "usage"}}))
	request := func(body string, status int, result any) {
		t.Helper()
		r := httptest.NewRequest("POST", "/?space="+src.Space+"&album="+src.PK, strings.NewReader(body))
		r.Header.Set("Origin", a.origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "__Host-session", Value: token})
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %.200s", body, w.Code, w.Body.String())
		}
		if result != nil {
			check(json.Unmarshal(w.Body.Bytes(), result))
		}
	}
	var choices []copyChoice
	request("action=copy-choices", 200, &choices)
	if len(choices) != 1 || choices[0].ID != dest {
		t.Fatal(choices)
	}
	request("action=copy-choices&destination="+src.Space, 400, nil)
	var preview struct{ Items []copyCandidate }
	previewBody := "action=copy-preview&destination=" + dest
	request(previewBody+"&item="+src.SK, 400, nil)
	request(previewBody, 200, &preview)
	if len(preview.Items) != 1 || preview.Items[0].Duplicate || preview.Items[0].Bytes != src.Size+src.PreviewBytes {
		t.Fatal(preview)
	}
	body := "action=copy-items&destination=" + dest + "&item=" + src.SK
	request(body+"&target="+src.PK, 404, nil)
	var result struct{ Target, URL string }
	request(body+"&name=Trip", 200, &result)
	if result.URL != "/?space="+dest+"&album="+result.Target {
		t.Fatal(result)
	}
	request("action=copy-choices&destination="+dest, 200, &choices)
	if len(choices) != 1 || choices[0].Name != "Trip" {
		t.Fatal(choices)
	}
	run := func() mediaItem {
		t.Helper()
		rows, _, err := list[mediaItem](ctx, a, result.Target, "M-", "")
		check(err)
		for _, row := range rows {
			if row.State != stateUploading {
				continue
			}
			for range 2 {
				check(runTask(ctx, a, row.PK, row.SK, false, a.mediaStep))
			}
			m, err := get[mediaItem](ctx, a, row.PK, row.SK)
			check(err)
			if m.CopyFrom != nil {
				t.Fatal("source reference retained")
			}
			return m
		}
		t.Fatal("missing copy")
		return mediaItem{}
	}
	copied := run()
	if copied.State != stateReady || copied.SK == src.SK || copied.Space != dest || copied.User != uid || copied.SHA256 != src.SHA256 || copied.Captured != src.Captured || copied.CapturedOverride != src.CapturedOverride || !reflect.DeepEqual(copied.Details, src.Details) {
		t.Fatal(copied)
	}
	read := func(key string) []byte {
		r, err := a.objects.Get(ctx, key)
		check(err)
		defer r.Close()
		data, err := io.ReadAll(r)
		check(err)
		return data
	}
	for i, k := range src.objectKeys() {
		if !bytes.Equal(read(k), read(copied.objectKeys()[i])) {
			t.Fatal(k)
		}
	}
	request(previewBody, 200, &preview)
	if !preview.Items[0].Duplicate {
		t.Fatal(preview)
	}
	body += "&target=" + result.Target
	request(body, 200, nil)
	if m := run(); m.State != stateDuplicate || m.Accounted {
		t.Fatal(m)
	}
	usage, err := get[spaceUsage](ctx, a, dest, "usage")
	check(err)
	if usage.Total() != src.Size+src.PreviewBytes || usage.Photos != 1 {
		t.Fatal(usage)
	}
	copied.State = stateTrash
	check(a.save(ctx, copied))
	request(previewBody, 200, &preview)
	if preview.Items[0].Duplicate {
		t.Fatal("trash suppressed copy")
	}
	request(body, 200, nil)
	access, err := get[membership](ctx, a, uid, dest)
	check(err)
	access.Role = roleViewer
	check(a.save(ctx, access))
	request(body, 403, nil)
	if m := run(); m.State != stateFailed || m.Accounted {
		t.Fatal(m)
	}
}
