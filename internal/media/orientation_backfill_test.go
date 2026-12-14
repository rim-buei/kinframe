package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image/jpeg"
	"io"
	"testing"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestBackfillOrientation(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	album, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	// Recreate a legacy upload with derivatives that ignored orientation.
	old := uploadPhoto(t, st, album.ID, user, testutil.JPEG(t))
	checkDerivativeDigests(t, st, old)
	raw := taggedJPEG(t, binary.BigEndian, 8)
	if err := st.objects.Put(ctx, old.OriginalKey, bytes.NewReader(raw), "image/jpeg"); err != nil {
		t.Fatal(err)
	}
	if _, err = st.db.Exec("UPDATE media SET checksum=?,byte_size=?,width=96,height=64 WHERE id=?", fmt.Sprintf("%x", sha256.Sum256(raw)), len(raw), old.ID); err != nil {
		t.Fatal(err)
	}
	uploadPhoto(t, st, album.ID, user, raw)
	uploadPhoto(t, st, album.ID, user, testutil.JPEG(t))
	run := func(want int) {
		t.Helper()
		updated, failed, err := st.BackfillOrientation(ctx)
		if err != nil || updated != want || failed != 0 {
			t.Fatal(updated, failed, err)
		}
	}
	if _, err = st.db.Exec("UPDATE albums SET archive_state='glacier'"); err != nil {
		t.Fatal(err)
	}
	run(0)
	if _, err = st.db.Exec("UPDATE albums SET archive_state='hot'"); err != nil {
		t.Fatal(err)
	}
	run(1)
	run(0)
	item, err := st.GetMedia(ctx, old.ID)
	if err != nil || item.OriginalKey != old.OriginalKey || item.ThumbKey == old.ThumbKey || item.PreviewKey == old.PreviewKey {
		t.Fatal(item, err)
	}
	checkDerivativeDigests(t, st, item)
	for _, kind := range []string{"thumb", "preview"} {
		r, _, err := st.OpenObject(ctx, item, kind)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(r)
		r.Close()
		if err != nil || cfg.Width != 64 || cfg.Height != 96 {
			t.Fatal(cfg, err)
		}
	}
}

func checkDerivativeDigests(t *testing.T, st *Store, item MediaItem) {
	t.Helper()
	for _, key := range []string{item.ThumbKey, item.PreviewKey} {
		var digest string
		if err := st.db.QueryRow("SELECT checksum FROM media_derivatives WHERE object_key=?", key).Scan(&digest); err != nil {
			t.Fatal(err)
		}
		r, err := st.objects.Get(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil || digest != fmt.Sprintf("%x", sha256.Sum256(data)) {
			t.Fatal(key, err)
		}
	}
}
