package space

import (
	"context"
	"database/sql"
	"time"

	database "github.com/rim-buei/kinframe/internal/db"
)

type DeletedSpace struct {
	ID, Name, Slug string
	DeletedAt      time.Time
}

func (s *Store) DeletedSpaces(ctx context.Context, account string) ([]DeletedSpace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id,s.name,s.slug,s.deleted_at FROM spaces s
 JOIN memberships m ON m.space_id=s.id WHERE m.account_id=? AND m.role='owner'
 AND s.deleted_at IS NOT NULL ORDER BY s.deleted_at DESC,s.id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeletedSpace
	for rows.Next() {
		var sp DeletedSpace
		if err := rows.Scan(&sp.ID, &sp.Name, &sp.Slug, database.Time(&sp.DeletedAt)); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

func (s *Store) SoftDeleteSpace(ctx context.Context, id, account string) error {
	return s.changeDeletion(ctx, id, account, false)
}

func (s *Store) RestoreSpace(ctx context.Context, id, account string) error {
	return s.changeDeletion(ctx, id, account, true)
}

func (s *Store) changeDeletion(ctx context.Context, id, account string, restore bool) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		query := "UPDATE spaces SET deleted_at=datetime('now') WHERE deleted_at IS NULL"
		if restore {
			query = "UPDATE spaces SET deleted_at=NULL WHERE deleted_at IS NOT NULL"
		}
		res, err := tx.ExecContext(ctx, query+` AND id=? AND EXISTS (
 SELECT 1 FROM memberships WHERE space_id=spaces.id AND role='owner' AND account_id=?)`, id, account)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		// Also cover spaces deleted before invite revocation was introduced.
		_, err = tx.ExecContext(ctx, "UPDATE invite_links SET revoked_at=datetime('now') WHERE space_id=? AND revoked_at IS NULL", id)
		return err
	})
}
