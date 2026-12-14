package media

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"time"

	database "github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/validation"
)

type TrashEntry struct {
	ID, Kind, AlbumTitle string
	State                ArchiveState
	DeletedAt            time.Time
	Included, Separate   int
	HasThumb             bool
}

// ListTrash hides individual items until their parent album is visible again.
func (s *Store) ListTrash(ctx context.Context, spaceID string, page int) ([]TrashEntry, bool, error) {
	if page < 1 || page > math.MaxInt/DefaultPageSize {
		return nil, false, validation.Error("invalid page")
	}
	rows, err := s.db.QueryContext(ctx, `
WITH entries AS (
 SELECT id, 'album' AS kind, title, archive_state, deleted_at FROM albums
 WHERE space_id=? AND deleted_at IS NOT NULL
 UNION ALL
 SELECT m.id, m.kind, a.title, a.archive_state, m.deleted_at
 FROM media m JOIN albums a ON a.id=m.album_id AND a.space_id=m.space_id
 WHERE m.space_id=? AND m.deleted_at IS NOT NULL AND m.deleted_with_album=0 AND a.deleted_at IS NULL
 ORDER BY deleted_at DESC, id, kind LIMIT ? OFFSET ?
)
SELECT *,
 CASE WHEN kind='album' THEN (SELECT count(*) FROM media WHERE album_id=e.id AND deleted_with_album=1) ELSE 0 END,
 CASE WHEN kind='album' THEN (SELECT count(*) FROM media WHERE album_id=e.id AND deleted_with_album=0 AND deleted_at IS NOT NULL) ELSE 0 END,
 EXISTS(SELECT 1 FROM media_derivatives WHERE media_id=e.id AND kind='thumb')
FROM entries e ORDER BY deleted_at DESC, id, kind`, spaceID, spaceID, DefaultPageSize+1, (page-1)*DefaultPageSize)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var entries []TrashEntry
	for rows.Next() {
		if len(entries) == DefaultPageSize {
			return entries, true, nil
		}
		var e TrashEntry
		if err := rows.Scan(&e.ID, &e.Kind, &e.AlbumTitle, &e.State, database.Time(&e.DeletedAt), &e.Included, &e.Separate, &e.HasThumb); err != nil {
			return nil, false, err
		}
		entries = append(entries, e)
	}
	return entries, false, rows.Err()
}

func (s *Store) RestoreAlbum(ctx context.Context, spaceID, albumID string) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE albums SET deleted_at=NULL, updated_at=datetime('now')
 WHERE id=? AND space_id=? AND deleted_at IS NOT NULL AND archive_state='hot' AND `+activeAlbumSpace, albumID, spaceID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `UPDATE media SET deleted_at=NULL,deleted_with_album=0
 WHERE album_id=? AND space_id=? AND deleted_with_album=1`, albumID, spaceID)
		return err
	})
}

func (s *Store) RestoreMedia(ctx context.Context, spaceID string, ids []string) error {
	if len(ids) == 0 || len(ids) > DefaultPageSize {
		return validation.Error("Select items from one page to restore.")
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		// A replacement cover may have been chosen since deletion.
		result, err := tx.ExecContext(ctx, `UPDATE media SET deleted_at=NULL,is_cover=0
 WHERE space_id=? AND deleted_at IS NOT NULL AND deleted_with_album=0
 AND id IN (SELECT value FROM json_each(?))
 AND EXISTS (SELECT 1 FROM albums WHERE id=media.album_id AND space_id=media.space_id
 AND deleted_at IS NULL AND archive_state='hot' AND `+activeAlbumSpace+`)`, spaceID, string(raw))
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != int64(len(ids)) {
			return ErrNotFound
		}
		const affected = `SELECT album_id FROM media WHERE id IN (SELECT value FROM json_each(?))`
		var full bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM albums a WHERE id IN (`+affected+`)
 AND max_items IS NOT NULL AND (SELECT count(*) FROM media WHERE album_id=a.id AND deleted_at IS NULL)>max_items)`, string(raw)).Scan(&full); err != nil {
			return err
		}
		if full {
			return ErrAlbumLimit
		}
		_, err = tx.ExecContext(ctx, `UPDATE albums SET updated_at=datetime('now') WHERE id IN (`+affected+`)`, string(raw))
		return err
	})
}
