package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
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
	if _, _, _, _, err := BuildImageDerivatives(gifHeader(8000, 6501)); err != largeImage {
		t.Fatal(err)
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
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, _, _, err := ProcessFile(ctx, nil, 0, KindPhoto, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestPanoramaLimits(t *testing.T) {
	for _, tc := range []struct {
		w, h int
		want error
	}{
		{20000, 4000, nil}, {4000, 20001, largeImage}, {32768, 1000, nil}, {32769, 1000, largeImage},
		{8000, 6501, largeImage}, {11000, 5500, nil}, {11000, 5501, largeImage},
	} {
		if err := checkDimensions("jpeg", tc.w, tc.h); err != tc.want {
			t.Errorf("%dx%d: %v", tc.w, tc.h, err)
		}
	}
}

func TestPanoramaJPEG(t *testing.T) {
	for _, size := range []image.Point{{16348, 3802}, {16224, 3764}, {15948, 3656}, {15106, 3784}, {3000, 18000}} {
		t.Run(size.String(), func(t *testing.T) {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, image.NewYCbCr(image.Rectangle{Max: size}, image.YCbCrSubsampleRatio420), nil); err != nil {
				t.Fatal(err)
			}
			th, pr, mime := processFixture(t, buf.Bytes(), KindPhoto, "image/jpeg")
			if mime != "image/jpeg" || max(pr.Width, pr.Height) != 1280 || max(th.Width, th.Height) != 320 {
				t.Fatalf("%v: %dx%d, %dx%d", size, pr.Width, pr.Height, th.Width, th.Height)
			}
		})
	}
}
