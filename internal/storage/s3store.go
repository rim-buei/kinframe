package storage

import (
	"context"
	"io"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// S3Store is the production object store (including Glacier Flexible Retrieval).
type S3Store struct {
	client *s3.Client
	bucket string
}

func NewS3Store(client *s3.Client, bucket string) *S3Store {
	return &S3Store{client: client, bucket: bucket}
}

func (s *S3Store) Put(ctx context.Context, key string, body io.Reader, contentType string) error {
	in := &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
		Body:   body,
	}
	if contentType != "" {
		in.ContentType = aws.String(contentType)
	}
	_, err := s.client.PutObject(ctx, in)
	return err
}

func (s *S3Store) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if hasCode(err, "InvalidObjectState") {
			return nil, ErrObjectArchived
		}
		return nil, err
	}
	return out.Body, nil
}

// A prefix-restricted ListBucket grant can still leave GetObject returning
// AccessDenied for absent keys. Never infer absence from a 403 alone.
func (s *S3Store) UploadMissing(ctx context.Context, key string, getErr error) (bool, error) {
	if hasCode(getErr, "NoSuchKey") {
		return true, nil
	}
	if !hasCode(getErr, "AccessDenied") {
		return false, getErr
	}
	out, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: &s.bucket, Prefix: &key, MaxKeys: aws.Int32(1),
	})
	if err != nil {
		return false, err
	}
	if len(out.Contents) == 0 && !aws.ToBool(out.IsTruncated) {
		return true, nil
	}
	return false, getErr
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	return err
}

func (s *S3Store) PresignGet(ctx context.Context, key string, expiry time.Duration) (string, error) {
	ps := s3.NewPresignClient(s.client)
	out, err := ps.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expiry))
	if err != nil {
		return "", err
	}
	return out.URL, nil
}

// Copy creates an independent Standard object, including the source metadata.
func (s *S3Store) Copy(ctx context.Context, source, target string) error {
	return s.copyObject(ctx, source, target, types.StorageClassStandard, nil)
}

func (s *S3Store) copyObject(ctx context.Context, source, key string, class types.StorageClass, etag *string) error {
	_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:            aws.String(s.bucket),
		Key:               aws.String(key),
		CopySource:        aws.String((&url.URL{Path: s.bucket + "/" + source}).EscapedPath()),
		CopySourceIfMatch: etag,
		StorageClass:      class,
		MetadataDirective: types.MetadataDirectiveCopy,
	})
	return err
}

// RestoreObject starts a Glacier restore (Flexible Retrieval Standard tier by default).
func (s *S3Store) RestoreObject(ctx context.Context, key string, days int, tier string) error {
	if days <= 0 {
		days = 7
	}
	if tier == "" {
		tier = "Standard"
	}
	_, err := s.client.RestoreObject(ctx, &s3.RestoreObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
		RestoreRequest: &types.RestoreRequest{
			Days: aws.Int32(int32(days)),
			GlacierJobParameters: &types.GlacierJobParameters{
				Tier: types.Tier(tier),
			},
		},
	})
	return err
}
