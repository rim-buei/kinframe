package media

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"

	"github.com/google/uuid"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/validation"
)

// UploadOptions configures a single upload.
type UploadOptions struct {
	// RequestBytes is the HTTP body length, an upper bound for a multipart part.
	RequestBytes int64
	// Staged is an exclusively held chunk file. The caller retains ownership.
	Staged              *os.File
	SkipDuplicates      bool
	UploadKey           string
	AlbumID             string
	UploadedByAccountID string
	Filename            string
	ContentType         string
	Size                int64
	Body                io.Reader
}

// UploadLimit returns the effective per-file limit in bytes.
func (s *Store) UploadLimit(album Album) int64 {
	limit := s.maxUploadBytes
	if album.MaxUploadBytes != nil && *album.MaxUploadBytes > 0 && *album.MaxUploadBytes < limit {
		limit = *album.MaxUploadBytes
	}
	return limit
}

func (s *Store) ReserveUpload(dir string, remaining, total int64) (func(), error) {
	return s.Disk.ReserveUpload(s.objects, dir, remaining, total)
}

// UploadMedia stores original + derivatives and inserts DB rows.
func (s *Store) UploadMedia(ctx context.Context, opt UploadOptions) (MediaItem, error) {
	album, err := s.GetAlbum(ctx, opt.AlbumID)
	if err != nil {
		return MediaItem{}, err
	}
	if album.ArchiveState != ArchiveHot {
		return MediaItem{}, ErrForbiddenEdit
	}
	limit := s.UploadLimit(album)
	if opt.Size > 0 && opt.Size > limit {
		return MediaItem{}, ErrTooLarge
	}
	kind, err := classifyContentType(opt.ContentType, opt.Filename)
	if err != nil {
		return MediaItem{}, err
	}

	select {
	case s.uploadSlots <- struct{}{}:
		defer func() { <-s.uploadSlots }()
	case <-ctx.Done():
		return MediaItem{}, ctx.Err()
	}
	// Stream multipart originals to private scratch space. Completed chunk
	// files are already seekable and need no second temporary copy.
	input := opt.Staged
	hash := sha256.New()
	var dst io.Writer = hash
	src := opt.Body
	var release func()
	if input == nil {
		if opt.RequestBytes > 0 {
			limit = min(limit, opt.RequestBytes)
		}
		release, err = s.ReserveUpload("", limit, limit)
		if err != nil {
			return MediaItem{}, err
		}
		defer release()
		input, err = os.CreateTemp("", "kinframe-upload-*")
		if err != nil {
			return MediaItem{}, err
		}
		defer input.Close()
		if err = os.Remove(input.Name()); err != nil {
			return MediaItem{}, err
		}
		dst = io.MultiWriter(hash, input)
	} else {
		src = io.NewSectionReader(input, 0, limit+1)
	}
	size, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return MediaItem{}, err
	}
	if size > limit {
		return MediaItem{}, ErrTooLarge
	}
	if release != nil {
		release()
	}
	return s.finishUpload(ctx, opt, album, kind, input, size, hex.EncodeToString(hash.Sum(nil)))
}

type preparedUpload struct {
	uploadMetadata
	mediaID, origKey, thumbKey, previewKey, checksum string
	size                                             int64
	kind                                             Kind
}

func (s *Store) finishUpload(ctx context.Context, opt UploadOptions, album Album, kind Kind, input *os.File, size int64, checksum string) (MediaItem, error) {
	if size == 0 {
		return MediaItem{}, validation.Error("empty upload")
	}

	full := false
	if album.MaxItems != nil {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM media WHERE album_id = ? AND deleted_at IS NULL`, album.ID).Scan(&n); err != nil {
			return MediaItem{}, err
		}
		full = n >= *album.MaxItems
	}
	if opt.UploadKey != "" {
		item, err := s.previousUpload(ctx, opt, checksum)
		if !errors.Is(err, sql.ErrNoRows) {
			return item, err
		}
	}

	if opt.SkipDuplicates {
		if err := checkDuplicate(s.db.QueryRowContext(ctx, duplicates, album.ID, checksum)); err != nil {
			return MediaItem{}, err
		}
	}
	if full {
		return MediaItem{}, ErrAlbumLimit
	}
	mediaID := uuid.NewString()
	meta, err := s.inspectUpload(ctx, kind, input, size, opt.ContentType)
	if err != nil {
		return MediaItem{}, err
	}
	u := preparedUpload{uploadMetadata: meta, mediaID: mediaID, kind: kind, size: size, checksum: checksum,
		origKey: storage.OriginalKey(album.SpaceID, mediaID), thumbKey: storage.ThumbKey(album.SpaceID, mediaID), previewKey: storage.PreviewKey(album.SpaceID, mediaID)}
	release, err := s.Disk.ReserveObjects(s.objects, u.size+int64(len(u.thumb.JPEG))+int64(len(u.preview.JPEG)))
	if err != nil {
		return MediaItem{}, err
	}
	defer release()
	cleanup, err := s.writeUpload(ctx, input, u)
	if err != nil {
		return MediaItem{}, err
	}
	err = s.insertUpload(ctx, album, opt, u)
	if err != nil {
		if cleanupErr := cleanup(nil); cleanupErr != nil {
			return MediaItem{}, errors.Join(err, cleanupErr)
		}
		// Another request may have committed the same key while we wrote
		// our objects. The unique index serializes competing inserts.
		if opt.UploadKey != "" {
			item, lookupErr := s.previousUpload(ctx, opt, checksum)
			if lookupErr == nil || errors.Is(lookupErr, ErrUploadConflict) {
				return item, lookupErr
			}
		}
		return MediaItem{}, err
	}
	return s.GetMedia(ctx, mediaID)
}
