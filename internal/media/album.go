package media

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"
	database "github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/validation"
)

// CreateAlbum inserts an album in hot state.
func (s *Store) CreateAlbum(ctx context.Context, spaceID, title, description, createdByAccountID string) (Album, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Album{}, validation.Error("title required")
	}
	id := uuid.NewString()
	res, err := s.db.ExecContext(ctx, `
INSERT INTO albums (id, space_id, title, description, created_by_account_id)
SELECT ?, id, ?, ?, ? FROM spaces WHERE id=? AND deleted_at IS NULL
`, id, title, strings.TrimSpace(description), createdByAccountID, spaceID)
	if err != nil {
		return Album{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Album{}, err
	} else if n == 0 {
		return Album{}, ErrNotFound
	}
	return s.GetAlbum(ctx, id)
}

// ListAlbums returns albums for a space.
func (s *Store) ListAlbums(ctx context.Context, spaceID string) ([]Album, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, space_id, title, description, archive_state, archive_job_id, max_upload_bytes, max_items,
       created_by_account_id, created_at, updated_at
FROM albums WHERE space_id = ? AND deleted_at IS NULL ORDER BY created_at DESC,sequence DESC
`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Album
	for rows.Next() {
		a, err := scanAlbum(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAlbum loads by id.
func (s *Store) GetAlbum(ctx context.Context, albumID string) (Album, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, space_id, title, description, archive_state, archive_job_id, max_upload_bytes, max_items,
       created_by_account_id, created_at, updated_at
FROM albums WHERE id = ? AND deleted_at IS NULL
`, albumID)
	a, err := scanAlbum(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Album{}, ErrNotFound
	}
	return a, err
}

// Recheck space visibility at the write, even after HTTP authorization.
const activeAlbumSpace = "EXISTS (SELECT 1 FROM spaces WHERE id=albums.space_id AND deleted_at IS NULL)"

// UpdateAlbum updates title/description.
func (s *Store) UpdateAlbum(ctx context.Context, albumID, title, description string) (Album, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Album{}, validation.Error("title required")
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE albums SET title = ?, description = ?, updated_at = datetime('now') WHERE id = ? AND archive_state='hot' AND deleted_at IS NULL AND `+activeAlbumSpace, title, strings.TrimSpace(description), albumID)
	if err != nil {
		return Album{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Album{}, err
	}
	if n == 0 {
		if _, err := s.GetAlbum(ctx, albumID); err != nil {
			return Album{}, err
		}
		return Album{}, ErrForbiddenEdit
	}
	return s.GetAlbum(ctx, albumID)
}

// DeleteAlbum hides an editable album and its media without orphaning history.
func (s *Store) DeleteAlbum(ctx context.Context, albumID string) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE albums SET deleted_at=datetime('now'), updated_at=datetime('now')
WHERE id=? AND archive_state='hot' AND deleted_at IS NULL AND `+activeAlbumSpace, albumID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			var exists bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM albums WHERE id=? AND deleted_at IS NULL)", albumID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrNotFound
			}
			return ErrForbiddenEdit
		}
		_, err = tx.ExecContext(ctx, `UPDATE media SET deleted_with_album=1, deleted_at=datetime('now') WHERE album_id=? AND deleted_at IS NULL`, albumID)
		return err
	})
}

func scanAlbum(row scannable) (Album, error) {
	var album Album
	var jobID sql.NullString
	err := row.Scan(&album.ID, &album.SpaceID, &album.Title, &album.Description,
		&album.ArchiveState, &jobID, &album.MaxUploadBytes, &album.MaxItems,
		&album.CreatedByAccountID, database.Time(&album.CreatedAt), database.Time(&album.UpdatedAt))
	if err != nil {
		return Album{}, err
	}
	album.ArchiveJobID = jobID.String
	return album, nil
}
