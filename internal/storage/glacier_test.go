package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/config"
)

func TestFilesystemDefaultWithBucket(t *testing.T) {
	store, _, err := NewFromConfig(config.Config{StoragePath: t.TempDir(), S3Bucket: "family", S3AccessKeyID: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.(*FSStore); !ok {
		t.Fatalf("unexpected default %T", store)
	}
}

func testBucket(t *testing.T, h http.HandlerFunc) *S3Store {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	store, err := NewS3Store(t.Context(), config.Config{S3Region: "us-east-1", S3Endpoint: server.URL, S3Bucket: "family", S3AccessKeyID: "test", S3SecretAccessKey: "test-secret", S3SessionToken: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestReconcileOriginal(t *testing.T) {
	for _, tc := range []struct {
		class, restore, target, method, want string
		conflict                             bool
	}{
		{"", "", ClassGlacier, "PUT", ClassGlacier, false},
		{ClassGlacier, "", ClassGlacier, "", ClassGlacier, false},
		{ClassGlacier, "", ClassStandard, "POST", ClassGlacier, false},
		{ClassDeepArchive, "", ClassStandard, "POST", ClassDeepArchive, true},
		{ClassGlacier, `ongoing-request="true"`, ClassStandard, "", ClassGlacier, false},
		{ClassGlacier, `ongoing-request="false", expiry-date="Fri, 21 Dec 2035 00:00:00 GMT"`, ClassStandard, "PUT", ClassStandard, false},
		{ClassInstant, "", ClassStandard, "PUT", ClassStandard, false},
		{"", "", ClassStandard, "", ClassStandard, false},
	} {
		t.Run(tc.class+tc.restore+tc.target, func(t *testing.T) {
			writes := make(chan string, 8)
			store := testBucket(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/family/path/a b" || r.Header.Get("Authorization") == "" || r.Header.Get("X-Amz-Security-Token") != "test-token" {
					t.Error("unsigned or unexpected path", r.URL)
				}
				if r.Method == "HEAD" {
					w.Header().Set("ETag", `"source"`)
					if tc.class != "" {
						w.Header().Set("X-Amz-Storage-Class", tc.class)
					}
					if tc.restore != "" {
						w.Header().Set("X-Amz-Restore", tc.restore)
					}
					return
				}
				writes <- r.Method
				if r.Method == "PUT" {
					if r.Header.Get("X-Amz-Copy-Source") != "family/path/a%20b" || r.Header.Get("X-Amz-Copy-Source-If-Match") != `"source"` || r.Header.Get("X-Amz-Storage-Class") != tc.target {
						t.Error("incorrect conditional copy")
					}
					io.WriteString(w, "<CopyObjectResult><ETag>new</ETag></CopyObjectResult>")
				} else {
					data, _ := io.ReadAll(r.Body)
					if !r.URL.Query().Has("restore") || !strings.Contains(string(data), "<Days>7</Days>") {
						t.Error("bad restore request")
					}
					if tc.conflict {
						w.WriteHeader(409)
						io.WriteString(w, "<Error><Code>RestoreAlreadyInProgress</Code></Error>")
						return
					}
					w.WriteHeader(202)
				}
			})
			got, err := store.ReconcileOriginal(context.Background(), "path/a b", tc.target)
			if err != nil || got != tc.want {
				t.Fatal(got, err)
			}
			var method string
			select {
			case method = <-writes:
			default:
			}
			if method != tc.method || len(writes) != 0 {
				t.Fatal(method, tc.method)
			}
		})
	}
}
func TestRejectInvalidS3Config(t *testing.T) {
	for _, cfg := range []config.Config{{S3AccessKeyID: "id"}, {S3SessionToken: "token"}, {S3Endpoint: "http://example.org"}, {GlacierStorageClass: "STANDARD"}, {MaxUploadBytes: 6 << 30}} {
		cfg.S3Bucket = "family"
		if _, err := NewS3Store(t.Context(), cfg); err == nil {
			t.Fatal("accepted invalid settings")
		}
	}
}
