package media

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/google/uuid"
	database "github.com/rim-buei/kinframe/internal/db"
)

// An upload key identifies one selection, not every copy of the same photo.
func (s *Store) previousUpload(ctx context.Context, opt UploadOptions, checksum string) (MediaItem, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM media
WHERE upload_album_id=? AND uploaded_by_account_id=? AND upload_key=?`, opt.AlbumID, opt.UploadedByAccountID, opt.UploadKey).Scan(&id)
	if err != nil {
		return MediaItem{}, err
	}
	item, err := s.GetMedia(ctx, id)
	if err != nil {
		return MediaItem{}, err
	}
	if item.AlbumID != opt.AlbumID || item.DeletedAt != nil || item.SHA256Hex != checksum {
		return MediaItem{}, ErrUploadConflict
	}
	return item, nil
}

const duplicates = "SELECT EXISTS(SELECT 1 FROM media WHERE album_id=? AND sha256_hex=? AND deleted_at IS NULL)"

func checkDuplicate(row *sql.Row) error {
	var exists bool
	if err := row.Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrDuplicate
	}
	return nil
}
func (s *Store) insertUpload(ctx context.Context, album Album, opt UploadOptions, u preparedUpload) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		// State and quota may have changed while decoding or writing objects.
		var maxItems sql.NullInt64
		err := tx.QueryRowContext(ctx, `
UPDATE albums SET updated_at=datetime('now')
WHERE id=? AND archive_state='hot' AND deleted_at IS NULL
AND EXISTS (SELECT 1 FROM spaces s JOIN memberships m ON m.space_id=s.id
 WHERE s.id=albums.space_id AND s.deleted_at IS NULL AND m.account_id=? AND m.role IN ('owner','admin','editor'))
RETURNING max_items`, album.ID, opt.UploadedByAccountID).Scan(&maxItems)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbiddenEdit
		}
		if err != nil {
			return err
		}
		// The album update serializes this check against concurrent inserts.
		if opt.SkipDuplicates {
			if err := checkDuplicate(tx.QueryRowContext(ctx, duplicates, album.ID, u.checksum)); err != nil {
				return err
			}
		}
		if maxItems.Valid {
			var count int64
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM media WHERE album_id=? AND deleted_at IS NULL`, album.ID).Scan(&count); err != nil {
				return err
			}
			if count >= maxItems.Int64 {
				return ErrAlbumLimit
			}
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO media (id, album_id, space_id, kind, object_key, byte_size, content_type, width, height, sha256_hex, uploaded_by_account_id, upload_key, upload_album_id, captured_at, camera_json, original_filename, capture_sort_at, capture_offset_known)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?)
`, u.mediaID, album.ID, album.SpaceID, string(u.kind), u.origKey, u.size, u.contentType, u.width, u.height, u.checksum, opt.UploadedByAccountID, opt.UploadKey, sql.NullString{String: album.ID, Valid: opt.UploadKey != ""}, u.capturedAt, u.details, safeFilename(opt.Filename), u.sortAt, u.known)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO media_derivatives (id, media_id, kind, object_key, byte_size, width, height, sha256_hex)
VALUES (?, ?, 'thumb', ?, ?, ?, ?, ?), (?, ?, 'preview', ?, ?, ?, ?, ?)
`, uuid.NewString(), u.mediaID, u.thumbKey, len(u.thumb.JPEG), u.thumb.Width, u.thumb.Height, fileDigest(u.thumb.JPEG),
			uuid.NewString(), u.mediaID, u.previewKey, len(u.preview.JPEG), u.preview.Width, u.preview.Height, fileDigest(u.preview.JPEG))
		return err
	})
}

func fileDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
