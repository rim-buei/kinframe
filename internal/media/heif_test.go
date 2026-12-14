package media

import (
	"bytes"
	"io"
	"os/exec"
	"testing"
)

func TestHEIFUpload(t *testing.T) {
	if _, err := exec.LookPath("magick"); err != nil {
		t.Skip("ImageMagick not installed")
	}
	raw, err := exec.Command("magick", "-size", "64x48", "xc:blue", "heic:-").Output()
	if err != nil {
		t.Skip("no HEIC encoder")
	}
	st, sp, user := setupMedia(t)
	a, err := st.CreateAlbum(t.Context(), sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"test.HEIC", "test.heif"} {
		item, err := st.UploadMedia(t.Context(), UploadOptions{AlbumID: a.ID, UploadedByAccountID: user, Filename: name, ContentType: "application/octet-stream", Body: bytes.NewReader(raw)})
		if err != nil {
			t.Fatal(err)
		}
		if item.Kind != KindPhoto || item.Width == nil || *item.Width != 64 || *item.Height != 48 || item.ContentType != "image/heic" {
			t.Fatal(item)
		}
		r, _, err := st.OpenObject(t.Context(), item, "original")
		if err != nil {
			t.Fatal(err)
		}
		saved, err := io.ReadAll(r)
		r.Close()
		if err != nil || !bytes.Equal(saved, raw) {
			t.Fatal("changed HEIC original", err)
		}
		checkDerivativeDigests(t, st, item)
	}
}
