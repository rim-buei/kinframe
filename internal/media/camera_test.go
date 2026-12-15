package media

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestCameraDetails(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		b := make([]byte, 120)
		copy(b, "II")
		if order == binary.BigEndian {
			copy(b, "MM")
		}
		order.PutUint16(b[2:], 42)
		order.PutUint32(b[4:], 8)
		order.PutUint16(b[8:], 3)
		field := func(pos int, tag, kind uint16, n, offset uint32) {
			order.PutUint16(b[pos:], tag)
			order.PutUint16(b[pos+2:], kind)
			order.PutUint32(b[pos+4:], n)
			order.PutUint32(b[pos+8:], offset)
		}
		field(10, 0x0110, 2, 7, 90)
		copy(b[90:], "Camera")
		field(22, 0x8769, 4, 1, 50)
		field(34, 0x8825, 4, 1, 100)
		order.PutUint16(b[50:], 2)
		field(52, 0x8827, 3, 1, 0)
		order.PutUint16(b[60:], 400)
		field(64, 0x829a, 5, 1, 80)
		order.PutUint32(b[80:], 1)
		order.PutUint32(b[84:], 125)
		raw := func() []byte { return append([]byte("\xff\xd8\xff\xe1\x00\x80Exif\x00\x00"), b...) }
		if got := readCamera(raw()).String(); got != "Camera · 1/125 s · ISO 400" {
			t.Fatal(got)
		}
		order.PutUint32(b[84:], 0)
		order.PutUint32(b[18:], 0xffffffff)
		if got := readCamera(raw()).String(); strings.TrimSpace(got) != "ISO 400" {
			t.Fatal(got)
		}
	}
}
