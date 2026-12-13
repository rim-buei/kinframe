package httpapi

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestDatabaseErrorStaysInLogs(t *testing.T) {
	s := albumServer(t)
	var logs bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&logs, nil))
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/albums/a", "/spaces/family", "/invite/private-token"} {
		w := albumRequest(s, "GET", path, "u")
		if w.Code != 500 || !strings.Contains(w.Body.String(), "internal error") || strings.Contains(w.Body.String(), "database") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if !strings.Contains(logs.String(), "database is closed") || strings.Contains(logs.String(), "private-token") {
		t.Fatal(logs.String())
	}
}
