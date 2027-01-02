package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

const (
	ClassDeepArchive = "DEEP_ARCHIVE"
	ClassInstant     = "GLACIER_IR"
)

func archiveClass(class string) bool {
	return class == ClassGlacier || class == ClassDeepArchive || class == ClassInstant
}

func hasCode(err error, code string) bool {
	var api smithy.APIError
	return errors.As(err, &api) && api.ErrorCode() == code
}

// ReconcileOriginal advances one original towards its target. A different
// returned class without an error means that retrieval is still pending.
func (s *S3Store) ReconcileOriginal(ctx context.Context, key, target string) (string, error) {
	if target != ClassStandard && !archiveClass(target) {
		return "", fmt.Errorf("unsupported target class %q", target)
	}
	head, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return "", err
	}
	class := string(head.StorageClass)
	if class == "" {
		class = ClassStandard
	}
	if class == target {
		return class, nil
	}
	if class != ClassStandard {
		if !archiveClass(class) || target != ClassStandard {
			return class, fmt.Errorf("unsupported transition %s to %s", class, target)
		}
		if class != ClassInstant {
			switch strings.SplitN(aws.ToString(head.Restore), ",", 2)[0] {
			case "":
				err = s.RestoreObject(ctx, key, 7, "Standard")
				if hasCode(err, "RestoreAlreadyInProgress") {
					err = nil
				}
				return class, err
			case `ongoing-request="true"`:
				return class, nil
			case `ongoing-request="false"`: // Restored copy is available.
			default:
				return class, errors.New("unexpected S3 restore status")
			}
		}
	}
	if head.ETag == nil {
		return class, errors.New("missing S3 source ETag")
	}
	if err = s.copyObject(ctx, key, key, types.StorageClass(target), head.ETag); err != nil {
		return class, err
	}
	return target, nil
}
