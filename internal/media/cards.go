package media

import (
	"context"
	"time"
)

// AlbumCard contains only the fields used by the space gallery.
type AlbumCard struct {
	ID, Title, CoverID string
	ArchiveState       ArchiveState
	CreatedAt          time.Time
	Count              int
}

// ListAlbumCards prefers the newest visible photo over video placeholders.
func (s *Store) ListAlbumCards(ctx context.Context, spaceID string) ([]AlbumCard, error) {
	rows, err := s.db.QueryContext(ctx, `
 SELECT a.id,a.title,a.archive_state,a.created_at,
 (SELECT count(*) FROM media m WHERE m.album_id=a.id AND m.deleted_at IS NULL),
 COALESCE((SELECT m.id FROM media m WHERE m.album_id=a.id AND m.deleted_at IS NULL
 AND m.kind='photo' ORDER BY m.created_at DESC,m.rowid DESC LIMIT 1),'')
 FROM albums a WHERE a.space_id=? ORDER BY a.created_at DESC,a.rowid DESC`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cards []AlbumCard
	for rows.Next() {
		var c AlbumCard
		var created string
		if err := rows.Scan(&c.ID, &c.Title, &c.ArchiveState, &created, &c.Count, &c.CoverID); err != nil {
			return nil, err
		}
		c.CreatedAt, err = parseTime(created)
		if err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}
