package config

import (
	"strings"
	"testing"
)

func TestValidateAuth(t *testing.T) {
	key := strings.Repeat("x", 32)
	for _, tc := range []struct {
		base, secret string
		fake, valid  bool
	}{
		{"http://localhost:8080", "dev-only-secret", true, true},
		{"http://127.0.0.1:8080", "dev-only-secret", true, true},
		{"http://[::1]:8080", "dev-only-secret", true, true},
		{"https://photos.example.org", key, false, true},
		{"https://photos.example.org", key, true, false},
		{"https://photos.example.org", "dev-only-secret", false, false},
		{"http://photos.example.org", key, false, false},
		{"https://photos.example.org/family/photos", key, false, true},
		{"https://photos.example.org/../photos", key, false, false},
		{"https://photos.example.org/a%2Fb", key, false, false},
		{"https://photos.example.org", "change-me-to-a-long-random-string", false, false},
		{"http://localhost:8080", "", false, false},
	} {
		c := Config{PublicBaseURL: tc.base, SessionSecret: tc.secret, DevFakeOIDC: tc.fake}
		if err := c.ValidateAuth(); (err == nil) != tc.valid {
			t.Errorf("base %s fake=%t valid=%t: %v", tc.base, tc.fake, tc.valid, err)
		}
	}
}
