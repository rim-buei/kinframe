package media

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"testing"
)

func TestWebPUpload(t *testing.T) {
	// A 24x24 opaque gray WebP image.
	raw, err := base64.StdEncoding.DecodeString("UklGRjIAAABXRUJQVlA4ICYAAADwAgCdASoYABgAPpFGnkqlo6MhqAgAsBIJaQAASybQAAD+AAAAAA==")
	if err != nil {
		t.Fatal(err)
	}
	st, spaceID, user := setupMedia(t)
	ctx := t.Context()
	album, err := st.CreateAlbum(ctx, spaceID, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	for _, ct := range []string{"image/webp", "application/octet-stream"} {
		item, err := st.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedByAccountID: user, Filename: "photo.WEBP", ContentType: ct, Body: bytes.NewReader(raw)})
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"thumb", "preview"} {
			r, contentType, err := st.OpenObject(ctx, item, kind)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := jpeg.DecodeConfig(r)
			r.Close()
			if err != nil || contentType != "image/jpeg" || cfg.Width != 24 || cfg.Height != 24 {
				t.Fatalf("%s %s: %+v %v", ct, kind, cfg, err)
			}
		}
	}
}
