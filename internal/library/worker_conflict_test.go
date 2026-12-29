package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	d "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Exercise the SDK's actual cancellation decoder and the worker's lease boundary.
func TestImportCommitConflict(t *testing.T) {
	var claims, commits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		if r.Header.Get("X-Amz-Target") == "DynamoDB_20120810.GetItem" {
			fmt.Fprint(w, `{"Item":{"PK":{"S":"A-test"},"SK":{"S":"M-test"},"Space":{"S":"S-test"},"State":{"S":"uploading"},"Rev":{"N":"1"},"Work":{"S":"pending"},"Size":{"N":"42"}}}`)
			return
		}
		var req struct {
			TransactItems []struct {
				Put struct{ Item map[string]map[string]any }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		switch len(req.TransactItems) {
		case 1:
			claims.Add(1)
		case 4:
			item := req.TransactItems[2].Put.Item
			if item["State"]["S"] != "ready" || item["Rev"]["N"] != "3" {
				t.Error("unexpected final media write", item)
			}
			if commits.Add(1) <= 2 {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"__type":"com.amazonaws.dynamodb.v20120810#TransactionCanceledException","CancellationReasons":[{"Code":"TransactionConflict"},{"Code":"TransactionConflict"},{"Code":"None"}]}`)
				return
			}
		default:
			t.Error("unexpected transaction length", len(req.TransactItems))
		}
		fmt.Fprint(w, "{}")
	}))
	defer server.Close()
	a := app{table: "library", db: dynamodb.NewFromConfig(aws.Config{Region: "us-east-1", BaseEndpoint: &server.URL, Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""), Retryer: func() aws.Retryer { return aws.NopRetryer{} }})}
	imports := 0
	err := runTask(t.Context(), &a, "A-test", "M-test", true, func(_ context.Context, m *mediaItem) error {
		imports++
		m.claim = importClaim{metadata: metadata{PK: m.Space, SK: "import-test"}, AlbumID: m.PK, MediaID: m.SK}
		m.Accounted = true
		m.finish(stateReady)
		return nil
	})
	if err != nil || claims.Load() != 1 || imports != 1 || commits.Load() != 3 {
		t.Fatalf("claims=%d imports=%d commits=%d err=%v", claims.Load(), imports, commits.Load(), err)
	}
}

func TestUsageCommitRetryLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conflict := d.CancellationReason{Code: aws.String("TransactionConflict")}
		cancelled := func(reasons ...d.CancellationReason) error {
			return fmt.Errorf("wrapped: %w", &d.TransactionCanceledException{CancellationReasons: reasons})
		}
		for _, tc := range []struct {
			err  error
			want int
		}{
			{cancelled(conflict), 8},
			{cancelled(conflict, d.CancellationReason{Code: aws.String("ConditionalCheckFailed")}), 1},
			{cancelled(conflict, d.CancellationReason{Code: aws.String("ValidationError")}), 1},
			{cancelled(), 1},
			{errors.New("unknown outcome"), 1},
		} {
			calls := 0
			err := retryUsageCommit(t.Context(), "M-test", func() error { calls++; return tc.err })
			if err != tc.err || calls != tc.want {
				t.Errorf("calls=%d want=%d err=%v", calls, tc.want, err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		err := retryUsageCommit(ctx, "M-test", func() error { calls++; cancel(); return cancelled(conflict) })
		if !errors.Is(err, context.Canceled) || calls != 1 {
			t.Fatal(calls, err)
		}
	})
}
