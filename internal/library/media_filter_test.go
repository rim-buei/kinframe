package library

import (
	"html"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/media"
)

func TestMediaFilter(t *testing.T) {
	for _, query := range []string{"kind=other", "camera=other", "camera=model%3A++", "start=2025-02-29", "end=0000-01-01", "start=2026-05-01&end=2026-04-30"} {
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
	ui := screen{User: session{User: "U-test"}, Album: album{task: task{metadata: metadata{SK: "A-trip"}, State: stateHot}}, Path: "/?space=S-home&album=A-trip", Filter: mediaFilter{Kind: "video", Camera: "model:a + b", Start: "2025-01-01", End: "2025-02-01"}, Next: "cursor", Language: "ja"}
	ui.Cameras = []cameraOption{{Value: "model:a + b", Name: "A + B", Count: 3}, {Value: "unknown", Count: 1}}
	w := httptest.NewRecorder()
	if err := (&app{prefix: "/photos"}).renderPage(w, ui); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`rel="next" href="/photos/?space=S-home&album=A-trip&camera=model%3Aa+%2B+b&end=2025-02-01&kind=video&start=2025-01-01&after=cursor"`, `value="video" selected`, `value="model:a + b" selected`, `不明 (1)`, `href="/photos/?space=S-home&album=A-trip">絞り込みを解除`} {
		if !strings.Contains(html.UnescapeString(w.Body.String()), part) {
			t.Errorf("missing %s", part)
		}
	}
}

func TestCameraFilter(t *testing.T) {
	photo := mediaItem{task: task{State: stateReady}, Details: &media.Details{Camera: "  Apple   iPhone 15  "}}
	video := mediaItem{task: task{State: stateReady}, Kind: "video", Captured: "2025-04-02 12:00:00", Details: &media.Details{Camera: "APPLE iphone 15"}}
	counts := make(cameraCounts)
	counts.add(photo)
	counts.add(video)
	if len(counts.options("")) != 0 {
		t.Fatal("one camera should not need a picker")
	}
	unknown := mediaItem{task: task{State: stateReady}}
	counts.add(unknown)
	counts.add(mediaItem{Details: &media.Details{Camera: "Canon R5"}})
	options := counts.options("")
	if len(options) != 3 || options[0].Name != "Apple iPhone 15" || options[0].Count != 2 || options[1].Name != "Canon R5" || options[2].Value != "unknown" {
		t.Fatal(options)
	}
	f, err := parseMediaFilter(httptest.NewRequest("GET", "/?kind=video&camera=model%3AApple++iPhone+15&start=2025-04-02&end=2025-04-02", nil).URL.Query())
	if err != nil || !f.matches(video) || f.matches(photo) || f.matches(unknown) {
		t.Fatal("combined filters", f, err)
	}
	delete(counts, f.Camera)
	options = counts.options(f.Camera)
	if len(options) != 3 || options[2].Value != f.Camera || options[2].Count != 0 {
		t.Fatal("lost selected camera", options)
	}
	f = mediaFilter{Camera: "unknown"}
	if !f.matches(unknown) || f.matches(mediaItem{task: task{State: stateReady}, Details: &media.Details{Camera: "Unknown"}}) {
		t.Fatal("missing metadata must be distinct from a model name")
	}
}
