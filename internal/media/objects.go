package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/validation"
)

// OpenObject returns a reader for original/thumb/preview.
// Thumbnails and previews remain readable while originals are archived.
func (s *Store) OpenObject(ctx context.Context, item MediaItem, kind string) (io.ReadCloser, string, error) {
	switch kind {
	case "original", "":
		album, err := s.GetAlbum(ctx, item.AlbumID)
		if err != nil {
			return nil, "", err
		}
		if album.ArchiveState == ArchiveGlacier || album.ArchiveState == ArchiveArchiving || album.ArchiveState == ArchiveRestoring {
			return nil, "", ErrOriginalArchived
		}
		rc, ct, err := open(ctx, s.objects, item.OriginalKey, item.ContentType)
		if errors.Is(err, storage.ErrObjectArchived) {
			return nil, "", ErrOriginalArchived
		}
		return rc, ct, err
	case "thumb":
		if item.ThumbKey == "" {
			return nil, "", ErrNotFound
		}
		return open(ctx, s.objects, item.ThumbKey, "image/jpeg")
	case "preview":
		if item.PreviewKey == "" {
			return nil, "", ErrNotFound
		}
		return open(ctx, s.objects, item.PreviewKey, "image/jpeg")
	default:
		return nil, "", validation.Error("unknown media kind")
	}
}

func open(ctx context.Context, store storage.ObjectStore, key, ct string) (io.ReadCloser, string, error) {
	rc, err := store.Get(ctx, key)
	return rc, ct, err
}

func (s *Store) writeUpload(ctx context.Context, input *os.File, u preparedUpload) (func(error) error, error) {
	files := []struct {
		key, contentType string
		data             io.Reader
	}{
		{u.origKey, u.contentType, io.NewSectionReader(input, 0, u.size)}, {u.thumbKey, "image/jpeg", bytes.NewReader(u.thumb.JPEG)}, {u.previewKey, "image/jpeg", bytes.NewReader(u.preview.JPEG)},
	}
	var stored []string
	cleanup := func(cause error) error {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		for _, key := range stored {
			if err := s.objects.Delete(cleanupCtx, key); err != nil {
				cause = errors.Join(cause, fmt.Errorf("cleanup upload: %w", err))
			}
		}
		return cause
	}
	for _, file := range files {
		// A failed Put can still leave an object if the final acknowledgement was lost.
		stored = append(stored, file.key)
		if err := s.objects.Put(ctx, file.key, file.data, file.contentType); err != nil {
			return nil, cleanup(fmt.Errorf("store upload: %w", err))
		}
	}

	return cleanup, nil
}
