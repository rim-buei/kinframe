package media

import (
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
	_, preview, mime := processFixture(t, raw, KindPhoto, "application/octet-stream")
	if mime != "image/heic" || preview.Width != 64 || preview.Height != 48 {
		t.Fatal(mime, preview.Width, preview.Height)
	}
}
