package media

import (
	"bytes"
	"image/jpeg"
	"testing"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestVideoBackfill(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	album, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	raw := testutil.Video(t, "mp4")
	item, err := st.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedBy: user, ContentType: "video/mp4", Body: bytes.NewReader(raw)})
	if err != nil {
		t.Fatal(err)
	}
	cards, err := st.ListAlbumCards(ctx, sp)
	if err != nil || len(cards) != 1 || cards[0].CoverID != item.ID {
		t.Fatal(cards, err)
	}
	// Simulate an old upload with placeholder files and unversioned keys.
	for _, k := range []string{"thumb", "preview"} {
		if err = st.objects.Put(ctx, k+".jpg", bytes.NewReader(testutil.JPEG(t)), "image/jpeg"); err != nil {
			t.Fatal(err)
		}
		if _, err = st.db.Exec("UPDATE media_derivatives SET object_key=? WHERE media_id=? AND kind=?", k+".jpg", item.ID, k); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		state string
		want  int
	}{{"glacier", 0}, {"hot", 1}, {"hot", 0}} {
		if _, err = st.db.Exec("UPDATE albums SET archive_state=?", tc.state); err != nil {
			t.Fatal(err)
		}
		n, failed, err := st.BackfillVideoFrames(ctx)
		if err != nil || failed != 0 || n != tc.want {
			t.Fatal(n, failed, err)
		}
	}
	got, err := st.GetMedia(ctx, item.ID)
	if err != nil || got.OriginalKey != item.OriginalKey || got.ThumbKey != "thumb.frame.jpg" || got.PreviewKey != "preview.frame.jpg" {
		t.Fatal(got, err)
	}
	r, _, err := st.OpenObject(ctx, got, "preview")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cfg, err := jpeg.DecodeConfig(r)
	if err != nil || cfg.Width != 640 || cfg.Height != 360 {
		t.Fatal(cfg, err)
	}
}
