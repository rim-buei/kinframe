package library

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMediaFilter(t *testing.T) {
	for _, query := range []string{"kind=other", "start=2025-02-29", "end=0000-01-01", "start=2026-05-01&end=2026-04-30"} {
		if _, err := parseMediaFilter(httptest.NewRequest("GET", "/?"+query, nil).URL.Query()); err != invalid {
			t.Errorf("accepted %s", query)
		}
	}
	photo := mediaItem{Captured: "2024-01-01T00:01:00+09:00"}
	video := mediaItem{Kind: "video", Captured: "2024-01-05 12:00:00", CapturedOverride: "2024-01-02 12:00:00"}
	fallback := mediaItem{task: task{metadata: metadata{SK: "M-1704067200000-test"}}}
	for _, tc := range []struct {
		query string
		want  [3]bool
	}{
		{"", [3]bool{true, true, true}},
		{"kind=video&start=2024-01-02&end=2024-01-02", [3]bool{false, true, false}},
		{"kind=photo&start=2024-01-01", [3]bool{true, false, true}},
		{"end=2024-01-01", [3]bool{true, false, true}},
		{"start=2024-01-02", [3]bool{false, true, false}},
		{"end=2023-12-31", [3]bool{}},
	} {
		f, err := parseMediaFilter(httptest.NewRequest("GET", "/?"+tc.query, nil).URL.Query())
		if err != nil || [3]bool{f.matches(photo), f.matches(video), f.matches(fallback)} != tc.want {
			t.Errorf("incorrect matches for %q", tc.query)
		}
	}
}

func TestMediaFilterPaging(t *testing.T) {
	ui := screen{User: session{User: "U-test"}, Album: album{task: task{metadata: metadata{SK: "A-trip"}, State: stateHot}}, Path: "/?space=S-home&album=A-trip", Filter: mediaFilter{Kind: "video", Start: "2025-01-01", End: "2025-02-01"}, Next: "cursor", Language: "ja"}
	w := httptest.NewRecorder()
	if err := (&app{prefix: "/photos"}).renderPage(w, ui); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`rel="next" href="/photos/?space=S-home&amp;album=A-trip&amp;end=2025-02-01&amp;kind=video&amp;start=2025-01-01&amp;after=cursor"`, `value="video" selected`, `href="/photos/?space=S-home&amp;album=A-trip">絞り込みを解除`} {
		if !strings.Contains(w.Body.String(), part) {
			t.Errorf("missing %s", part)
		}
	}
}
