package httpapi

import (
	"archive/zip"
	"bytes"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestDownloadSelection(t *testing.T) {
	s := albumServer(t)
	photo := testutil.JPEG(t)
	var ids []string
	for range 2 {
		item, err := s.library.Media.UploadMedia(t.Context(), media.UploadOptions{AlbumID: "b", UploadedByAccountID: "u", Filename: "photo.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(photo)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, item.ID)
	}
	if _, err := s.db.Exec("UPDATE memberships SET role='viewer'"); err != nil {
		t.Fatal(err)
	}
	page := albumRequest(s, "GET", "/albums/b", "u").Body.String()
	if !strings.Contains(page, "Download ZIP") || strings.Contains(page, "Delete selected") {
		t.Fatal("viewer controls")
	}
	const path = "/albums/b/download"
	for _, tc := range []struct {
		ids  []string
		want int
	}{{nil, 400}, {[]string{ids[0], "p"}, 404}, {[]string{ids[1], ids[1]}, 404}} {
		w := albumForm(t, s, path, url.Values{"media": tc.ids})
		if w.Code != tc.want || w.Header().Get("Content-Disposition") != "" {
			t.Fatal(w.Code, w.Header())
		}
	}
	w := albumForm(t, s, path, url.Values{"media": ids})
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 2 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatal(w.Code, err)
	}
	if z.File[0].Name == z.File[1].Name {
		t.Fatal("duplicate names")
	}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(r)
		r.Close()
		if err != nil || !bytes.Equal(raw, photo) || !strings.HasSuffix(f.Name, "-photo.jpg") {
			t.Fatal(f.Name, err)
		}
	}
	if _, err = s.db.Exec("UPDATE albums SET archive_state='glacier'"); err != nil {
		t.Fatal(err)
	}
	if w = albumForm(t, s, path, url.Values{"media": ids}); w.Code != 409 {
		t.Fatal(w.Code)
	}
}
