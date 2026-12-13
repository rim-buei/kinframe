package media

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func uploadPhoto(t *testing.T, s *Store, album, user string, raw []byte) MediaItem {
	t.Helper()
	item, err := s.UploadMedia(t.Context(), UploadOptions{AlbumID: album, UploadedBy: user, Filename: "photo.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(raw)})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestCaptureStorage(t *testing.T) {
	st, space, user := setupMedia(t)
	album, err := st.CreateAlbum(t.Context(), space, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	item := uploadPhoto(t, st, album.ID, user, exifJPEG(t, binary.BigEndian, "2021:01:02 00:15:00", "+09:00"))
	if item.CapturedAt == nil || item.CapturedAt.Format(time.RFC3339) != "2021-01-02T00:15:00+09:00" || item.CreatedAt.IsZero() {
		t.Fatal(item)
	}
	for _, raw := range [][]byte{testutil.JPEG(t), exifJPEG(t, binary.LittleEndian, "0000:00:00 00:00:00", "")} {
		if got := uploadPhoto(t, st, album.ID, user, raw); got.CapturedAt != nil {
			t.Fatal(got)
		}
	}
}
