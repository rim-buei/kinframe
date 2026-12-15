package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// PrepareData must run before opening SQLite or creating the object store.
// A previous layout or detached objects require an operator decision.
func (c Config) PrepareData() error {
	if _, err := os.Stat(c.DatabasePath); errors.Is(err, os.ErrNotExist) {
		if _, old := os.Stat(filepath.Join(c.DataDir, "app.db")); old == nil {
			return fmt.Errorf("previous data layout found: use a fresh DATA_DIR or the matching build")
		} else if !errors.Is(old, os.ErrNotExist) {
			return old
		}
		if c.StorageBackend != "s3" {
			dir, err := os.Open(c.StoragePath)
			if err == nil {
				names, readErr := dir.Readdirnames(1)
				dir.Close()
				if len(names) > 0 {
					return fmt.Errorf("objects exist without a database: restore the matching database or use a fresh DATA_DIR")
				}
				if readErr != nil && !errors.Is(readErr, io.EOF) {
					return readErr
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	for _, path := range []string{c.UploadsDir, c.RuntimeDir, c.CacheDir, c.TempDir} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
	}
	return os.Setenv("TMPDIR", c.TempDir)
}
