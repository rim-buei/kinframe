package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"
)

type uploadRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (w *uploadRecorder) SetReadDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

func TestUploadReadDeadline(t *testing.T) {
	s := albumServer(t)
	for _, path := range []string{"/albums/b/upload", "/api/v1/albums/b/media", "/albums/b/delete"} {
		w := &uploadRecorder{ResponseRecorder: httptest.NewRecorder()}
		s.http.Handler.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		if path == "/albums/b/delete" {
			if len(w.deadlines) != 0 {
				t.Fatal("unexpected upload deadline for delete")
			}
			continue
		}
		if len(w.deadlines) != 2 || time.Until(w.deadlines[0]) < 29*time.Minute || !w.deadlines[1].IsZero() {
			t.Fatalf("%s: deadlines %v", path, w.deadlines)
		}
	}
}
