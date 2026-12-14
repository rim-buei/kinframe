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
 SELECT m.rowid,m.original_key FROM media m JOIN albums a ON a.id=m.album_id
 WHERE m.rowid>? AND m.kind='photo' AND m.deleted_at IS NULL AND m.captured_at IS NULL
 AND a.deleted_at IS NULL AND a.archive_state='hot'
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
		stamp := captureTimestamp(raw)
		if stamp == nil {
			continue
		}
		result, err := s.db.ExecContext(ctx, `
 UPDATE media SET captured_at=? WHERE rowid=? AND original_key=?
 AND captured_at IS NULL AND deleted_at IS NULL
 AND EXISTS (SELECT 1 FROM albums WHERE id=media.album_id AND deleted_at IS NULL AND archive_state='hot')`, *stamp, cursor, key)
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
