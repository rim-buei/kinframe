package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"testing"

	"github.com/rim-buei/kinframe/internal/testutil"
)

// GIF logical screen descriptors are sufficient to check the dimensions.
// No pixel data is needed or allocated for the limit tests.
func gifHeader(w, h uint16) []byte {
	header := []byte("GIF89a\x00\x00\x00\x00\x00\x00\x00")
	binary.LittleEndian.PutUint16(header[6:], w)
	binary.LittleEndian.PutUint16(header[8:], h)
	return header
}

func TestImageLimits(t *testing.T) {
	for _, tc := range []struct {
		w, h uint16
		want error
	}{
		{0, 1, invalidImage}, {16384, 1, nil}, {1, 16385, largeImage}, {8000, 6500, nil}, {8000, 6501, largeImage}, {65535, 65535, largeImage},
	} {
		if err := checkImage(gifHeader(tc.w, tc.h)); err != tc.want {
			t.Errorf("%dx%d: %v", tc.w, tc.h, err)
		}
	}
	st, sp, user := setupMedia(t)
	al, err := st.CreateAlbum(t.Context(), sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.UploadMedia(t.Context(), UploadOptions{AlbumID: al.ID, UploadedByAccountID: user, ContentType: "image/gif", Body: bytes.NewReader(gifHeader(8000, 6501))})
	if err != largeImage {
		t.Fatal(err)
	}
	if items, err := st.ListMedia(t.Context(), al.ID); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
}

func TestWebPFrameMatchesCanvas(t *testing.T) {
	// An extended WebP canvas and a lossless frame header.
	raw := []byte("RIFF\x24\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00" + string(make([]byte, 10)) + "VP8L\x05\x00\x00\x00\x2f\x00\x00\x00\x00\x00")
	if err := checkImage(raw); err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-5] = 1
	if err := checkImage(raw); err != invalidImage {
		t.Fatal(err)
	}
}

func TestPanoramaAndCancelledDecode(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 32, 4096))); err != nil {
		t.Fatal(err)
	}
	_, _, thumb, preview, err := BuildImageDerivatives(buf.Bytes())
	if err != nil || preview.Width != 10 || preview.Height != 1280 || thumb.Height != 320 {
		t.Fatal(err, preview.Width, preview.Height, thumb.Height)
	}
	st, _, _ := setupMedia(t)
	st.decodeSlot <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, _, _, err := st.photoDerivatives(ctx, testutil.JPEG(t)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
