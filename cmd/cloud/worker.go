package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
)

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// The scheduled sweep recovers interrupted jobs and missed queue submissions.
func (a *app) sweep(ctx context.Context) error {
	out, err := a.db.Query(ctx, &dynamodb.QueryInput{TableName: &a.table, IndexName: aws.String("DueWork"), KeyConditionExpression: aws.String("#w = :w AND #d <= :t"), ExpressionAttributeNames: map[string]string{"#w": "Work", "#d": "Due"}, ExpressionAttributeValues: attrs{":w": str("pending"), ":t": number(now())}, Limit: aws.Int32(100)})
	if err != nil {
		return err
	}
	var rows []record
	if err = av.UnmarshalListOfMaps(out.Items, &rows); err != nil {
		return err
	}
	for _, r := range rows {
		if err = a.send(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) handleWork(ctx context.Context, event events.SQSEvent) error {
	if len(event.Records) == 0 {
		return a.sweep(ctx)
	}
	for _, msg := range event.Records {
		body := strings.Trim(msg.Body, `"`)
		key, upload := strings.CutPrefix(body, "incoming/")
		pk, sk, ok := strings.Cut(key, "/")
		if !ok {
			return invalid
		}
		r, err := a.get(ctx, pk, sk)
		if errors.Is(err, missing) {
			continue
		}
		if err != nil {
			return err
		}
		if upload && r.State != "uploading" {
			continue
		}
		firstUpload := upload && r.Attempts == 0
		if r.Work != "pending" || (r.Due > now() && !firstUpload) {
			continue
		}
		if r.State == "album-trash" {
			r.State = "deleting"
		}
		if r.State == "trash" {
			r.State = "purging"
		}
		r.Due = now() + 360
		r.Attempts++
		if err = a.save(ctx, r); err != nil {
			return err
		}
		r.Rev++
		original := r
		if err = a.step(ctx, &r); err != nil {
			log.Printf("work %s %s failed: %v", pk, sk, err)
			r = original
			if r.Attempts >= 5 {
				if r.State == "deleting" {
					r.finish("delete-failed")
				} else if r.State == "purging" {
					r.finish("purge-failed")
				} else {
					r.finish("failed")
				}
			} else {
				r.schedule(120)
			}
		} else {
			r.Attempts = 0
		}
		var originals, previews int64
		if r.Accounted != original.Accounted {
			originals, previews = r.Size, r.PreviewBytes
			if !r.Accounted {
				originals, previews = -originals, -previews
			}
		}
		if err = a.commit(ctx, originals, previews, r); err != nil {
			return err
		}
		if r.Work != "" && r.Due <= now() {
			if err = a.send(ctx, r); err != nil {
				return err
			}
		}
	}
	return nil
}
func (a *app) step(ctx context.Context, r *record) error {
	switch r.State {
	case "deleting":
		return a.deleteAlbumPage(ctx, r)
	case "export":
		return a.export(ctx, r)
	case "uploading":
		return a.ingest(ctx, r)
	case "archiving", "restoring":
		return a.transition(ctx, r)
	case "trash", "purging":
		for _, key := range []string{storage.OriginalKey(r.Space, r.SK), storage.ThumbKey(r.Space, r.SK), storage.PreviewKey(r.Space, r.SK)} {
			if err := a.objects.Delete(ctx, key); err != nil {
				return err
			}
		}
		r.Accounted = false
		r.finish("deleted")
		r.Expires = now() + 3600
		return nil
	}
	return invalid
}
func (a *app) ingest(ctx context.Context, r *record) error {
	src, err := a.objects.Get(ctx, "incoming/"+r.PK+"/"+r.SK)
	if err != nil {
		return err
	}
	defer src.Close()
	f, err := os.CreateTemp("", "import-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(src, r.Size+1))
	if err != nil {
		return err
	}
	if n != r.Size || n < 1 || n > 100<<20 {
		return invalid
	}
	th, pr, mime, date, err := media.ProcessFile(ctx, f, n, media.Kind(r.Kind), r.MIME)
	if err != nil {
		return err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return err
	}
	if err = a.objects.Put(ctx, storage.OriginalKey(r.Space, r.SK), f, mime); err != nil {
		return err
	}
	if err = a.objects.Put(ctx, storage.ThumbKey(r.Space, r.SK), bytes.NewReader(th.JPEG), "image/jpeg"); err != nil {
		return err
	}
	if err = a.objects.Put(ctx, storage.PreviewKey(r.Space, r.SK), bytes.NewReader(pr.JPEG), "image/jpeg"); err != nil {
		return err
	}
	r.Accounted = true
	r.PreviewBytes = int64(len(th.JPEG) + len(pr.JPEG))
	r.MIME = mime
	r.Captured = date
	r.SHA256 = fmt.Sprintf("%x", sum.Sum(nil))
	r.finish("ready")
	return nil
}

// Advance a bounded page. Wait for outstanding uploads and Glacier retrievals
// without keeping a Lambda invocation open.
func (a *app) transition(ctx context.Context, r *record) error {
	rows, next, err := a.list(ctx, r.SK, "M-", r.Cursor)
	if err != nil {
		return err
	}
	target, state := storage.ClassStandard, "hot"
	if r.State == "archiving" {
		target = storage.ClassGlacier
		state = "glacier"
	}
	waiting := false
	for _, m := range rows {
		if m.State == "uploading" {
			waiting = true
			continue
		}
		if m.State != "ready" {
			continue
		}
		actual, err := a.objects.ReconcileOriginal(ctx, storage.OriginalKey(r.Space, m.SK), target)
		if err != nil {
			return err
		}
		if actual != target {
			waiting = true
		}
	}
	r.Waiting = r.Waiting || waiting
	if next != "" {
		r.Cursor = next
		r.schedule(0)
		return nil
	}
	if r.Waiting {
		r.Cursor = ""
		r.Waiting = false
		r.schedule(600)
		return nil
	}
	r.finish(state)
	return nil
}
