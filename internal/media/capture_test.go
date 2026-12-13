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

func TestCaptureBackfill(t *testing.T) {
	ctx := t.Context()
	st, space, user := setupMedia(t)
	photo := exifJPEG(t, binary.LittleEndian, "2022:07:08 09:10:11", "+09:00")
	var ids []string
	for _, state := range []string{"hot", "glacier"} {
		album, err := st.CreateAlbum(ctx, space, state, "", user)
		if err != nil {
			t.Fatal(err)
		}
		item := uploadPhoto(t, st, album.ID, user, photo)
		ids = append(ids, item.ID)
		if _, err = st.db.Exec("UPDATE albums SET archive_state=? WHERE id=?", state, album.ID); err != nil {
			t.Fatal(err)
		}
		if state == "glacier" {
			if err = st.objects.Delete(ctx, item.OriginalKey); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := st.db.Exec("UPDATE media SET captured_at=NULL"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		updated, failed, err := st.BackfillCaptureTimes(ctx)
		if err != nil || updated != want || failed != 0 {
			t.Fatal(updated, failed, err)
		}
	}
	for i, id := range ids {
		item, err := st.GetMedia(ctx, id)
		if err != nil || (item.CapturedAt != nil) != (i == 0) {
			t.Fatal(item, err)
		}
	}
}
