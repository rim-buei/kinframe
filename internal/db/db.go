// Package db opens SQLite (WAL) and initializes empty databases.
package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

//go:embed s3.sql
var s3Schema string

// Open opens a SQLite database with WAL and a busy timeout.
func Open(path string) (*sql.DB, error) {
	return openDatabase(path, "", "")
}

func OpenS3(path, bucket, endpoint string) (*sql.DB, error) {
	if bucket == "" {
		return nil, fmt.Errorf("missing S3 bucket")
	}
	return openDatabase(path, bucket, endpoint)
}

func openDatabase(path, bucket, endpoint string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	// modernc driver; _pragma query params apply on connect.
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: absolute}
	dsn := uri.String() + "?_pragma=busy_timeout(10000)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // single writer per process; app + worker share volume carefully
	if err := initialize(db, bucket, endpoint); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize SQLite: %w", err)
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Serialize first startup across the app and worker. Never apply DDL to an
// existing installation, even if a table or index is missing.
func initialize(db *sql.DB, bucket, endpoint string) error {
	ddl := schema
	if bucket != "" {
		ddl += "\n" + s3Schema
	}
	if _, err := db.Exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer db.Exec("ROLLBACK")
	const definitions = `SELECT coalesce(group_concat(sql, char(10)), '') FROM
 (SELECT sql FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*' ORDER BY type,name)`
	var actual string
	if err := db.QueryRow(definitions).Scan(&actual); err != nil {
		return err
	}
	if actual == "" {
		if _, err := db.Exec(ddl); err != nil {
			return err
		}
	} else {
		// Compare SQLite's own normalized definitions with a clean installation.
		reference, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			return err
		}
		defer reference.Close()
		if _, err = reference.Exec(ddl); err != nil {
			return err
		}
		var expected string
		if err = reference.QueryRow(definitions).Scan(&expected); err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("incompatible database schema: use a fresh database or the matching kinframe build")
		}
	}
	if bucket != "" {
		if actual == "" {
			if _, err := db.Exec("INSERT INTO s3_destination VALUES (1,?,?)", bucket, endpoint); err != nil {
				return err
			}
		}
		var matches bool
		if err := db.QueryRow("SELECT bucket=? AND endpoint=? FROM s3_destination WHERE id=1", bucket, endpoint).Scan(&matches); err != nil {
			return err
		}
		if !matches {
			return fmt.Errorf("S3 bucket or endpoint differs from this database's destination")
		}
	}
	_, err := db.Exec("COMMIT")
	return err
}
