package storage

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/rim-buei/kinframe/internal/config"
)

// S3Store is the production object store (including Glacier Flexible Retrieval).
type S3Store struct {
	client *s3.Client
	bucket string
}

// NewS3Store builds an S3 client from config (supports custom endpoints / MinIO).
func NewS3Store(ctx context.Context, cfg config.Config) (*S3Store, error) {
	if cfg.S3Bucket == "" {
		return nil, fmt.Errorf("S3_BUCKET required")
	}
	if (cfg.S3AccessKeyID == "") != (cfg.S3SecretAccessKey == "") || cfg.S3SessionToken != "" && cfg.S3AccessKeyID == "" {
		return nil, fmt.Errorf("set both S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY for explicit credentials")
	}
	if cfg.GlacierStorageClass != "" && !archiveClass(cfg.GlacierStorageClass) {
		return nil, fmt.Errorf("GLACIER_STORAGE_CLASS must be GLACIER, DEEP_ARCHIVE or GLACIER_IR")
	}
	if cfg.MaxUploadBytes > 5<<30 {
		return nil, fmt.Errorf("S3 backend requires MAX_UPLOAD_BYTES <= 5368709120 for single-copy transitions")
	}
	if cfg.S3Endpoint != "" {
		u, err := url.Parse(cfg.S3Endpoint)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()))) {
			return nil, fmt.Errorf("S3_ENDPOINT must use HTTPS or loopback HTTP and contain no credentials, query or fragment")
		}
	}
	var opts []func(*awsconfig.LoadOptions) error
	opts = append(opts, awsconfig.WithRegion(cfg.S3Region))
	if cfg.S3AccessKeyID != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			cfg.S3AccessKeyID, cfg.S3SecretAccessKey, cfg.S3SessionToken,
		)))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, err
	}
	if cfg.S3RoleARN != "" {
		role, err := arn.Parse(cfg.S3RoleARN)
		if err != nil || role.Service != "iam" || role.Region != "" || role.AccountID == "" || !strings.HasPrefix(role.Resource, "role/") || strings.HasSuffix(role.Resource, "/") {
			return nil, fmt.Errorf("S3_ROLE_ARN must be an IAM role ARN")
		}
		// Build STS with the source credentials before replacing the S3 provider.
		provider := stscreds.NewAssumeRoleProvider(sts.NewFromConfig(awsCfg), cfg.S3RoleARN, func(o *stscreds.AssumeRoleOptions) { o.RoleSessionName = "kinframe" })
		awsCfg.Credentials = aws.NewCredentialsCache(provider, func(o *aws.CredentialsCacheOptions) { o.ExpiryWindow = time.Minute })
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if cfg.S3Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.S3Endpoint)
			o.UsePathStyle = true
		}
	})
	return &S3Store{client: client, bucket: cfg.S3Bucket}, nil
}

// CheckBucket verifies the configured destination before accepting traffic.
func (s *S3Store) CheckBucket(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	return err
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
	if out.ContentLength != nil && out.ETag != nil {
		return &s3Reader{ctx: ctx, store: s, key: key, etag: out.ETag, body: out.Body, size: *out.ContentLength}, nil
	}
	return out.Body, nil
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	return err
}

func (s *S3Store) PresignPut(ctx context.Context, key, contentType string, expiry time.Duration) (string, error) {
	ps := s3.NewPresignClient(s.client)
	in := &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}
	if contentType != "" {
		in.ContentType = aws.String(contentType)
	}
	out, err := ps.PresignPutObject(ctx, in, s3.WithPresignExpires(expiry))
	if err != nil {
		return "", err
	}
	return out.URL, nil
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

// TransitionStorageClass copies the object onto itself with a new storage class
// (used for hot → Glacier Flexible Retrieval and restore completion → Standard).
func (s *S3Store) TransitionStorageClass(ctx context.Context, key string, storageClass string) error {
	return s.copyClass(ctx, key, types.StorageClass(strings.ToUpper(storageClass)), nil)
}

func (s *S3Store) copyClass(ctx context.Context, key string, class types.StorageClass, etag *string) error {
	_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:            aws.String(s.bucket),
		Key:               aws.String(key),
		CopySource:        aws.String((&url.URL{Path: s.bucket + "/" + key}).EscapedPath()),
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
