package library

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTimelineFragment(t *testing.T) {
	a := &app{prefix: "/photos"}
	ui := screen{
		User: session{User: "U-member"}, Language: "ja", Edit: true, Manage: true,
		Album: album{task: task{metadata: metadata{SK: "A-home"}, State: stateHot}},
		Path:  "/?space=S-home&album=A-home",
	}
	var cursor string
	for batch, want := range []int{48, 48, 5} {
		var tl timeline
		for i := range 101 {
			m := mediaItem{Captured: "2025-06-20 12:00:00"}
			m.State, m.SK = stateReady, fmt.Sprintf("M-%04d", i)
			if i < 42 {
				m.Captured = "2025-06-19 12:00:00"
			}
			if i == 0 {
				m.State = stateFailed
			}
			if i == 52 {
				m.Kind = "video"
			}
			tl.add(m, m.timelineKey(), cursor)
		}
		b := ui
		b.TimelineOnly = batch > 0
		tl.page(&b)
		w := httptest.NewRecorder()
		if err := a.renderPage(w, b); err != nil {
			t.Fatal(err)
		}
		body := w.Body.String()
		if b.MediaOffset != batch*48 || b.MediaTotal != 100 || (batch < 2 && !strings.Contains(body, `class="media-day" data-total="59"`)) ||
			(batch > 0 && !strings.Contains(body, `class="media-day" data-total="41"`)) {
			t.Fatalf("batch %d: day totals must include unseen items and exclude failed uploads", batch)
		}
		if strings.Count(body, `data-key="`) != want || !strings.Contains(body, `data-after="`+b.Next+`"`) || (b.Next == "") != (batch == 2) {
			t.Fatal("unexpected batch size or cursor", batch)
		}
		if strings.Contains(body, `class="viewer"`) != (batch == 0) || strings.Contains(body, `rel="next"`) != (batch == 0) {
			t.Fatal("only the initial page should contain a viewer and navigation")
		}
		if !strings.Contains(body, `href="/photos/?space=S-home&amp;album=A-home&amp;file=`) {
			t.Fatal("lost deployment prefix", batch)
		}
		if strings.Contains(body, `class="icon-library"`) != (batch == 0) || !strings.Contains(body, `href="#icon-more"`) {
			t.Fatal("timeline batches must reuse the main page's icons", batch)
		}
		if batch == 1 && (!strings.Contains(body, `href="#icon-play"`) || strings.Count(body, `class="media-day"`) != 2 || !strings.Contains(body, "動画を保存")) {
			t.Fatal("missing day boundary or localized video action")
		}
		if batch == 2 && !strings.Contains(body, `class="removed" data-key="M-0000"`) {
			t.Fatal("missing failed upload")
		}
		cursor = b.Next
	}
}

func TestTimeline(t *testing.T) {
	var items []mediaItem
	for i := range 99 {
		m := mediaItem{Captured: "2025-05-01 22:15:00"}
		m.State = stateReady
		m.SK = fmt.Sprintf("M-1704067200000-%03d", i)
		items = append(items, m)
	}
	var one timeline
	for _, m := range items {
		one.add(m, m.timelineKey(), "")
	}
	var ui screen
	one.page(&ui)
	if ui.MediaDays != nil || ui.MediaTotal != len(items) || ui.Next == "" {
		t.Fatal("single-day album")
	}
	items[0].Captured = "2025-05-02T01:30:00+09:00"
	items[0].Kind = "video"
	items[1].Captured = ""
	var after string
	seen := map[string]bool{}
	for page := range 3 {
		var tl timeline
		for _, m := range items {
			tl.add(m, m.timelineKey(), after)
		}
		var ui screen
		tl.page(&ui)
		if len(ui.Media) == 0 || ui.MediaDays[ui.Media[0].SK].IsZero() {
			t.Fatal("missing day header", page)
		}
		for _, m := range ui.Media {
			if seen[m.SK] || after != "" && m.timelineKey() >= after {
				t.Fatal("unstable order", m.SK)
			}
			seen[m.SK] = true
			after = m.timelineKey()
		}
		if page == 0 && ui.Media[0].SK != items[0].SK {
			t.Fatal("camera time lost")
		}
		if page == 2 && (ui.Next != "" || ui.MediaDays[items[1].SK].Format("2006-01-02") != "2024-01-01") {
			t.Fatal("upload fallback")
		}
		after = ui.Next
	}
	if len(seen) != len(items) {
		t.Fatal(len(seen))
	}
}

func TestTimelineHeadings(t *testing.T) {
	for _, multi := range []bool{false, true} {
		ui := screen{User: session{User: "U-member"}, Space: membership{metadata: metadata{SK: "S-home"}}, Album: album{task: task{metadata: metadata{SK: "A-home"}, State: stateHot}}}
		var tl timeline
		for i := range 3 {
			m := mediaItem{Captured: "2025-06-20 12:00:00"}
			m.State, m.SK = stateReady, fmt.Sprintf("M-%d", i)
			if i == 2 && multi {
				m.Captured = "2025-06-19 12:00:00"
			}
			tl.add(m, m.timelineKey(), "")
		}
		tl.page(&ui)
		var buf bytes.Buffer
		if err := japanesePage.Execute(&buf, ui); err != nil {
			t.Fatal(err)
		}
		want := 0
		if multi {
			want = 2
		}
		if strings.Count(buf.String(), `class="media-day"`) != want || strings.Contains(buf.String(), "0001年") {
			t.Fatal("wrong day grouping", multi)
		}
	}
}
