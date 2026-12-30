package library

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestAlbumOrder(t *testing.T) {
	var rows []album
	for i, name := range []string{"Beta", "Alpha", "Summer", "April", "Hidden"} {
		rows = append(rows, album{task: task{metadata: metadata{SK: fmt.Sprintf("A-%d", i)}, State: stateHot}, Name: name, UpdatedAt: []int64{0, 0, 10, 20, 30}[i]})
	}
	rows[4].State = stateAlbumTrash
	for order, want := range map[string][]string{
		"updated":   {"April", "Summer", "Alpha", "Beta"},
		"oldest":    {"Summer", "April", "Alpha", "Beta"},
		"name":      {"Alpha", "April", "Beta", "Summer"},
		"name-desc": {"Summer", "Beta", "April", "Alpha"},
	} {
		ui := screen{Sort: order, Albums: slices.Clone(rows)}
		ui.sortAndPageAlbums("")
		var names []string
		for _, al := range ui.Albums {
			names = append(names, al.Name)
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s: %v", order, names)
		}
	}
}

func TestAlbumOrderAcrossPages(t *testing.T) {
	var rows []album
	for i := range 100 {
		day := fmt.Sprintf("%04d-01-01", 2000+i/2)
		rows = append(rows, album{
			task: task{metadata: metadata{SK: fmt.Sprintf("A-%03d", i)}, State: stateHot},
			Name: "Same", UpdatedAt: int64(i/2 + 1), CaptureDates: &captureDates{First: day, Last: day},
		})
	}
	for _, order := range []string{"updated", "captured", "captured-asc"} {
		seen := map[string]bool{}
		var after string
		for _, count := range []int{48, 48, 4} {
			ui := screen{Sort: order, Albums: slices.Clone(rows)}
			ui.sortAndPageAlbums(after)
			if len(ui.Albums) != count {
				t.Fatalf("page size %d", len(ui.Albums))
			}
			for _, al := range ui.Albums {
				want := 50 - len(seen)/2
				if order == "captured-asc" {
					want = len(seen)/2 + 1
				}
				if seen[al.SK] || int(al.UpdatedAt) != want {
					t.Fatal(order, al)
				}
				seen[al.SK] = true
			}
			after = ui.Next
		}
		if after != "" {
			t.Fatal("unexpected next page")
		}
	}
}

func TestCaptureDates(t *testing.T) {
	var dates captureDates
	for _, m := range []mediaItem{
		{task: task{State: stateTrash}, Captured: "2019-01-01 00:00:00"},
		{task: task{State: stateUploading}, Kind: "video"},
		{task: task{State: stateFailed}, Captured: "2030-01-01 00:00:00"},
		{task: task{State: stateReady}, Kind: "video", Captured: "2022-12-31 15:00:00", CapturedOverride: "2024-01-04T00:01:00+09:00"},
		{task: task{State: stateReady, metadata: metadata{SK: "M-1704067200000-x"}}},
		{task: task{State: stateReady}},
	} {
		dates.add(m)
	}
	if dates.Photos != 2 || dates.Videos != 1 || dates.First != "2024-01-01" || dates.Last != "2024-01-04" {
		t.Fatal(dates)
	}
	for _, tc := range []struct{ last, en, ja string }{
		{"2024-01-01", "Jan 1, 2024", "2024年1月1日"},
		{"2024-01-04", "Jan 1–4, 2024", "2024年1月1日〜4日"},
		{"2024-02-05", "Jan 1 – Feb 5, 2024", "2024年1月1日〜2月5日"},
		{"2025-02-05", "Jan 1, 2024 – Feb 5, 2025", "2024年1月1日〜2025年2月5日"},
	} {
		dates.Last = tc.last
		if dates.Label("en") != tc.en || dates.Label("ja") != tc.ja {
			t.Error(dates.Label("en"), dates.Label("ja"))
		}
	}
}

func TestAlbumCaptureOrder(t *testing.T) {
	rows := []album{
		{Name: "Empty", CaptureDates: &captureDates{}},
		{Name: "Span", CaptureDates: &captureDates{First: "2023-01-01", Last: "2026-01-01"}},
		{Name: "Beta", CaptureDates: &captureDates{First: "2024-01-01", Last: "2024-01-01"}},
		{Name: "Alpha", CaptureDates: &captureDates{First: "2024-01-01", Last: "2024-01-01"}},
		{Name: "Winter", CaptureDates: &captureDates{First: "2025-01-01", Last: "2025-01-01"}},
	}
	for order, want := range map[string][]string{
		"captured":     {"Span", "Winter", "Alpha", "Beta", "Empty"},
		"captured-asc": {"Span", "Alpha", "Beta", "Winter", "Empty"},
	} {
		ui := screen{Sort: order, Albums: slices.Clone(rows)}
		ui.sortAndPageAlbums("")
		for i, name := range want {
			if ui.Albums[i].Name != name {
				t.Errorf("%s[%d] = %s", order, i, ui.Albums[i].Name)
			}
		}
	}
}

