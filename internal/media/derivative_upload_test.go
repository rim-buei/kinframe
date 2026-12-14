package media

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image/jpeg"
	"io"
	"testing"
)

func TestUploadOrientedPhoto(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	album, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	item := uploadPhoto(t, st, album.ID, user, taggedJPEG(t, binary.BigEndian, 8))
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
		if err := st.db.QueryRow("SELECT sha256_hex FROM media_derivatives WHERE object_key=?", key).Scan(&digest); err != nil {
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
