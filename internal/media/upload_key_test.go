package media

import (
	"bytes"
	"errors"
	"github.com/rim-buei/kinframe/internal/testutil"
	"testing"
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
		return st.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedBy: user, UploadKey: key, Filename: "a.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(data)})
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
