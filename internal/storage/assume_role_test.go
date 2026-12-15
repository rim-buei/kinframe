package storage

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rim-buei/kinframe/internal/config"
)

func TestAssumeRole(t *testing.T) {
	const role = "arn:aws:iam::123456789012:role/family/kinframe"
	var calls, heads atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.FormValue("Action") != "AssumeRole" || r.FormValue("RoleArn") != role || !strings.Contains(r.Header.Get("Authorization"), "Credential=source/") {
			t.Error("unexpected STS request")
		}
		if n > 2 {
			w.WriteHeader(403)
			return
		}
		expiry := time.Now().Add(time.Hour)
		if n == 1 {
			expiry = time.Now().Add(10 * time.Second)
		}
		w.Header().Set("Content-Type", "text/xml")
		fmt.Fprintf(w, "<AssumeRoleResponse><AssumeRoleResult><Credentials><AccessKeyId>temporary%d</AccessKeyId><SecretAccessKey>secret</SecretAccessKey><SessionToken>token</SessionToken><Expiration>%s</Expiration></Credentials></AssumeRoleResult></AssumeRoleResponse>", n, expiry.UTC().Format(time.RFC3339))
	}))
	defer issuer.Close()
	t.Setenv("AWS_ENDPOINT_URL_STS", issuer.URL)
	t.Setenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS", "false")
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		heads.Add(1)
		if !strings.Contains(r.Header.Get("Authorization"), fmt.Sprintf("Credential=temporary%d/", calls.Load())) || r.Header.Get("X-Amz-Security-Token") != "token" {
			t.Error("not signed with assumed role")
		}
	}))
	defer bucket.Close()
	cfg := config.Config{S3Bucket: "family", S3Region: "us-east-1", S3Endpoint: bucket.URL, S3RoleARN: role, S3AccessKeyID: "source", S3SecretAccessKey: "source-secret"}
	store, err := NewS3Store(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := store.CheckBucket(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 || heads.Load() != 3 {
		t.Fatal("unexpected refresh or cache behavior", calls.Load(), heads.Load())
	}
	cfg.StorageBackend = "s3"
	if _, _, err := NewFromConfig(cfg); err == nil || heads.Load() != 3 {
		t.Fatal("expected startup failure without credential fallback")
	}
	cfg.S3RoleARN = "arn:aws:iam::123456789012:user/example"
	if _, err := NewS3Store(t.Context(), cfg); err == nil {
		t.Fatal("accepted user ARN")
	}
}
