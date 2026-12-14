package media

import (
	"context"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/rim-buei/kinframe/internal/validation"
)

// CompatibleVideo creates a bounded, temporary browser copy. Never store it
// beside a warm thumbnail where it could outlive archive or deletion.
func (s *Store) CompatibleVideo(ctx context.Context, item MediaItem) ([]byte, error) {
	if item.Kind != KindVideo || item.DeletedAt != nil {
		return nil, ErrNotFound
	}
	if item.ByteSize > s.maxUploadBytes {
		return nil, ErrTooLarge
	}
	select {
	case s.decodeSlot <- struct{}{}:
		defer func() { <-s.decodeSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return nil, validation.Error("Media processing is busy. Try again shortly.")
	}
	source, _, err := s.OpenObject(ctx, item, "original")
	if err != nil {
		return nil, err
	}
	defer source.Close()
	input, err := os.CreateTemp("", "kinframe-play-*")
	if err != nil {
		return nil, err
	}
	defer input.Close()
	if err = os.Remove(input.Name()); err != nil {
		return nil, err
	}
	n, err := io.Copy(input, io.LimitReader(source, item.ByteSize+1))
	if err != nil {
		return nil, err
	}
	if n != item.ByteSize {
		return nil, io.ErrUnexpectedEOF
	}
	if _, err = input.Seek(0, 0); err != nil {
		return nil, err
	}

	timeout, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, "ffmpeg", "-nostdin", "-loglevel", "error",
		"-threads", "1", "-filter_threads", "1", "-max_pixels", "33554432",
		"-format_whitelist", videoFormats, "-protocol_whitelist", "fd", "-i", "fd:",
		"-map", "0:V:0", "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1",
		"-vf", "scale='min(854,iw)':'min(480,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1",
		"-c:v", "libx264", "-threads", "2", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-crf", "25", "-g", "60",
		"-c:a", "aac", "-ac", "2", "-b:a", "96k", "-movflags", "+frag_keyframe+empty_moov+default_base_moof", "-f", "mp4", "pipe:1")
	cmd.Stdin = input
	cmd.Env = []string{"LANG=C"}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, validation.Error("Video conversion requires FFmpeg.")
	}
	const maxCopy = 64 << 20
	data, readErr := io.ReadAll(io.LimitReader(out, maxCopy+1))
	if readErr != nil || len(data) > maxCopy {
		cancel()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || readErr != nil || len(data) == 0 || len(data) > maxCopy {
		return nil, validation.Error("Could not convert this video within server limits. Download the original instead.")
	}
	return data, nil
}
