package httpapi

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestChunkResume(t *testing.T) {
	s := albumServer(t)
	dir := t.TempDir()
	if err := s.chunks.load(dir); err != nil {
		t.Fatal(err)
	}
	objects, err := storage.NewFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.library.Media = media.NewStore(s.db, objects, 8<<20)
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	const path = "/api/v1/albums/b/media/chunks/11111111-2222-4333-8444-555555555555"
	raw := append(testutil.JPEG(t), make([]byte, chunkSize)...)
	put := func(offset int64, data []byte, want int) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, "PUT", path, bytes.NewReader(data))
		r.Header.Set("Upload-Length", strconv.Itoa(len(raw)))
		r.Header.Set("Upload-Filename", "trip%20photo.jpg")
		r.Header.Set("Upload-Offset", strconv.FormatInt(offset, 10))
		r.Header.Set("Content-Type", "image/jpeg")
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	put(0, raw[:10], 400)
	put(0, raw[:chunkSize], 200)
	put(0, raw[:chunkSize], 409)
	// Simulate a restart with unacknowledged bytes in the staging file.
	for _, u := range s.chunks.uploads {
		u.expires.Stop()
		if _, err := u.file.Write([]byte("interrupted")); err != nil {
			t.Fatal(err)
		}
		if err := u.file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.chunks.load(dir); err != nil {
		t.Fatal(err)
	}
	for _, u := range s.chunks.uploads {
		if info, err := u.file.Stat(); err != nil || info.Size() != chunkSize {
			t.Fatal(info, err)
		}
	}
	put(chunkSize, raw[chunkSize:chunkSize+2], 400)
	if w := albumRequest(s, "GET", path, "u"); w.Code != 200 || !strings.Contains(w.Body.String(), "4194304") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := albumRequest(s, "GET", path, "other"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "DELETE", path, "other"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	put(chunkSize, raw[chunkSize:], 201)
	if len(s.chunks.uploads) != 0 {
		t.Fatal("temporary upload retained")
	}
	put(0, raw[:chunkSize], 200)
	put(chunkSize, raw[chunkSize:], 201)
	put(0, raw[:chunkSize], 200)
	if w := albumRequest(s, "DELETE", path, "u"); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	put(chunkSize, raw[chunkSize:], 409)
	items, err := s.library.Media.ListMedia(ctx, "b")
	if err != nil || len(items) != 1 {
		t.Fatal(err, len(items))
	}
	if items[0].OriginalFilename != "trip photo.jpg" {
		t.Fatal(items[0].OriginalFilename)
	}
	r, _, err := s.library.Media.OpenObject(ctx, items[0], "original")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	saved, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(saved, raw) {
		t.Fatal("original changed", err)
	}
}

func TestPartialUploadIsolationAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var uploads chunkStore
		id := uploadID{"u", "a", "key"}
		u, code, err := uploads.acquire(id, chunkSize+1, 0, "image/jpeg")
		if err != nil || code != 0 {
			t.Fatal(code, err)
		}
		if _, code, _ := uploads.acquire(id, chunkSize+1, 0, "image/jpeg"); code != 409 {
			t.Fatal("parallel writer", code)
		}
		uploads.release(id, chunkSize)
		for _, other := range []uploadID{{"other", "a", "key"}, {"u", "other", "key"}} {
			if offset, ok := uploads.status(other); offset != 0 || !ok {
				t.Fatal(other, offset)
			}
		}
		time.Sleep(chunkLifetime + time.Second)
		synctest.Wait()
		if offset, _ := uploads.status(id); offset != 0 {
			t.Fatal("expired upload retained")
		}
		if _, err := u.file.Stat(); err == nil {
			t.Fatal("expired file still open")
		}
	})
}

func TestChunkAuthorizationAndLimit(t *testing.T) {
	s := albumServer(t)
	const path = "/api/v1/albums/b/media/chunks/11111111-2222-4333-8444-555555555555"
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	request := func(want int) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, "PUT", path, nil)
		r.Header.Set("Upload-Length", "4194305")
		r.Header.Set("Upload-Offset", "0")
		r.Header.Set("Content-Type", "image/jpeg")
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if w.Code != want || len(s.chunks.uploads) > 0 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	request(413)
	if _, err := s.db.Exec("UPDATE albums SET archive_state='glacier'"); err != nil {
		t.Fatal(err)
	}
	request(409)
	if _, err := s.db.Exec("UPDATE memberships SET role='viewer'"); err != nil {
		t.Fatal(err)
	}
	request(403)
}
