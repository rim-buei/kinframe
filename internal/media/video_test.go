package media

import (
	"bytes"
	"image/jpeg"
	"os"
	"testing"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestVideoDerivatives(t *testing.T) {
	for _, format := range []string{"mp4", "webm"} {
		th, preview, _ := processFixture(t, testutil.Video(t, format), KindVideo, "video/"+format)
		for width, d := range map[int]Derivative{320: th, 640: preview} {
			img, err := jpeg.Decode(bytes.NewReader(d.JPEG))
			if err != nil {
				t.Fatal(err)
			}
			red, green, blue, _ := img.At(10, 10).RGBA()
			if img.Bounds().Dx() != width || img.Bounds().Dy() != width*9/16 || red < 50000 || green > 5000 || blue > 5000 {
				t.Fatal(img.Bounds(), red, green, blue)
			}
		}
	}
}
func processFixture(t *testing.T, raw []byte, kind Kind, ct string) (Derivative, Derivative, string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "input")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.Write(raw); err != nil {
		t.Fatal(err)
	}
	th, pr, mime, _, err := ProcessFile(t.Context(), f, int64(len(raw)), kind, ct)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(f.Name())
	if err != nil || !bytes.Equal(raw, saved) {
		t.Fatal("original changed")
	}
	return th, pr, mime
}
