//go:build !kinframe_cloud

// Package db opens SQLite (WAL) and initializes empty databases.
package db

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// SchemaVersion identifies the first production database format.
const SchemaVersion = 1
const ApplicationID = 0x4b494e46 // KINF

// Compare tokens, preserving quoted values and significant operators.
var tokens = regexp.MustCompile("'(?:''|[^'])*'|\"(?:\"\"|[^\"])*\"|--[^\n]*|[a-zA-Z0-9_]+|[^[:space:]]")

func definitionTokens(sql string) []string {
	return slices.DeleteFunc(tokens.FindAllString(sql, -1), func(t string) bool { return len(t) >= 2 && t[:2] == "--" })
}

//go:embed schema.sql
var schema string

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
	if err := enableWAL(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Serialize first startup across the app and worker. Never apply DDL to an
// existing installation, even if a table or index is missing.
func initialize(db *sql.DB, bucket, endpoint string) error {
	backend := "fs"
	if bucket != "" {
		backend = "s3"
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
	var appID int
	if err := db.QueryRow("PRAGMA application_id").Scan(&appID); err != nil {
		return err
	}
	if (actual == "" && appID != 0) || (actual != "" && appID != ApplicationID) {
		return fmt.Errorf("incompatible database application ID: %d", appID)
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if actual == "" && version != 0 || actual != "" && version != SchemaVersion {
		return fmt.Errorf("incompatible database schema version %d: use the matching kinframe build", version)
	}
	if actual == "" {
		if _, err := db.Exec(schema); err != nil {
			return err
		}
	} else {
		// Compare SQLite's own normalized definitions with a clean installation.
		reference, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			return err
		}
		defer reference.Close()
		if _, err = reference.Exec(schema); err != nil {
			return err
		}
		var expected string
		if err = reference.QueryRow(definitions).Scan(&expected); err != nil {
			return err
		}
		if !slices.Equal(definitionTokens(actual), definitionTokens(expected)) {
			return fmt.Errorf("incompatible database schema: use a fresh database or the matching kinframe build")
		}
	}
	if actual == "" {
		if _, err := db.Exec("INSERT INTO storage_destination VALUES(1,?,?,?)", backend, bucket, endpoint); err != nil {
			return err
		}
	}
	var matches bool
	if err := db.QueryRow("SELECT backend=? AND bucket=? AND endpoint=? FROM storage_destination WHERE id=1", backend, bucket, endpoint).Scan(&matches); err != nil {
		return err
	}
	if !matches {
		return fmt.Errorf("storage backend, bucket or endpoint differs from this database's destination")
	}
	_, err := db.Exec("COMMIT")
	return err
}

// Switching journal mode may report SQLITE_BUSY immediately while a second
// process is still initializing. Retry only this operation and bound the wait.
func enableWAL(db *sql.DB) error {
	deadline := time.Now().Add(10 * time.Second)
	for delay := 10 * time.Millisecond; ; {
		_, err := db.Exec("PRAGMA journal_mode=WAL")
		var sqlErr *sqlite.Error
		if !errors.As(err, &sqlErr) || sqlErr.Code()&255 != sqlite3.SQLITE_BUSY || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		delay = min(delay*2, 250*time.Millisecond)
	}
}
