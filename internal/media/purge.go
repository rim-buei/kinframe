package media

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	database "github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/validation"
)

// Queue exact stored keys, including those of media moved between albums.
// The queue and the removal of restore metadata commit together.
func removeMedia(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	ids := "SELECT id FROM media WHERE " + where
	for _, query := range []string{
		"INSERT INTO object_cleanup(object_key) SELECT original_key FROM media WHERE " + where,
		"INSERT INTO object_cleanup(object_key) SELECT object_key FROM media_derivatives WHERE media_id IN (" + ids + ")",
		"DELETE FROM media_derivatives WHERE media_id IN (" + ids + ")",
		"DELETE FROM media WHERE " + where,
	} {
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) PurgeMedia(ctx context.Context, spaceID string, ids []string) error {
	if len(ids) == 0 || len(ids) > DefaultPageSize {
		return validation.Error("Select items from one page to delete.")
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		const where = `space_id=? AND id IN (SELECT value FROM json_each(?)) AND deleted_at IS NOT NULL AND deleted_with_album=0
 AND EXISTS (SELECT 1 FROM albums WHERE id=media.album_id AND space_id=media.space_id AND deleted_at IS NULL AND archive_state='hot' AND ` + activeAlbumSpace + `)`
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM media WHERE "+where, spaceID, string(raw)).Scan(&count); err != nil {
			return err
		}
		if count != len(ids) {
			return ErrNotFound
		}
		return removeMedia(ctx, tx, where, spaceID, string(raw))
	})
}

func (s *Store) PurgeAlbum(ctx context.Context, spaceID, albumID string) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		return purgeAlbum(ctx, tx, spaceID, albumID)
	})
}

func purgeAlbum(ctx context.Context, tx *sql.Tx, spaceID, albumID string) error {
	var eligible bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM albums WHERE id=? AND space_id=?
 AND archive_state='hot' AND deleted_at IS NOT NULL AND `+activeAlbumSpace+`
 AND NOT EXISTS(SELECT 1 FROM media WHERE album_id=albums.id AND (deleted_at IS NULL OR space_id<>albums.space_id))
 AND NOT EXISTS(SELECT 1 FROM jobs WHERE album_id=albums.id AND status IN ('running','queued')))`, albumID, spaceID).Scan(&eligible)
	if err != nil {
		return err
	}
	if !eligible {
		return ErrNotFound
	}
	if err := removeMedia(ctx, tx, "album_id=?", albumID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM jobs WHERE album_id=?", albumID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM albums WHERE id=?", albumID)
	return err
}

// ExpireTrash processes a bounded number of entries per pass. Check expiry
// and remove rows in one SQLite snapshot so a concurrent restore wins or fails.
func (s *Store) ExpireTrash(ctx context.Context, days int) error {
	if days <= 0 {
		return nil
	}
	age := fmt.Sprintf("-%d days", days)
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		var album, space string
		err := tx.QueryRowContext(ctx, `SELECT a.id,a.space_id FROM albums a JOIN spaces s ON s.id=a.space_id
 WHERE s.deleted_at IS NULL AND a.archive_state='hot' AND a.deleted_at<=datetime('now',?)
 AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.album_id=a.id AND j.status IN ('running','queued'))
 AND NOT EXISTS(SELECT 1 FROM media m WHERE m.album_id=a.id AND (m.deleted_at IS NULL OR m.deleted_at>datetime('now',?)))
 ORDER BY a.deleted_at LIMIT 1`, age, age).Scan(&album, &space)
		if err == nil {
			if err := purgeAlbum(ctx, tx, space, album); err != nil {
				return err
			}
		} else if err != sql.ErrNoRows {
			return err
		}
		// Freeze the batch before writing. The retention boundary can move
		// between statements even within the same database transaction.
		var ids string
		err = tx.QueryRowContext(ctx, `SELECT json_group_array(id) FROM (SELECT m.id FROM media m JOIN albums a ON m.album_id=a.id AND m.space_id=a.space_id
 JOIN spaces s ON s.id=a.space_id WHERE m.deleted_at<=datetime('now',?) AND m.deleted_with_album=0
 AND a.deleted_at IS NULL AND a.archive_state='hot' AND s.deleted_at IS NULL ORDER BY m.deleted_at, m.id LIMIT ?)`, age, DefaultPageSize).Scan(&ids)
		if err != nil || ids == "[]" {
			return err
		}
		return removeMedia(ctx, tx, "id IN (SELECT value FROM json_each(?))", ids)
	})
}

// CleanupObjects retries interrupted or failed deletes. Storage deletes are
// idempotent, including when a worker exits before acknowledging success.
func (s *Store) CleanupObjects(ctx context.Context) error {
	for i := 0; i < 64; i++ {
		var key string
		err := s.db.QueryRowContext(ctx, `SELECT object_key FROM object_cleanup WHERE retry_at<=datetime('now') ORDER BY retry_at LIMIT 1`).Scan(&key)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.objects.Delete(ctx, key); err != nil {
			if _, retryErr := s.db.ExecContext(ctx, `UPDATE object_cleanup SET retry_at=datetime('now','+5 minutes') WHERE object_key=?`, key); retryErr != nil {
				return retryErr
			}
			return err
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM object_cleanup WHERE object_key=?", key); err != nil {
			return err
		}
	}
	return nil
}

// PurgeSpace keeps ownership, typed confirmation and object cleanup in the
// same transaction. Queued archive jobs must finish before permanent removal.
func (s *Store) PurgeSpace(ctx context.Context, id, account, slug string) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		var allowed, busy bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM spaces s JOIN memberships m ON s.id=m.space_id
 WHERE s.id=? AND s.slug=? AND s.deleted_at IS NOT NULL AND m.account_id=? AND m.role='owner'),
 EXISTS(SELECT 1 FROM jobs WHERE space_id=? AND status IN ('queued','running'))`, id, slug, account, id).Scan(&allowed, &busy)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrNotFound
		}
		if busy {
			return validation.Error("Wait for archive and restore jobs to finish before deleting this space.")
		}
		if err := removeMedia(ctx, tx, "space_id=? AND album_id IN (SELECT id FROM albums WHERE space_id=?)", id, id); err != nil {
			return err
		}
		for _, table := range []string{"jobs", "albums", "invite_links", "memberships", "space_settings"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE space_id=?", id); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM spaces WHERE id=?", id)
		return err
	})
}
