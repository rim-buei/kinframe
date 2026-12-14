package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadLimits(t *testing.T) {
	for _, key := range []string{"SESSION_TTL_HOURS", "MAX_UPLOAD_BYTES", "TRASH_RETENTION_DAYS", "DEV_FAKE_OIDC"} {
		t.Setenv(key, "")
	}
	defaults, err := Load()
	if err != nil || defaults.SessionTTL != 720*time.Hour || defaults.MaxUploadBytes != 100<<20 || defaults.DevFakeOIDC {
		t.Fatal("incorrect defaults", err)
	}
	for key, values := range map[string][]string{
		"SESSION_TTL_HOURS": {"0", "30d", "3000000"},
		"MAX_UPLOAD_BYTES":  {"-1", "0", "100MiB", "9223372036854775807"},
		"DEV_FAKE_OIDC":     {"maybe"},
	} {
		t.Run(key, func(t *testing.T) {
			for _, value := range values {
				t.Setenv(key, value)
				if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
					t.Errorf("expected error naming %s for %q: %v", key, value, err)
				}
			}
		})
	}
}
