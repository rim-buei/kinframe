package storage

import (
	"net/http"
	"testing"

	"github.com/aws/smithy-go"
)

func TestUploadMissing(t *testing.T) {
	const key = "incoming/A-test/M-test"
	for _, tc := range []struct {
		name, code, contents string
		list, denied, absent bool
	}{
		{"missing", "NoSuchKey", "", false, false, true},
		{"transient", "SlowDown", "", false, false, false},
		{"confirmed missing", "AccessDenied", "", true, false, true},
		{"read denied", "AccessDenied", "<Contents><Key>" + key + "</Key></Contents>", true, false, false},
		{"list denied", "AccessDenied", "", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := testBucket(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if !tc.list || q.Get("list-type") != "2" || q.Get("prefix") != key || q.Get("max-keys") != "1" {
					t.Errorf("unexpected list %s", r.URL)
				}
				if tc.denied {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.Write([]byte("<ListBucketResult><IsTruncated>false</IsTruncated>" + tc.contents + "</ListBucketResult>"))
			})
			missing, err := store.UploadMissing(t.Context(), key, &smithy.GenericAPIError{Code: tc.code})
			if missing != tc.absent || (err == nil) != tc.absent {
				t.Fatalf("missing=%v err=%v", missing, err)
			}
		})
	}
}
