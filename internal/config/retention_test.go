package config

import "testing"

func TestTrashRetentionDays(t *testing.T) {
	for _, v := range []string{"-1", "30d", "36501"} {
		t.Setenv("TRASH_RETENTION_DAYS", v)
		if _, err := Load(); err == nil {
			t.Fatal(v)
		}
	}
	for v, want := range map[string]int{"": 0, "0": 0, "30": 30} {
		t.Setenv("TRASH_RETENTION_DAYS", v)
		c, err := Load()
		if err != nil || c.TrashRetentionDays != want {
			t.Fatal(v, err)
		}
	}
}
