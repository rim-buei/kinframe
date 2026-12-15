package media

import (
	"context"
	"database/sql"
	"time"

	database "github.com/rim-buei/kinframe/internal/db"
)

// AlbumCard contains only the fields used by the space gallery.
type AlbumCard struct {
	ID, Title, CoverID string
	ArchiveState       ArchiveState
	CreatedAt          time.Time
	Count              int
}

// ListAlbumCards uses a pinned photo or the newest visible photo, falling back to a video.
func (s *Store) ListAlbumCards(ctx context.Context, spaceID string) ([]AlbumCard, error) {
	rows, err := s.db.QueryContext(ctx, `
 SELECT a.id,a.title,a.archive_state,a.created_at,
 (SELECT count(*) FROM media m WHERE m.album_id=a.id AND m.deleted_at IS NULL),
 COALESCE((SELECT m.id FROM media m WHERE m.album_id=a.id AND m.deleted_at IS NULL
 AND m.kind='photo' ORDER BY m.is_cover DESC, `+newestMedia+` LIMIT 1),
 (SELECT m.id FROM media m WHERE m.album_id=a.id AND m.deleted_at IS NULL
 AND m.kind='video' ORDER BY `+newestMedia+` LIMIT 1),'')
 FROM albums a WHERE a.space_id=? AND a.deleted_at IS NULL ORDER BY a.created_at DESC,a.sequence DESC`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cards []AlbumCard
	for rows.Next() {
		var c AlbumCard
		if err := rows.Scan(&c.ID, &c.Title, &c.ArchiveState, database.Time(&c.CreatedAt), &c.Count, &c.CoverID); err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

// SetCover pins one visible photo. An empty ID restores automatic selection.
func (s *Store) SetCover(ctx context.Context, albumID, photoID string) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE albums SET updated_at=datetime('now')
 WHERE id=? AND deleted_at IS NULL AND archive_state='hot' AND `+activeAlbumSpace, albumID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrForbiddenEdit
		}
		if _, err = tx.ExecContext(ctx, `UPDATE media SET is_cover=0 WHERE album_id=? AND is_cover=1`, albumID); err != nil {
			return err
		}
		if photoID == "" {
			return nil
		}
		result, err = tx.ExecContext(ctx, `UPDATE media SET is_cover=1
 WHERE id=? AND album_id=? AND kind='photo' AND deleted_at IS NULL`, photoID, albumID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}
