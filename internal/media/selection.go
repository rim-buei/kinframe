package media

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	database "github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/validation"
)

// ChangeSelection moves or soft-deletes the whole selection in one transaction.
// Object keys remain stable. Archive jobs look them up by current album.
func (s *Store) ChangeSelection(ctx context.Context, source, action, target string, ids []string) error {
	if len(ids) == 0 {
		return validation.Error("select at least one item")
	}
	if action != "delete" && action != "move" {
		return validation.Error("invalid selection action")
	}
	if action == "move" && (target == "" || source == target) {
		return validation.Error("choose another album")
	}
	selection, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		var space string
		err := tx.QueryRowContext(ctx, `UPDATE albums SET updated_at=datetime('now')
 WHERE id=? AND deleted_at IS NULL AND archive_state='hot' AND `+activeAlbumSpace+` RETURNING space_id`, source).Scan(&space)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbiddenEdit
		}
		if err != nil {
			return err
		}

		var result sql.Result
		if action == "delete" {
			result, err = tx.ExecContext(ctx, `UPDATE media SET deleted_at=datetime('now'), is_cover=0
 WHERE album_id=? AND deleted_at IS NULL AND id IN (SELECT value FROM json_each(?))`, source, string(selection))
		} else {
			var maxItems, maxBytes sql.NullInt64
			err = tx.QueryRowContext(ctx, `UPDATE albums SET updated_at=datetime('now')
 WHERE id=? AND space_id=? AND deleted_at IS NULL AND archive_state='hot'
 RETURNING max_items,max_bytes`, target, space).Scan(&maxItems, &maxBytes)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrForbiddenEdit
			}
			if err != nil {
				return err
			}
			if maxItems.Valid {
				var count int64
				if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM media WHERE album_id=? AND deleted_at IS NULL", target).Scan(&count); err != nil {
					return err
				}
				if count+int64(len(ids)) > maxItems.Int64 {
					return ErrAlbumLimit
				}
			}
			if maxBytes.Int64 > 0 {
				var tooLarge bool
				if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media WHERE album_id=? AND deleted_at IS NULL
 AND byte_size>? AND id IN (SELECT value FROM json_each(?)))`, source, maxBytes.Int64, string(selection)).Scan(&tooLarge); err != nil {
					return err
				}
				if tooLarge {
					return ErrTooLarge
				}
			}
			result, err = tx.ExecContext(ctx, `UPDATE media SET album_id=?,is_cover=0,upload_album_id=COALESCE(upload_album_id,album_id)
 WHERE album_id=? AND deleted_at IS NULL AND id IN (SELECT value FROM json_each(?))`, target, source, string(selection))
		}
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != int64(len(ids)) {
			return validation.Error("selection changed; refresh the album and try again")
		}
		return nil
	})
}
