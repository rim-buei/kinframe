package library

import "testing"

func TestAdjustDates(t *testing.T) {
	rows := []mediaItem{{Captured: "2024-03-01T00:01:05+09:00", Kind: "video"}, {Captured: "2024-02-29 23:59:00"}}
	if err := adjustDates(rows, "shift", "2026-12-31 23:59:30"); err != nil {
		t.Fatal(err)
	}
	if rows[0].DisplayCapture() != "2027-01-01T00:01:35+09:00" || rows[1].DisplayCapture() != "2026-12-31 23:59:30" {
		t.Fatal(rows)
	}
	if err := adjustDates(rows, "shift", "2026-01-01 00:00:00"); err != nil || rows[0].DateInput() != "2026-01-01 00:02:05" {
		t.Fatal(err, rows)
	}
	if err := adjustDates(rows, "set", "2025-10-01 03:04:05"); err != nil || rows[0].DateInput() != rows[1].DateInput() {
		t.Fatal(err, rows)
	}
	if err := adjustDates(rows, "reset", ""); err != nil || rows[0].DisplayCapture() != "2024-03-01T00:01:05+09:00" || rows[1].DisplayCapture() != "2024-02-29 23:59:00" {
		t.Fatal(err, rows)
	}
	for _, value := range []string{"2025-02-29 12:00:00", "9999-12-31 23:59:59", "2026-10-01 00:00:00.2", ""} {
		if adjustDates(rows, "shift", value) != invalid {
			t.Fatal(value)
		}
	}
}

func TestDateOverrideFallback(t *testing.T) {
	rows := make([]mediaItem, 1)
	rows[0].SK = "M-1704067200000-test"
	key := rows[0].timelineKey()
	if err := adjustDates(rows, "set", "2023-12-01 12:00:01"); err != nil || rows[0].timelineKey() >= key || rows[0].DisplayCapture() != "2023-12-01T12:00:01Z" {
		t.Fatal(rows, err)
	}
	if err := adjustDates(rows, "reset", ""); err != nil || rows[0].timelineKey() != key || rows[0].Captured != "" {
		t.Fatal(rows, err)
	}
}
