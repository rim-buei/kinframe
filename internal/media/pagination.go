package media

import (
	"context"
	"database/sql"
	"encoding/json"

	database "github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/validation"
)

const (
	DefaultPageSize = 48
	MaxPageSize     = 100
)

type MediaPage struct {
	Items                      []MediaItem
	Number, Size, Total, Pages int
}

// Read the count and page from the same SQLite snapshot.
func (s *Store) MediaPage(ctx context.Context, albumID, mode string, number, size int) (MediaPage, error) {
	if number < 1 || size < 1 || size > MaxPageSize {
		return MediaPage{}, validation.Error("invalid page or page size")
	}
	page := MediaPage{Number: number, Size: size}
	err := database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM media WHERE album_id=? AND deleted_at IS NULL`, albumID).Scan(&page.Total); err != nil {
			return err
		}
		if page.Total == 0 {
			return nil
		}
		page.Pages = 1 + (page.Total-1)/size
		if number > page.Pages {
			return nil
		}
		var err error
		page.Items, err = listMedia(ctx, tx, albumID, mode, size, (number-1)*size)
		return err
	})
	return page, err
}

// Check IDs before starting a ZIP response. IN counts duplicate IDs once.
func (s *Store) CheckSelection(ctx context.Context, albumID string, ids []string) error {
	selected, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	var count int
	err = s.db.QueryRowContext(ctx, `SELECT count(DISTINCT j.value) FROM json_each(?) j
 WHERE EXISTS (SELECT 1 FROM media WHERE id=j.value AND album_id=? AND deleted_at IS NULL)`, string(selected), albumID).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return ErrNotFound
	}
	return nil
}
