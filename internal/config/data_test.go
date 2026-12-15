package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataLayout(t *testing.T) {
	root := t.TempDir()
	for key, value := range map[string]string{"DATA_DIR": root, "DATABASE_PATH": "", "STORAGE_PATH": "", "STORAGE_BACKEND": "fs", "TMPDIR": root} {
		t.Setenv(key, value)
	}
	c, err := Load()
	if err != nil || c.DatabasePath != filepath.Join(root, "db", "kinframe.db") {
		t.Fatal(err, c.DatabasePath)
	}
	if err = c.PrepareData(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"uploads", "tmp", "runtime", "cache"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(root, "app.db"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if c.PrepareData() == nil {
		t.Fatal("accepted previous layout")
	}
}
