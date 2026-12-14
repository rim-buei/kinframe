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

func (s *Store) BackfillOrientation(ctx context.Context) (int, int, error) {
	return s.backfillDerivatives(ctx, KindPhoto, orientedSuffix)
}

func (s *Store) BackfillVideoFrames(ctx context.Context) (int, int, error) {
	return s.backfillDerivatives(ctx, KindVideo, videoSuffix)
}

// Scan active media one at a time. Keep existing files until both
// replacements have been generated and their references committed.
func (s *Store) backfillDerivatives(ctx context.Context, kind Kind, suffix string) (updated, failed int, err error) {
	var cursor int64
	for {
		var id string
		err = s.db.QueryRowContext(ctx, `SELECT m.rowid,m.id FROM media m JOIN albums a ON a.id=m.album_id
 WHERE m.rowid>? AND m.kind=? AND m.deleted_at IS NULL
 AND a.archive_state='hot' AND a.deleted_at IS NULL ORDER BY m.rowid LIMIT 1`, cursor, kind).Scan(&cursor, &id)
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
		if item.DeletedAt != nil || strings.HasSuffix(item.ThumbKey, suffix) {
			continue
		}
		raw, err := s.readOriginal(ctx, item.OriginalKey)
		if err != nil {
			failed++
			continue
		}
		if kind == KindPhoto && photoOrientation(raw) == 1 {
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
	var thumb, preview Derivative
	var err error
	key := orientedKey
	if item.Kind == KindVideo {
		key = videoKey
		thumb, preview, err = s.videoDerivatives(ctx, raw)
	} else {
		_, _, thumb, preview, err = s.photoDerivatives(ctx, raw)
	}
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
		if err := s.objects.Put(ctx, key(r.key), bytes.NewReader(r.image.JPEG), "image/jpeg"); err != nil {
			return err
		}
	}
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, r := range replacements {
			result, err := tx.ExecContext(ctx, `UPDATE media_derivatives SET object_key=?,byte_size=?,width=?,height=?,checksum=?
 WHERE media_id=? AND object_key=? AND EXISTS (
 SELECT 1 FROM media m JOIN albums a ON a.id=m.album_id
 WHERE m.id=? AND m.deleted_at IS NULL AND a.deleted_at IS NULL AND a.archive_state='hot')`,
				key(r.key), len(r.image.JPEG), r.image.Width, r.image.Height, fileDigest(r.image.JPEG), item.ID, r.key, item.ID)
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
