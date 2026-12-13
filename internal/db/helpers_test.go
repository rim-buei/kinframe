package db

import (
	"testing"
	"time"
)

func TestTimestamp(t *testing.T) {
	var stamp time.Time
	for _, raw := range []string{"2026-12-13 01:02:03", "2026-12-13T01:02:03Z"} {
		if err := Time(&stamp).Scan(raw); err != nil || stamp.Format(time.DateTime) != "2026-12-13 01:02:03" {
			t.Fatal(stamp, err)
		}
	}
	if Time(&stamp).Scan(nil) == nil || Time(&stamp).Scan("invalid") == nil {
		t.Fatal("invalid timestamp accepted")
	}
	optional := &stamp
	if err := OptionalTime(&optional).Scan(nil); err != nil || optional != nil {
		t.Fatal(optional, err)
	}
}
