package storage

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Defer reopening until Read. ServeContent probes the size by seeking to
// the end and back, which should not make any additional network requests.
type s3Reader struct {
	ctx                    context.Context
	store                  *S3Store
	key                    string
	etag                   *string
	body                   io.ReadCloser
	size, offset, position int64
}

func (r *s3Reader) Close() error { return r.body.Close() }

func (r *s3Reader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += r.offset
	case io.SeekEnd:
		offset += r.size
	default:
		return 0, errors.New("invalid seek origin")
	}
	if offset < 0 || offset > r.size {
		return 0, errors.New("invalid object offset")
	}
	r.offset = offset
	return offset, nil
}

func (r *s3Reader) Read(p []byte) (int, error) {
	if r.offset == r.size {
		return 0, io.EOF
	}
	if r.position != r.offset {
		r.body.Close()
		out, err := r.store.client.GetObject(r.ctx, &s3.GetObjectInput{
			Bucket: aws.String(r.store.bucket), Key: aws.String(r.key), IfMatch: r.etag,
			Range: aws.String(fmt.Sprintf("bytes=%d-", r.offset)),
		})
		if err != nil {
			return 0, err
		}
		if aws.ToString(out.ContentRange) != fmt.Sprintf("bytes %d-%d/%d", r.offset, r.size-1, r.size) {
			out.Body.Close()
			return 0, errors.New("unexpected S3 content range")
		}
		r.body = out.Body
		r.position = r.offset
	}
	n, err := r.body.Read(p)
	r.position += int64(n)
	r.offset = r.position
	if err == io.EOF && r.position < r.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}
