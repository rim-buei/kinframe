package media

import (
	"bytes"
	"image/jpeg"
	"io"
	"testing"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestVideoDerivatives(t *testing.T) {
	ctx := t.Context()
	s, space, user := setupMedia(t)
	album, err := s.CreateAlbum(ctx, space, "Videos", "", user)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"mp4", "webm"} {
		raw := testutil.Video(t, format)
		item, err := s.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedByAccountID: user, Filename: "clip." + format, ContentType: "video/" + format, Body: bytes.NewReader(raw)})
		if err != nil {
			t.Fatal(format, err)
		}
		if item.Kind != KindVideo {
			t.Fatal(item.Kind)
		}
		for kind, width := range map[string]int{"thumb": 320, "preview": 640} {
			r, ct, err := s.OpenObject(ctx, item, kind)
			if err != nil {
				t.Fatal(err)
			}
			img, err := jpeg.Decode(r)
			r.Close()
			if err != nil || ct != "image/jpeg" {
				t.Fatal(ct, err)
			}
			red, green, blue, _ := img.At(10, 10).RGBA()
			if img.Bounds().Dx() != width || img.Bounds().Dy() != width*9/16 || red < 50000 || green > 5000 || blue > 5000 {
				t.Fatal(kind, img.Bounds(), red, green, blue)
			}
		}
		r, _, err := s.OpenObject(ctx, item, "original")
		if err != nil {
			t.Fatal(err)
		}
		saved, err := io.ReadAll(r)
		r.Close()
		if err != nil || !bytes.Equal(saved, raw) {
			t.Fatal("original changed", err)
		}
	}
	_, err = s.UploadMedia(ctx, UploadOptions{AlbumID: album.ID, UploadedByAccountID: user, ContentType: "video/mp4", Body: bytes.NewReader([]byte("not a movie"))})
	if err == nil {
		t.Fatal("accepted invalid video")
	}
	if list, err := s.ListMedia(ctx, album.ID); err != nil || len(list) != 2 {
		t.Fatal(len(list), err)
	}
}
