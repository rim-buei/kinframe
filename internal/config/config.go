// Package config loads instance settings from the environment.
package config

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

// Config holds runtime settings for app and worker.
type Config struct {
	DataDir, UploadsDir, RuntimeDir, CacheDir, TempDir string
	Location                                           *time.Location
	MinFreeBytes                                       int64
	TrustCaddy                                         bool
	AdminEmail                                         string
	RegistrationMode                                   string
	SpaceCreationMode                                  string
	HTTPAddr                                           string
	DatabasePath                                       string
	PublicBaseURL                                      string
	MaxUploadBytes                                     int64
	TrashRetentionDays                                 int
	ThemesDir                                          string

	// Session cookie sealing (AES-GCM). Required for login sessions.
	SessionSecret string
	SessionTTL    time.Duration

	// Object storage: fs (local) or optional s3. See STORAGE_BACKEND.
	StorageBackend string
	StoragePath    string // filesystem root when backend=fs

	// S3 / Glacier settings.
	S3Endpoint          string
	S3Region            string
	S3Bucket            string
	S3RoleARN           string
	S3AccessKeyID       string
	S3SecretAccessKey   string
	S3SessionToken      string
	GlacierStorageClass string

	// OIDC — each self-host operator supplies their own client credentials.
	GoogleClientID     string
	GoogleClientSecret string

	// DevFakeOIDC enables a local-only fake IdP for smoke tests (never in production).
	DevFakeOIDC bool
}

// Load reads configuration from environment variables with sensible defaults.
func Load() (Config, error) {
	ttlHours, err := envInteger("SESSION_TTL_HOURS", 720, 1, math.MaxInt64/int64(time.Hour))
	if err != nil {
		return Config{}, err
	}
	retentionDays, err := envInteger("TRASH_RETENTION_DAYS", 0, 0, 36500)
	if err != nil {
		return Config{}, err
	}
	// Upload readers need one extra byte to detect oversized requests.
	uploadBytes, err := envInteger("MAX_UPLOAD_BYTES", 100<<20, 1, math.MaxInt64-1)
	if err != nil {
		return Config{}, err
	}
	fakeOIDC, err := envBool("DEV_FAKE_OIDC")
	if err != nil {
		return Config{}, err
	}

	trustCaddy, err := envBool("TRUST_CADDY")
	if err != nil {
		return Config{}, err
	}
	minimum, err := envInteger("MIN_FREE_BYTES", 0, 0, math.MaxInt64)
	if err != nil {
		return Config{}, err
	}
	location, err := time.LoadLocation(getenv("TIMEZONE", "UTC"))
	if err != nil {
		return Config{}, fmt.Errorf("TIMEZONE: %w", err)
	}
	backend := strings.ToLower(strings.TrimSpace(getenv("STORAGE_BACKEND", "fs")))
	if backend != "fs" && backend != "s3" {
		return Config{}, fmt.Errorf("STORAGE_BACKEND must be fs or s3")
	}
	data := filepath.Clean(getenv("DATA_DIR", "./data"))
	cfg := Config{
		DataDir:             data,
		UploadsDir:          filepath.Join(data, "uploads"),
		RuntimeDir:          filepath.Join(data, "runtime"),
		TempDir:             filepath.Join(data, "tmp"),
		CacheDir:            filepath.Join(data, "cache"),
		Location:            location,
		MinFreeBytes:        minimum,
		TrustCaddy:          trustCaddy,
		AdminEmail:          strings.TrimSpace(os.Getenv("ADMIN_EMAIL")),
		RegistrationMode:    getenv("REGISTRATION_MODE", "open"),
		SpaceCreationMode:   getenv("SPACE_CREATION_MODE", "all"),
		TrashRetentionDays:  int(retentionDays),
		HTTPAddr:            getenv("HTTP_ADDR", ":8080"),
		DatabasePath:        getenv("DATABASE_PATH", filepath.Join(data, "db", "kinframe.db")),
		PublicBaseURL:       strings.TrimRight(getenv("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		MaxUploadBytes:      uploadBytes,
		ThemesDir:           getenv("THEMES_DIR", "/themes"),
		SessionSecret:       os.Getenv("SESSION_SECRET"),
		SessionTTL:          time.Duration(ttlHours) * time.Hour,
		StorageBackend:      backend,
		StoragePath:         getenv("STORAGE_PATH", filepath.Join(data, "objects")),
		S3Endpoint:          os.Getenv("S3_ENDPOINT"),
		S3Region:            getenv("S3_REGION", "us-east-1"),
		S3Bucket:            os.Getenv("S3_BUCKET"),
		S3RoleARN:           os.Getenv("S3_ROLE_ARN"),
		S3AccessKeyID:       os.Getenv("S3_ACCESS_KEY_ID"),
		S3SecretAccessKey:   os.Getenv("S3_SECRET_ACCESS_KEY"),
		S3SessionToken:      os.Getenv("S3_SESSION_TOKEN"),
		GlacierStorageClass: getenv("GLACIER_STORAGE_CLASS", "GLACIER"), // Glacier Flexible Retrieval
		GoogleClientID:      os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret:  os.Getenv("GOOGLE_CLIENT_SECRET"),
		DevFakeOIDC:         fakeOIDC,
	}
	return cfg, nil
}

// CookieSecure reports whether session cookies should set the Secure flag
// (true when PUBLIC_BASE_URL is https).
func (c Config) CookieSecure() bool {
	return strings.HasPrefix(strings.ToLower(c.PublicBaseURL), "https://")
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInteger(key string, fallback, minimum, maximum int64) (int64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < minimum || value > maximum {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", key, minimum, maximum)
	}
	return value, nil
}

func envBool(key string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true, nil
	case "", "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s must be a boolean (use 0 or 1)", key)
	}
}
