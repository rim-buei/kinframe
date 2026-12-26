package library

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func testLargeSelection(t *testing.T, a *app, request func(string, string, string, int, ...*http.Cookie) *httptest.ResponseRecorder) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	space := request("/", "action=space&name=Large", "owner", 303).Header().Get("Location")
	create := func(name string) (string, string) {
		path := request(space, "action=album&name="+name, "owner", 303).Header().Get("Location")
		u, err := url.Parse(path)
		check(err)
		return path, u.Query().Get("album")
	}
	path, al := create("Source")
	dest, target := create("Destination")
	data := url.Values{}
	var rows []item
	for i := range 200 {
		sk := fmt.Sprintf("M-%013d-%s", 1704067200000+1000*i, id())
		data.Add("item", sk)
		data.Add("rev", "1")
		rows = append(rows, mediaItem{task: task{metadata: metadata{PK: al, SK: sk}, State: stateReady, Space: strings.TrimPrefix(space, "/?space=")}, Kind: "photo", Size: 10})
		if len(rows) == 100 {
			check(a.save(ctx, rows...))
			rows = nil
		}
	}
	ids := data["item"]
	request(path, "action=trash&"+data.Encode()+"&item=M-extra", "owner", 400)
	link := request(path, "action=share-selection&"+data.Encode(), "owner", 303).Header().Get("Location")
	if got := strings.Count(request(strings.TrimSuffix(link, "#share"), "", "owner", 200).Body.String(), `class="media-item"`); got != 200 {
		t.Fatalf("shared %d", got)
	}
	request(path, "action=zip&"+data.Encode(), "owner", 303)
	batch := func(path, action string, want int, code int) {
		t.Helper()
		out := request(path, "batch=1&action="+action+"&"+data.Encode(), "owner", code)
		if got := out.Header().Get("X-Selection-Completed"); got != fmt.Sprint(want) {
			t.Fatalf("%s completed %q, want %d", action, got, want)
		}
	}
	batch(path, "edit-date&mode=shift&dateTime=2025-01-01+00:00:00", 200, 204)
	m, err := get[mediaItem](ctx, a, al, ids[199])
	check(err)
	if m.DateInput() != "2025-01-01 00:03:19" {
		t.Fatal(m.DateInput())
	}
	// Force the second destination transaction to fail without touching the first.
	collision := mediaItem{task: task{metadata: metadata{PK: target, SK: ids[48]}, State: stateReady}}
	check(a.save(ctx, collision))
	batch(path, "move&target="+target, 48, 409)
	collision.Rev = 1
	collision.remove = true
	check(a.save(ctx, collision))
	data = url.Values{"item": ids[48:]}
	batch(path, "move&target="+target, 152, 204)
	data["item"] = ids
	batch(dest, "trash", 200, 204)
	for _, i := range []int{0, 47, 48, 98, 199} {
		m, err := get[mediaItem](ctx, a, target, ids[i])
		check(err)
		if m.State != stateTrash || m.Album != target {
			t.Fatal(m)
		}
	}
}
