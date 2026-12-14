package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"

	database "github.com/rim-buei/kinframe/internal/db"
)

const orientedSuffix = ".upright.jpg"

func orientedKey(key string) string {
	return strings.TrimSuffix(key, ".jpg") + orientedSuffix
}

// BackfillOrientation visits active photos only, one at a time. Existing
// derivative files stay intact until both replacements are ready.
func (s *Store) BackfillOrientation(ctx context.Context) (updated, failed int, err error) {
	var cursor int64
	for {
		var id string
		err = s.db.QueryRowContext(ctx, `SELECT m.rowid,m.id FROM media m JOIN albums a ON a.id=m.album_id
 WHERE m.rowid>? AND m.kind='photo' AND m.deleted_at IS NULL
 AND a.archive_state='hot' AND a.deleted_at IS NULL ORDER BY m.rowid LIMIT 1`, cursor).Scan(&cursor, &id)
		if errors.Is(err, sql.ErrNoRows) {
			return updated, failed, nil
		}
		if err != nil {
			return updated, failed, err
		}
		item, err := s.GetMedia(ctx, id)
		if err != nil {
			return updated, failed, err
		}
		if item.DeletedAt != nil || strings.HasSuffix(item.ThumbKey, orientedSuffix) {
			continue
		}
		raw, err := s.readPhoto(ctx, item.OriginalKey)
		if err != nil {
			failed++
			continue
		}
		if photoOrientation(raw) == 1 {
			continue
		}
		sum := sha256.Sum256(raw)
		if item.Checksum != "" && item.Checksum != hex.EncodeToString(sum[:]) {
			failed++
			continue
		}
		if err = s.replaceDerivatives(ctx, item, raw); err != nil {
			if ctx.Err() != nil {
				return updated, failed, ctx.Err()
			}
			failed++
			continue
		}
		updated++
	}
}

func (s *Store) replaceDerivatives(ctx context.Context, item MediaItem, raw []byte) error {
	_, _, thumb, preview, err := s.photoDerivatives(ctx, raw)
	if err != nil {
		return err
	}
	replacements := []struct {
		key   string
		image Derivative
	}{{item.ThumbKey, thumb}, {item.PreviewKey, preview}}
	for _, r := range replacements {
		if r.key == "" {
			return ErrNotFound
		}
		if err := s.objects.Put(ctx, orientedKey(r.key), bytes.NewReader(r.image.JPEG), "image/jpeg"); err != nil {
			return err
		}
	}
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, r := range replacements {
			result, err := tx.ExecContext(ctx, `UPDATE media_derivatives SET object_key=?,byte_size=?,width=?,height=?
 WHERE media_id=? AND object_key=? AND EXISTS (
 SELECT 1 FROM media m JOIN albums a ON a.id=m.album_id
 WHERE m.id=? AND m.deleted_at IS NULL AND a.deleted_at IS NULL AND a.archive_state='hot')`,
				orientedKey(r.key), len(r.image.JPEG), r.image.Width, r.image.Height, item.ID, r.key, item.ID)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrForbiddenEdit
			}
		}
		return nil
	})
}
