package media

import (
	"context"
	"database/sql"
	"errors"
	"io"
)

// BackfillCaptureTimes reads one original at a time without holding a database
// cursor open during storage I/O. It never initiates a restore.
func (s *Store) BackfillCaptureTimes(ctx context.Context) (updated, failed int, err error) {
	var cursor int64
	for {
		var key string
		err = s.db.QueryRowContext(ctx, `
 SELECT m.rowid,m.original_key FROM media m JOIN albums ON albums.id=m.album_id
 WHERE m.rowid>? AND m.kind='photo' AND m.deleted_at IS NULL AND (m.captured_at IS NULL OR m.camera_details='') AND `+activeAlbumSpace+`
 AND albums.deleted_at IS NULL AND albums.archive_state='hot'
 ORDER BY m.rowid LIMIT 1`, cursor).Scan(&cursor, &key)
		if errors.Is(err, sql.ErrNoRows) {
			return updated, failed, nil
		}
		if err != nil {
			return updated, failed, err
		}

		raw, err := s.readOriginal(ctx, key)
		if err != nil {
			failed++
			continue
		}
		if heifType(raw) != "" {
			raw, err = s.decodeHEIF(ctx, raw)
			if err != nil {
				failed++
				continue
			}
		}
		details := cameraDetails(raw)
		stamp := captureTimestamp(raw)
		if stamp == nil && details == "" {
			continue
		}
		result, err := s.db.ExecContext(ctx, `
 UPDATE media SET captured_at=COALESCE(captured_at,?),camera_details=COALESCE(NULLIF(camera_details,''),?)
 WHERE rowid=? AND original_key=?
 AND ((captured_at IS NULL AND ? IS NOT NULL) OR (camera_details='' AND ?<>'')) AND deleted_at IS NULL
 AND EXISTS (SELECT 1 FROM albums WHERE id=media.album_id AND deleted_at IS NULL AND archive_state='hot' AND `+activeAlbumSpace+`)`, stamp, details, cursor, key, stamp, details)
		if err != nil {
			return updated, failed, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return updated, failed, err
		}
		updated += int(count)
	}
}

func (s *Store) readOriginal(ctx context.Context, key string) ([]byte, error) {
	r, err := s.objects.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, s.maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > s.maxBytes {
		return nil, ErrTooLarge
	}
	return raw, nil
}