func TestRememberAlbumSort(t *testing.T) {
	for _, prefix := range []string{"", "/photos"} {
		a := app{prefix: prefix}
		load := func(scope, query string, cookie *http.Cookie, want string) []*http.Cookie {
			t.Helper()
			r := httptest.NewRequest("GET", prefix+"/?space=S-home"+query, nil)
			if cookie != nil {
				r.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			ui := screen{BrowseKey: scope, Path: "/?space=S-home"}
			ui.applyAlbumSort(&a, w, r)
			if ui.Sort != want {
				t.Fatalf("scope %q query %q: got %q, want %q", scope, query, ui.Sort, want)
			}
			if want != "captured" && ui.Path != "/?space=S-home&sort="+want {
				t.Fatalf("sort missing from pagination path: %s", ui.Path)
			}
			return w.Result().Cookies()
		}
		load("one", "", nil, "captured")
		got := load("one", "&sort=name-desc", nil, "name-desc")
		if len(got) != 1 || got[0].Path != prefix+"/" || got[0].MaxAge <= 0 || !got[0].Secure || !got[0].HttpOnly {
			t.Fatalf("unexpected sort cookies: %v", got)
		}
		cookie := got[0]
		load("one", "", cookie, "name-desc")
		load("two", "", cookie, "captured")
		load("one", "&sort=updated", cookie, "updated")
		load("one", "&sort=captured", cookie, "captured")
		if len(load("one", "&sort=unknown", cookie, "captured")) != 0 {
			t.Fatal("invalid sort overwrote preference")
		}
		cookie.Value = "invalid"
		load("one", "", cookie, "captured")
	}
}

func TestAlbumNameFilter(t *testing.T) {
	ui := screen{Sort: "name", Path: "/?space=S-home", Edit: true, AlbumQuery: "旅行 & fAM"}
	for i := range 60 {
		ui.Albums = append(ui.Albums, album{task: task{State: stateHot}, Name: fmt.Sprintf("Birthday %d", i)})
	}
	for i := range 49 {
		ui.Albums = append(ui.Albums, album{task: task{metadata: metadata{SK: fmt.Sprintf("A-%02d", i)}, State: stateHot}, Name: fmt.Sprintf("夏旅行 & Family %02d", i)})
	}
	ui.Albums[0].Pinned = true // A pin must still match the search.
	ui.Albums = append(ui.Albums, album{task: task{State: stateAlbumTrash}, Name: "旅行 & Family", Pinned: true})
	ui.filterAlbums()
	if len(ui.Albums) != 49 {
		t.Fatal(len(ui.Albums))
	}
	ui.Albums[46].Pinned = true
	ui.Albums[48].Pinned = true
	first := ui
	first.sortAndPageAlbums("")
	if first.Next != "A-45" || len(first.Albums) != 48 {
		t.Fatal(first.Next, len(first.Albums))
	}
	if first.Albums[0].SK != "A-46" || first.Albums[1].SK != "A-48" || first.Albums[2].SK != "A-00" {
		t.Fatal("matching pins should come first in name order")
	}
	ui.sortAndPageAlbums(first.Next)
	if len(ui.Albums) != 1 || ui.Albums[0].SK != "A-47" || ui.Next != "" {
		t.Fatal(ui.Albums)
	}
}

func TestAlbumTrashPagination(t *testing.T) {
	rows := []album{
		{task: task{State: stateHot}}, {task: task{State: stateGlacier}},
		{task: task{State: stateDeleting}}, {task: task{State: stateDeleted}},
		{task: task{State: stateDeleteFailed, metadata: metadata{SK: "A-failed"}}},
	}
	for i := 1; i <= 49; i++ {
		rows = append(rows, album{task: task{metadata: metadata{SK: fmt.Sprintf("A-%02d", i)}, State: stateAlbumTrash}, UpdatedAt: int64(i), Pinned: i == 1})
	}
	for _, tc := range []struct {
		trash, edit       bool
		after             string
		count             int
		first, last, next string
	}{
		{true, true, "", 48, "A-49", "A-02", "A-02"},
		{true, true, "A-02", 2, "A-01", "A-failed", ""},
		{true, false, "", 0, "", "", ""},
		{false, true, "", 2, "", "", ""},
	} {
		ui := screen{Albums: slices.Clone(rows), Trash: tc.trash, Edit: tc.edit}
		ui.sortAndPageAlbums(tc.after)
		if len(ui.Albums) != tc.count || ui.Next != tc.next || tc.count > 0 && (ui.Albums[0].SK != tc.first || ui.Albums[tc.count-1].SK != tc.last) {
			t.Errorf("trash=%t edit=%t after=%q: got %d albums, next %q", tc.trash, tc.edit, tc.after, len(ui.Albums), ui.Next)
		}
	}
}
