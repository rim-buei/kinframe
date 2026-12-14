package media

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/rim-buei/kinframe/internal/validation"
)

const videoFormats = "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mpeg,mpegts,flv,ogg,asf"
const videoSuffix = ".frame.jpg"

func videoKey(key string) string { return strings.TrimSuffix(key, ".jpg") + videoSuffix }

// FFmpeg needs a seekable input for MP4 files with metadata at the end.
// Give it only a private file descriptor, never a user-supplied path or URL.
func (s *Store) videoDerivatives(ctx context.Context, raw []byte) (Derivative, Derivative, error) {
	input, err := os.CreateTemp("", "kinframe-video-*")
	if err != nil {
		return Derivative{}, Derivative{}, err
	}
	defer input.Close()
	if err = os.Remove(input.Name()); err != nil {
		return Derivative{}, Derivative{}, err
	}
	if _, err = input.Write(raw); err != nil {
		return Derivative{}, Derivative{}, err
	}
	return s.videoFileDerivatives(ctx, input)
}
func (s *Store) videoFileDerivatives(ctx context.Context, input *os.File) (Derivative, Derivative, error) {
	select {
	case s.decodeSlot <- struct{}{}:
		defer func() { <-s.decodeSlot }()
	case <-ctx.Done():
		return Derivative{}, Derivative{}, ctx.Err()
	}
	if _, err := input.Seek(0, 0); err != nil {
		return Derivative{}, Derivative{}, err
	}

	timeout, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, "ffmpeg", "-nostdin", "-loglevel", "error",
		"-threads", "1", "-filter_threads", "1", "-max_pixels", "33554432",
		"-format_whitelist", videoFormats,
		"-protocol_whitelist", "fd", "-i", "fd:", "-map", "0:V:0", "-frames:v", "1",
		"-vf", "scale='min(1280,iw)':'min(1280,ih)':force_original_aspect_ratio=decrease",
		"-c:v", "mjpeg", "-threads", "1", "-f", "image2pipe", "pipe:1")
	cmd.Stdin = input
	cmd.Env = []string{"LANG=C"}
	frame, err := cmd.Output()
	if ctx.Err() != nil {
		return Derivative{}, Derivative{}, ctx.Err()
	}
	if timeout.Err() != nil {
		return Derivative{}, Derivative{}, validation.Error("video preview timed out")
	}
	if errors.Is(err, exec.ErrNotFound) {
		return Derivative{}, Derivative{}, validation.Error("video uploads require FFmpeg on the server")
	}
	if err != nil || len(frame) == 0 {
		return Derivative{}, Derivative{}, validation.Error("cannot extract a frame from this video")
	}
	_, _, thumb, preview, err := BuildImageDerivatives(frame)
	return thumb, preview, err
}
