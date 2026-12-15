package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"testing"

	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestUploadRetry(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	album, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.db.Exec("UPDATE albums SET max_items=1 WHERE id=?", album.ID); err != nil {
		t.Fatal(err)
	}
	photo := testutil.JPEG(t)
	upload := func(key string, data []byte) (MediaItem, error) {
		return st.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedByAccountID: user, UploadKey: key, Filename: "a.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(data)})
	}
	first, err := upload("one", photo)
	if err != nil {
		t.Fatal(err)
	}
	if retry, err := upload("one", photo); err != nil || retry.ID != first.ID {
		t.Fatal(retry, err)
	}
	if _, err := upload("one", append(photo, 0)); !errors.Is(err, ErrUploadConflict) {
		t.Fatal(err)
	}
	if _, err := upload("two", photo); !errors.Is(err, ErrAlbumLimit) {
		t.Fatal(err)
	}
	if err := st.SoftDeleteMedia(ctx, album.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := upload("one", photo); !errors.Is(err, ErrUploadConflict) {
		t.Fatal(err)
	}
	if next, err := upload("two", photo); err != nil || next.ID == first.ID {
		t.Fatal(next, err)
	}
}

// Interleave requests deterministically after the first lookup and before commit.
type afterWriteStore struct {
	storage.ObjectStore
	lastKey string
	after   func() error
}

func (s *afterWriteStore) Put(ctx context.Context, key string, r io.Reader, ct string) error {
	s.lastKey = key
	if err := s.ObjectStore.Put(ctx, key, r, ct); err != nil {
		return err
	}
	if s.after != nil {
		f := s.after
		s.after = nil
		return f()
	}
	return nil
}

func TestOverlappingUploadRetry(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	album, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	photo := testutil.JPEG(t)
	upload := func() (MediaItem, error) {
		return st.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedByAccountID: user, UploadKey: "same", Filename: "a.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(photo)})
	}
	var winner MediaItem
	st.objects = &afterWriteStore{ObjectStore: st.objects, after: func() error {
		var err error
		winner, err = upload()
		return err
	}}
	item, err := upload()
	if err != nil || item.ID == "" || item.ID != winner.ID {
		t.Fatal(item, err)
	}
	if items, err := st.ListMedia(ctx, album.ID); err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
}

func TestCleanupAfterLostWriteResponse(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	album, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	objects := st.objects
	failure := errors.New("lost write response")
	st.objects = &afterWriteStore{ObjectStore: objects, after: func() error { return failure }}
	_, err = st.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedByAccountID: user, Filename: "a.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(testutil.JPEG(t))})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	key := st.objects.(*afterWriteStore).lastKey
	if key == "" {
		t.Fatal("no write attempted")
	}
	if _, err := objects.Get(ctx, key); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("orphan original")
	}
}

func TestUploadRechecksSpaceAccessAtCommit(t *testing.T) {
	for _, change := range []string{"UPDATE spaces SET deleted_at=datetime('now')", "UPDATE memberships SET role='viewer'", "DELETE FROM memberships"} {
		t.Run(change, func(t *testing.T) {
			ctx := t.Context()
			st, sp, user := setupMedia(t)
			album, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
			if err != nil {
				t.Fatal(err)
			}
			obj := &afterWriteStore{ObjectStore: st.objects, after: func() error { _, err := st.db.Exec(change); return err }}
			st.objects = obj
			_, err = st.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedByAccountID: user, Filename: "a.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(testutil.JPEG(t))})
			if !errors.Is(err, ErrForbiddenEdit) {
				t.Fatal(err)
			}
			if obj.lastKey == "" {
				t.Fatal("expected an in-flight upload")
			}
			if _, err := obj.Get(ctx, obj.lastKey); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("unexpected object", err)
			}
			if items, err := st.ListMedia(ctx, album.ID); err != nil || len(items) != 0 {
				t.Fatal(items, err)
			}
		})
	}
}

func TestSkipDuplicates(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	a, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	photo := testutil.JPEG(t)
	upload := func(skip bool) (MediaItem, error) {
		return st.UploadMedia(ctx, UploadOptions{AlbumID: a.ID, UploadedByAccountID: user, SkipDuplicates: skip, ContentType: "image/jpeg", Body: bytes.NewReader(photo)})
	}
	first, err := upload(true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := upload(true); err != ErrDuplicate {
		t.Fatal(err)
	}
	if err := st.SoftDeleteMedia(ctx, a.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := upload(true); err != nil {
		t.Fatal(err)
	}
	if _, err := upload(false); err != nil {
		t.Fatal(err)
	}
}

func TestStagedUploadUsesWholeFileAndEnforcesLimit(t *testing.T) {
	st, sp, user := setupMedia(t)
	a, err := st.CreateAlbum(t.Context(), sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "stage")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data := testutil.JPEG(t)
	if _, err = f.Write(data); err != nil {
		t.Fatal(err)
	}
	opt := UploadOptions{AlbumID: a.ID, UploadedByAccountID: user, Staged: f, ContentType: "image/jpeg"}
	st.maxUploadBytes = int64(len(data) - 1)
	if _, err = st.UploadMedia(t.Context(), opt); err != ErrTooLarge {
		t.Fatal(err)
	}
	st.maxUploadBytes++
	if _, err = st.UploadMedia(t.Context(), opt); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Stat(); err != nil {
		t.Fatal(err)
	}
}

func TestOriginalContentType(t *testing.T) {
	st, sp, user := setupMedia(t)
	a, err := st.CreateAlbum(t.Context(), sp, "Photos", "", user)
	if err != nil {
		t.Fatal(err)
	}
	item, err := st.UploadMedia(t.Context(), UploadOptions{AlbumID: a.ID, UploadedByAccountID: user, Filename: "photo.jpg", ContentType: "text/html", Body: bytes.NewReader(testutil.JPEG(t))})
	if err != nil || item.ContentType != "image/jpeg" {
		t.Fatal(item.ContentType, err)
	}
}
