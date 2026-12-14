package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"time"

	"github.com/rim-buei/kinframe/internal/validation"
)

// HEIF and MP4 share an ISO container. Never invoke the image decoder
// solely on the strength of a filename or a client-provided MIME type.
func heifType(raw []byte) string {
	if len(raw) < 16 || string(raw[4:8]) != "ftyp" {
		return ""
	}
	switch string(raw[8:12]) {
	case "heic", "heix", "heim", "heis":
		return "image/heic"
	case "mif1":
		return "image/heif"
	}
	return ""
}

func (s *Store) decodeHEIF(ctx context.Context, raw []byte) ([]byte, error) {
	select {
	case s.decodeSlot <- struct{}{}:
		defer func() { <-s.decodeSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	timeout, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, "magick", "-limit", "thread", "1", "-limit", "width", "16384", "-limit", "height", "16384",
		"-limit", "memory", "512MiB", "-limit", "map", "0", "-limit", "disk", "0", "heic:-[0]", "-auto-orient", "-quality", "95", "jpeg:-")
	cmd.Env = []string{"LANG=C"}
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, validation.Error("HEIF photos require ImageMagick with HEIC support")
		}
		return nil, err
	}
	const maxJPEG = 80 << 20
	jpeg, readErr := io.ReadAll(io.LimitReader(out, maxJPEG+1))
	if readErr != nil || len(jpeg) > maxJPEG {
		cancel()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(jpeg) > maxJPEG {
		return nil, largeImage
	}
	if err != nil || readErr != nil || len(jpeg) == 0 {
		return nil, validation.Error("cannot decode HEIF photo within server limits")
	}
	return jpeg, nil
}
