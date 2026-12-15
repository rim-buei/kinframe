package httpapi

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestVideoRangesAndArchive(t *testing.T) {
	s := albumServer(t)
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	raw := testutil.Video(t, "webm")
	item, err := s.library.Media.UploadMedia(ctx, media.UploadOptions{AlbumID: "b", UploadedByAccountID: "u", Filename: "clip.webm", ContentType: "video/webm", Body: bytes.NewReader(raw)})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/media/" + item.ID + "/file?kind="
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, "GET", base+"original", nil)
		r.Header.Set("Range", "bytes=10-29")
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		return w
	}
	if _, err := s.db.Exec("UPDATE memberships SET role='viewer'"); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != 206 || w.Header().Get("Accept-Ranges") != "bytes" || !bytes.Equal(w.Body.Bytes(), raw[10:30]) {
		t.Fatal(w.Code, w.Header())
	}
	if w := albumRequest(s, "GET", "/albums/b", "u"); !strings.Contains(w.Body.String(), "data-video") {
		t.Fatal("missing player link")
	}
	compatible := "/api/v1/media/" + item.ID + "/compatible"
	if w := albumRequest(s, "POST", compatible, "u"); w.Code != 200 || w.Header().Get("Content-Type") != "video/mp4" || !bytes.Contains(w.Body.Bytes(), []byte("avc1")) {
		t.Fatal(w.Code, w.Body.Len())
	}
	if _, err := s.db.Exec("UPDATE albums SET archive_state='glacier'"); err != nil {
		t.Fatal(err)
	}
	if w := albumRequest(s, "POST", compatible, "u"); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w := request(); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "GET", "/albums/b", "u"); strings.Contains(w.Body.String(), "data-video") || !strings.Contains(w.Body.String(), base+"thumb") {
		t.Fatal("wrong archived controls")
	}
	for _, kind := range []string{"preview", "thumb"} {
		if w := albumRequest(s, "GET", base+kind, "u"); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatal(kind, w.Code)
		}
	}
}
