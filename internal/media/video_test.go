package media

import (
	"bytes"
	"image/jpeg"
	"os"
	"os/exec"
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

func TestVideoTimestamp(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires FFmpeg")
	}
	path := t.TempDir() + "/camera.mov"
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:size=64x64:duration=1", "-c:v", "mpeg4", "-metadata", "creation_time=2025-05-01T16:30:00Z", "-metadata", "com.apple.quicktime.creationdate=2025-05-02T01:30:00+0900", "-metadata", "com.apple.quicktime.make=Apple", "-metadata", "com.apple.quicktime.model=iPhone 16", "-movflags", "use_metadata_tags", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var info Details
	got, err := videoInfo(t.Context(), f, &info)
	if info.Camera != "Apple iPhone 16" || info.Width != 64 || info.Height != 64 || info.Seconds != 1 {
		t.Fatal(info)
	}
	if err != nil || got != "2025-05-02T01:30:00+09:00" {
		t.Fatal(got, err)
	}
}

func TestVideoDateFallback(t *testing.T) {
	if got := videoDate(map[string]string{"creation_time": "2025-05-01T16:30:00.000Z"}, ""); got != "2025-05-01T16:30:00Z" {
		t.Fatal(got)
	}
	if got := videoDate(nil, "bad"); got != "" {
		t.Fatal(got)
	}
}
