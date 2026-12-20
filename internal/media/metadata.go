package media

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"syscall"
)

type Kind string

const (
	KindPhoto Kind = "photo"
	KindVideo Kind = "video"
)

// ProcessFile runs one bounded import per worker invocation.
func ProcessFile(ctx context.Context, input *os.File, size int64, kind Kind, contentType string) (Derivative, Derivative, string, string, error) {
	var thumb, preview Derivative
	var captured string
	if ctx.Err() != nil {
		return thumb, preview, "", "", ctx.Err()
	}
	switch kind {
	case KindPhoto:
		// The image and EXIF readers use slices. Keep the original file-backed.
		raw, err := syscall.Mmap(int(input.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_PRIVATE)
		if err != nil {
			return thumb, preview, "", "", err
		}
		defer syscall.Munmap(raw)
		photo := raw
		// Never serve an original using an arbitrary multipart Content-Type.
		contentType = http.DetectContentType(raw)
		if !strings.HasPrefix(contentType, "image/") {
			contentType = "application/octet-stream"
		}
		if typ := heifType(raw); typ != "" {
			contentType = typ
			photo, err = decodeHEIF(ctx, raw)
			if err != nil {
				return thumb, preview, "", "", err
			}
		}
		_, _, th, pr, err := BuildImageDerivatives(photo)
		if err != nil {
			return thumb, preview, "", "", err
		}
		captured = captureTimestamp(photo)
		thumb, preview = th, pr
	case KindVideo:
		contentType = strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
		switch contentType {
		case "video/mp4", "video/quicktime", "video/webm", "video/x-m4v", "video/ogg", "video/x-msvideo", "video/x-matroska":
		default:
			contentType = "application/octet-stream"
		}
		th, pr, err := videoFileDerivatives(ctx, input)
		if err != nil {
			return thumb, preview, "", "", err
		}
		captured, err = VideoTimestamp(ctx, input)
		if err != nil {
			return thumb, preview, "", "", err
		}
		thumb, preview = th, pr
	default:
		return thumb, preview, "", "", fmt.Errorf("invalid media kind %q", kind)
	}
	return thumb, preview, contentType, captured, nil
}
