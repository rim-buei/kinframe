package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// WithTx commits only if fn succeeds. Use tx for all queries in fn because
// each process has a single SQLite connection.
func WithTx(ctx context.Context, database *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Time scans SQLite datetime text or an RFC3339 timestamp into dst.
func Time(dst *time.Time) sql.Scanner { return timestamp{dst: dst} }

// OptionalTime also accepts SQL NULL.
func OptionalTime(dst **time.Time) sql.Scanner { return timestamp{optional: dst} }

type timestamp struct {
	dst      *time.Time
	optional **time.Time
}

func (t timestamp) Scan(value any) error {
	if value == nil && t.optional != nil {
		*t.optional = nil
		return nil
	}
	raw, ok := value.(string)
	if !ok {
		return fmt.Errorf("expected timestamp text, got %T", value)
	}
	parsed, err := time.Parse(time.DateTime, raw)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			return err
		}
	}
	if t.optional != nil {
		*t.optional = &parsed
	} else {
		*t.dst = parsed
	}
	return nil
}
