package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rim-buei/kinframe/internal/config"
)

// NewFromConfig selects the object store backend.
//
//	STORAGE_BACKEND=fs (default) → filesystem at STORAGE_PATH
//	STORAGE_BACKEND=s3 → AWS S3 (Glacier Flexible Retrieval supported)
//	STORAGE_BACKEND=stub → explicit no-op stub
func NewFromConfig(cfg config.Config) (ObjectStore, string, error) {
	backend := strings.ToLower(strings.TrimSpace(cfg.StorageBackend))
	switch backend {
	case "", "fs", "filesystem", "local":
		path := cfg.StoragePath
		if path == "" {
			path = "./data/objects"
		}
		store, err := NewFSStore(path)
		if err != nil {
			return nil, "", err
		}
		return store, "fs:" + path, nil
	case "stub":
		return StubStore{}, "stub", nil
	case "s3":
		if cfg.S3Bucket == "" {
			return nil, "", fmt.Errorf("STORAGE_BACKEND=s3 requires S3_BUCKET")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		store, err := NewS3Store(ctx, cfg)
		if err != nil {
			return nil, "", err
		}
		if err := store.CheckBucket(ctx); err != nil {
			return nil, "", fmt.Errorf("check S3 bucket: %w", err)
		}
		return store, "s3:" + cfg.S3Bucket, nil
	default:
		return nil, "", fmt.Errorf("unknown STORAGE_BACKEND %q (want fs|stub|s3)", backend)
	}
}
