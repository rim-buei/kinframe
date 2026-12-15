package media

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
)

// Serialize memory-intensive image work without holding the slot during
// network reads, object writes or database transactions.
func (s *Store) photoDerivatives(ctx context.Context, raw []byte) (int, int, Derivative, Derivative, error) {
	select {
	case s.decodeSlot <- struct{}{}:
		defer func() { <-s.decodeSlot }()
	case <-ctx.Done():
		return 0, 0, Derivative{}, Derivative{}, ctx.Err()
	}
	return BuildImageDerivatives(raw)
}

type uploadMetadata struct {
	contentType        string
	width, height      *int
	capturedAt, sortAt *string
	known              bool
	details            string
	thumb, preview     Derivative
}

func (s *Store) inspectUpload(ctx context.Context, kind Kind, input *os.File, size int64, contentType string) (uploadMetadata, error) {
	var capturedAt, sortAt *string
	var known bool
	var camera Camera
	var width, height *int
	var thumb, preview Derivative

	switch kind {
	case KindPhoto:
		// The image and EXIF readers use slices. Keep the original file-backed.
		raw, err := syscall.Mmap(int(input.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_PRIVATE)
		if err != nil {
			return uploadMetadata{}, err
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
			photo, err = s.decodeHEIF(ctx, raw)
			if err != nil {
				return uploadMetadata{}, err
			}
		}
		ow, oh, th, pr, err := s.photoDerivatives(ctx, photo)
		if err != nil {
			return uploadMetadata{}, err
		}
		capturedAt, sortAt, known = captureMetadata(photo, s.Location)
		camera = readCamera(photo)
		width, height = &ow, &oh
		thumb, preview = th, pr
	case KindVideo:
		contentType = strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
		switch contentType {
		case "video/mp4", "video/quicktime", "video/webm", "video/x-m4v", "video/ogg", "video/x-msvideo", "video/x-matroska":
		default:
			contentType = "application/octet-stream"
		}
		th, pr, err := s.videoFileDerivatives(ctx, input)
		if err != nil {
			return uploadMetadata{}, err
		}
		thumb, preview = th, pr
	}

	details, err := json.Marshal(camera)
	if err != nil {
		return uploadMetadata{}, err
	}
	return uploadMetadata{contentType: contentType, width: width, height: height, capturedAt: capturedAt, sortAt: sortAt, known: known, details: string(details), thumb: thumb, preview: preview}, nil
}

// ProcessFile uses the same bounded decoders for event-driven imports.
func ProcessFile(ctx context.Context, input *os.File, size int64, kind Kind, mime string) (Derivative, Derivative, string, string, error) {
	s := NewStore(nil, nil, 0)
	s.Location = time.UTC
	m, err := s.inspectUpload(ctx, kind, input, size, mime)
	captured := ""
	if m.capturedAt != nil {
		captured = *m.capturedAt
	}
	return m.thumb, m.preview, m.contentType, captured, err
}
