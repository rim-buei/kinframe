package media

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	database "github.com/rim-buei/kinframe/internal/db"
)

// Normalize offsets for ordering while retaining the local date for display.
const mediaDate = "COALESCE(m.capture_sort_at, m.created_at)"
const newestMedia = mediaDate + " DESC, m.created_at DESC, m.sequence DESC"

// ListMedia returns visible media by capture time, newest first.
func (s *Store) ListMedia(ctx context.Context, albumID string) ([]MediaItem, error) {
	return s.ListMediaSorted(ctx, albumID, "newest")
}

// ListMediaSorted accepts only known sort modes. Unknown modes use the default.
func (s *Store) ListMediaSorted(ctx context.Context, albumID, mode string) ([]MediaItem, error) {
	return listMedia(ctx, s.db, albumID, mode, -1, 0)
}

const selectMedia = `SELECT m.id, m.album_id, m.space_id, m.kind, m.object_key, m.byte_size, m.content_type,
       m.width, m.height, m.sha256_hex, m.uploaded_by_account_id, m.created_at, m.is_cover, m.captured_at, m.deleted_at, m.camera_json,m.original_filename,m.capture_offset_known,
       COALESCE(t.object_key, ''), COALESCE(p.object_key, '')
FROM media m
LEFT JOIN media_derivatives t ON t.media_id = m.id AND t.kind = 'thumb'
LEFT JOIN media_derivatives p ON p.media_id = m.id AND p.kind = 'preview'
`

type mediaQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func listMedia(ctx context.Context, q mediaQuerier, albumID, mode string, limit, offset int) ([]MediaItem, error) {
	order := newestMedia
	switch mode {
	case "oldest":
		order = mediaDate + " ASC, m.created_at ASC, m.sequence ASC"
	case "uploaded":
		order = "m.created_at DESC, m.sequence DESC"
	}

	// Page through the ordering index before fetching rows and derivatives.
	rows, err := q.QueryContext(ctx, selectMedia+`
 WHERE m.sequence IN (
   SELECT m.sequence FROM media m WHERE m.album_id=? AND m.deleted_at IS NULL
   ORDER BY `+order+` LIMIT ? OFFSET ?
 ) ORDER BY `+order, albumID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaItem
	for rows.Next() {
		item, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetMedia loads a media row (including soft-deleted for auth path checks).
func (s *Store) GetMedia(ctx context.Context, mediaID string) (MediaItem, error) {
	row := s.db.QueryRowContext(ctx, selectMedia+`WHERE m.id = ?
`, mediaID)
	item, err := scanMedia(row)
	if errors.Is(err, sql.ErrNoRows) {
		return MediaItem{}, ErrNotFound
	}
	return item, err
}

// SoftDeleteMedia marks a photo or video deleted only within the selected
// album. Check the archive state in the write itself to avoid a stale read.
func (s *Store) SoftDeleteMedia(ctx context.Context, albumID, mediaID string) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE media SET is_cover=0, deleted_at = datetime('now')
WHERE id = ? AND album_id = ? AND deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM albums WHERE id = media.album_id AND archive_state = 'hot' AND `+activeAlbumSpace+`)
`, mediaID, albumID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n > 0 {
		return err
	}

	// Repeated deletes are idempotent, even after the album is archived.
	var deleted bool
	err = s.db.QueryRowContext(ctx, `
SELECT deleted_at IS NOT NULL FROM media WHERE id = ? AND album_id = ?
`, mediaID, albumID).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !deleted {
		return ErrForbiddenEdit
	}
	return nil
}

// ListOriginalKeys returns object keys for non-deleted originals in an album.
func (s *Store) ListOriginalKeys(ctx context.Context, albumID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT object_key FROM media WHERE album_id = ? AND deleted_at IS NULL ORDER BY created_at ASC
`, albumID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

type scannable interface {
	Scan(dest ...any) error
}

func scanMedia(row scannable) (MediaItem, error) {
	var item MediaItem
	var camera []byte
	err := row.Scan(&item.ID, &item.AlbumID, &item.SpaceID, &item.Kind, &item.OriginalKey,
		&item.ByteSize, &item.ContentType, &item.Width, &item.Height, &item.SHA256Hex,
		&item.UploadedByAccountID, database.Time(&item.CreatedAt), &item.IsCover,
		database.OptionalTime(&item.CapturedAt), database.OptionalTime(&item.DeletedAt),
		&camera, &item.OriginalFilename, &item.CaptureOffsetKnown, &item.ThumbKey, &item.PreviewKey)
	if err != nil {
		return MediaItem{}, err
	}
	if err := json.Unmarshal(camera, &item.Camera); err != nil {
		return MediaItem{}, err
	}
	return item, nil
}
