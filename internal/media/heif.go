package media

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strconv"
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

func decodeHEIF(ctx context.Context, raw []byte) ([]byte, error) {
	timeout, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	edge := strconv.Itoa(maxPanoramaEdge)
	cmd := exec.CommandContext(timeout, "magick", "-limit", "thread", "1", "-limit", "width", edge, "-limit", "height", edge,
		"-limit", "memory", "1024MiB", "-limit", "map", "0", "-limit", "disk", "0", "heic:-[0]", "-auto-orient", "-quality", "95", "jpeg:-")
	cmd.Env = []string{"LANG=C"}
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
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
	if timeout.Err() != nil {
		return nil, timeout.Err()
	}
	if readErr != nil {
		return nil, readErr
	}
	if err != nil || len(jpeg) == 0 {
		return nil, validation.Error("cannot decode HEIF photo within server limits")
	}
	return jpeg, nil
}
