package library

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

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
		one.add(m, "")
	}
	var ui screen
	one.page(&ui)
	if ui.MediaDays != nil || ui.Next == "" {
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
			tl.add(m, after)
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
			tl.add(m, "")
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
