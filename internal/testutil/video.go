package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Video uses a real encoder so tests can exercise seekable MP4 and WebM files.
func Video(t testing.TB, format string) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is not installed")
	}
	codec := "mpeg4"
	if format == "webm" {
		codec = "libvpx"
	}
	path := filepath.Join(t.TempDir(), "sample."+format)
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:size=640x360:rate=5:duration=2", "-threads", "1", "-c:v", codec, path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
