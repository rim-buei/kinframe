package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"testing"
)

// Six distinct tiles make rotations and mirrored cases distinguishable.
func taggedJPEG(t *testing.T, order binary.ByteOrder, orientation uint16) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 96, 64))
	for y := range 64 {
		for x := range 96 {
			img.SetGray(x, y, color.Gray{Y: uint8(20 + 40*(y/32*3+x/32))})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 26)
	copy(data, "II")
	if order == binary.BigEndian {
		copy(data, "MM")
	}
	order.PutUint16(data[2:], 42)
	order.PutUint32(data[4:], 8)
	order.PutUint16(data[8:], 1)
	order.PutUint16(data[10:], 0x112)
	order.PutUint16(data[12:], 3)
	order.PutUint32(data[14:], 1)
	order.PutUint16(data[18:], orientation)
	header := []byte("\xff\xd8\xff\xe1\x00\x22Exif\x00\x00")
	return append(append(header, data...), buf.Bytes()[2:]...)
}

func TestOrientation(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for code, want := range []string{"ABCDEF", "ABCDEF", "CBAFED", "FEDCBA", "DEFABC", "ADBECF", "DAEBFC", "FCEBDA", "CFBEAD", "ABCDEF"} {
			raw := taggedJPEG(t, order, uint16(code))
			w, h, thumb, preview, err := BuildImageDerivatives(raw)
			if err != nil || w != 96 || h != 64 {
				t.Fatal(code, w, h, err)
			}
			if code >= 5 && code <= 8 {
				w, h = h, w
			}
			for _, derivative := range []Derivative{thumb, preview} {
				img, err := jpeg.Decode(bytes.NewReader(derivative.JPEG))
				if err != nil {
					t.Fatal(err)
				}
				if derivative.Width != w || derivative.Height != h || img.Bounds() != image.Rect(0, 0, w, h) {
					t.Fatal(code, img.Bounds())
				}
				var got []byte
				for y := 16; y < h; y += 32 {
					for x := 16; x < w; x += 32 {
						gray := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
						got = append(got, 'A'+gray.Y/40)
					}
				}
				if string(got) != want {
					t.Errorf("%v orientation %d: got %s, want %s", order, code, got, want)
				}
			}
		}
	}
}

func TestOrientationPreservesOriginal(t *testing.T) {
	ctx := t.Context()
	st, sp, user := setupMedia(t)
	al, err := st.CreateAlbum(ctx, sp, "Trip", "", user)
	if err != nil {
		t.Fatal(err)
	}
	raw := taggedJPEG(t, binary.LittleEndian, 6)
	item := uploadPhoto(t, st, al.ID, user, raw)
	if *item.Width != 96 || *item.Height != 64 {
		t.Fatal("original size changed")
	}
	r, _, err := st.OpenObject(ctx, item, "original")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("original changed", err)
	}
	var n int
	if err = st.db.QueryRow("SELECT count(*) FROM media_derivatives WHERE media_id=? AND width=64 AND height=96", item.ID).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}
