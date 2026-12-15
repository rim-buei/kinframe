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
	item, err := s.UploadMedia(t.Context(), UploadOptions{AlbumID: album, UploadedByAccountID: user, Filename: "photo.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(raw)})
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

func TestCaptureOrderAndCover(t *testing.T) {
	ctx := t.Context()
	st, space, user := setupMedia(t)
	album, err := st.CreateAlbum(ctx, space, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	// The earlier local date is later in absolute time.
	late := uploadPhoto(t, st, album.ID, user, exifJPEG(t, binary.BigEndian, "2021:01:01 23:00:00", "+00:00"))
	early := uploadPhoto(t, st, album.ID, user, exifJPEG(t, binary.LittleEndian, "2021:01:02 00:15:00", "+09:00"))
	plain := uploadPhoto(t, st, album.ID, user, testutil.JPEG(t))
	if _, err = st.db.Exec("UPDATE media SET created_at='2021-01-01 18:00:00'"); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string][]string{
		"newest":   {late.ID, plain.ID, early.ID},
		"oldest":   {early.ID, plain.ID, late.ID},
		"uploaded": {plain.ID, early.ID, late.ID},
		"unknown":  {late.ID, plain.ID, early.ID},
	} {
		items, err := st.ListMediaSorted(ctx, album.ID, mode)
		if err != nil || len(items) != len(want) {
			t.Fatal(items, err)
		}
		for i, id := range want {
			if items[i].ID != id {
				t.Errorf("%s item %d: got %s, want %s", mode, i, items[i].ID, id)
			}
		}
	}
	cards, err := st.ListAlbumCards(ctx, space)
	if err != nil || len(cards) != 1 || cards[0].CoverID != late.ID {
		t.Fatal(cards, err)
	}
}

func TestUnzonedCameraDateAndFilename(t *testing.T) {
	st, space, user := setupMedia(t)
	st.Location = time.FixedZone("JST", 9*3600)
	a, err := st.CreateAlbum(t.Context(), space, "Tokyo", "", user)
	if err != nil {
		t.Fatal(err)
	}
	raw := exifJPEG(t, binary.BigEndian, "2024:01:01 00:15:00", "")
	item, err := st.UploadMedia(t.Context(), UploadOptions{AlbumID: a.ID, UploadedByAccountID: user, Filename: "../family\\写真.JPG", ContentType: "image/jpeg", Body: bytes.NewReader(raw)})
	if err != nil || item.CaptureOffsetKnown || item.CaptureISO() != "2024-01-01T00:15:00" || item.DownloadName() != "写真.JPG" {
		t.Fatal(item, err)
	}
	var sortAt string
	if err := st.db.QueryRow("SELECT capture_sort_at FROM media WHERE id=?", item.ID).Scan(&sortAt); err != nil || sortAt != "2023-12-31 15:15:00" {
		t.Fatal(sortAt, err)
	}
}
