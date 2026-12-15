// Package storage supports local files and optional S3 storage.
package storage

import (
	"context"
	"io"
	"time"
)

// ObjectStore is the S3-facing interface used by app and worker.
type ObjectStore interface {
	PresignPut(ctx context.Context, key string, contentType string, expiry time.Duration) (url string, err error)
	PresignGet(ctx context.Context, key string, expiry time.Duration) (url string, err error)
	Put(ctx context.Context, key string, body io.Reader, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	// TransitionStorageClass moves an object between hot and archive classes.
	TransitionStorageClass(ctx context.Context, key string, storageClass string) error
	// RestoreObject starts a Glacier restore. Remote restores may require polling for completion.
	RestoreObject(ctx context.Context, key string, days int, tier string) error
}
