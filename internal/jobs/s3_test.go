package jobs

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

// Exercise the real SDK and SQLite worker together without cloud credentials.
func TestS3AlbumLifecycle(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	class, restore := "", ""
	requests := 0
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key := strings.TrimPrefix(r.URL.Path, "/family/")
		if r.Method == "HEAD" && strings.TrimSuffix(r.URL.Path, "/") == "/family" {
			return
		}
		original := strings.Contains(key, "/originals/")
		switch r.Method {
		case "PUT":
			if r.Header.Get("X-Amz-Copy-Source") != "" {
				if !original || r.Header.Get("X-Amz-Copy-Source") != "family/"+key {
					t.Error("wrong copy source")
				}
				class = r.Header.Get("X-Amz-Storage-Class")
				if class == "STANDARD" && !strings.Contains(restore, "false") {
					t.Error("premature copy")
				}
				io.WriteString(w, "<CopyObjectResult><ETag>updated</ETag></CopyObjectResult>")
			} else {
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				objects[key] = data
			}
		case "HEAD":
			if !original {
				t.Error("transitioned derivative")
			}
			w.Header().Set("ETag", `"original"`)
			if class != "" {
				w.Header().Set("X-Amz-Storage-Class", class)
			}
			if restore != "" {
				w.Header().Set("X-Amz-Restore", restore)
			}
		case "POST":
			if !original || !r.URL.Query().Has("restore") {
				t.Error("wrong retrieval target")
			}
			requests++
			restore = `ongoing-request="true"`
			w.WriteHeader(202)
		case "GET":
			if original && class == "GLACIER" {
				t.Error("read cold object")
			}
			w.Write(objects[key])
		case "DELETE":
			delete(objects, key)
			w.WriteHeader(204)
		default:
			t.Error(r.Method)
		}
	}))
	defer bucket.Close()
	ctx := t.Context()
	cfg := config.Config{StorageBackend: "s3", S3Endpoint: bucket.URL, S3Region: "us-east-1", S3Bucket: "family", S3AccessKeyID: "test", S3SecretAccessKey: "test", DatabasePath: filepath.Join(t.TempDir(), "app.db")}
	objectsAPI, _, err := storage.NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	database, err := db.OpenS3(cfg.DatabasePath, cfg.S3Bucket, cfg.S3Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	_, err = database.Exec(`INSERT INTO accounts(id,provider,provider_subject,email) VALUES ('u','google','u','u@example.org');
 INSERT INTO spaces(id,name,slug,created_by_account_id) VALUES ('s','s','s','u');
 INSERT INTO memberships(id,space_id,account_id,role) VALUES ('m','s','u','owner');`)
	if err != nil {
		t.Fatal(err)
	}
	worker := NewWorker(cfg, database, slog.Default(), objectsAPI)
	album, err := worker.media.CreateAlbum(ctx, "s", "Family", "", "u")
	if err != nil {
		t.Fatal(err)
	}
	raw := testutil.JPEG(t)
	item, err := worker.media.UploadMedia(ctx, media.UploadOptions{AlbumID: album.ID, UploadedByAccountID: "u", ContentType: "image/jpeg", Body: bytes.NewReader(raw)})
	if err != nil {
		t.Fatal(err)
	}
	tick := func(want media.ArchiveState) {
		t.Helper()
		if _, err := database.Exec("UPDATE jobs SET run_after=datetime('now') WHERE status='queued'"); err != nil {
			t.Fatal(err)
		}
		if err := worker.tick(ctx); err != nil {
			t.Fatal(err)
		}
		album, err = worker.media.GetAlbum(ctx, album.ID)
		if err != nil || album.ArchiveState != want {
			t.Fatal(album.ArchiveState, err)
		}
	}
	if _, err = worker.queue.EnqueueArchive(ctx, album); err != nil {
		t.Fatal(err)
	}
	tick(media.ArchiveGlacier)
	for _, kind := range []string{"thumb", "preview"} {
		body, _, err := worker.media.OpenObject(ctx, item, kind)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(body)
		body.Close()
		if err != nil || len(data) == 0 {
			t.Fatal(kind, err)
		}
	}
	if _, err = worker.queue.EnqueueRestore(ctx, album); err != nil {
		t.Fatal(err)
	}
	tick(media.ArchiveRestoring)
	tick(media.ArchiveRestoring)
	preview, _, err := worker.media.OpenObject(ctx, item, "preview")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := io.Copy(io.Discard, preview); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	preview.Close()
	if _, _, err := worker.media.OpenObject(ctx, item, "original"); err != media.ErrOriginalArchived {
		t.Fatal("original accessible while restoring", err)
	}
	mu.Lock()
	restore = `ongoing-request="false", expiry-date="Fri, 21 Dec 2035 00:00:00 GMT"`
	mu.Unlock()
	tick(media.ArchiveHot)
	body, _, err := worker.media.OpenObject(ctx, item, "original")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(body)
	body.Close()
	if err != nil || !bytes.Equal(raw, data) {
		t.Fatal("original mismatch", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 1 || len(objects) != 3 || class != "STANDARD" {
		t.Fatal(requests, len(objects), class)
	}
}
