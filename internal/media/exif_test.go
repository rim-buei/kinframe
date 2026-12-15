package media

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func exifJPEG(t testing.TB, order binary.ByteOrder, date, offset string) []byte {
	data := make([]byte, 83)
	copy(data, "II")
	if order == binary.BigEndian {
		copy(data, "MM")
	}
	order.PutUint16(data[2:], 42)
	order.PutUint32(data[4:], 8)
	order.PutUint16(data[8:], 1)
	field := func(pos int, tag, kind uint16, count, value uint32) {
		order.PutUint16(data[pos:], tag)
		order.PutUint16(data[pos+2:], kind)
		order.PutUint32(data[pos+4:], count)
		order.PutUint32(data[pos+8:], value)
	}
	field(10, 0x8769, 4, 1, 26)
	order.PutUint16(data[26:], 2)
	field(28, 0x9003, 2, 20, 56)
	field(40, 0x9011, 2, 7, 76)
	copy(data[56:], date)
	copy(data[76:], offset)
	prefix := []byte("\xff\xd8\xff\xe1\x00\x5bExif\x00\x00")
	return append(append(prefix, data...), testutil.JPEG(t)[2:]...)
}

func TestCaptureTime(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		raw := exifJPEG(t, order, "2024:02:29 00:15:00", "+09:00")
		if got := captureTime(raw); got == nil || got.Format(time.RFC3339) != "2024-02-29T00:15:00+09:00" {
			t.Fatal(got)
		}
		for i := 0; i < 95; i++ {
			if captureTime(raw[:i]) != nil {
				t.Fatal(i)
			}
		}
		for _, pos := range []int{4, 18, 36} {
			bad := append([]byte(nil), raw...)
			order.PutUint32(bad[12+pos:], 0xffffffff)
			if captureTime(bad) != nil {
				t.Fatal(pos)
			}
		}
	}
	if captureTime(exifJPEG(t, binary.BigEndian, "2023:02:29 12:00:00", "")) != nil {
		t.Fatal("accepted invalid date")
	}
	if got := captureTime(exifJPEG(t, binary.BigEndian, "2023:03:01 12:00:00", "")); got == nil || got.Format(time.RFC3339) != "2023-03-01T12:00:00Z" {
		t.Fatal(got)
	}
}

func TestCaptureContainers(t *testing.T) {
	data := exifJPEG(t, binary.LittleEndian, "2020:03:01 20:10:30", "-05:00")[12:95]
	png := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x53eXIf"), data...)
	webp := append([]byte("RIFF\x60\x00\x00\x00WEBPEXIF\x53\x00\x00\x00"), data...)
	for _, raw := range [][]byte{append(png, 0, 0, 0, 0), append(webp, 0)} {
		if got := captureTime(raw); got == nil || got.UTC().Format(time.RFC3339) != "2020-03-02T01:10:30Z" {
			t.Fatal(got)
		}
	}
}

func captureTime(raw []byte) *time.Time {
	t, _ := captureDate(raw)
	return t
}
