package media

import (
	"encoding/binary"
	"testing"
)

func TestCameraDetails(t *testing.T) {
	b := make([]byte, 180)
	copy(b, "II*\x00")
	o := binary.LittleEndian
	o.PutUint32(b[4:], 8)
	o.PutUint16(b[8:], 3)
	field := func(offset int, tag, kind uint16, n, v uint32) {
		o.PutUint16(b[offset:], tag)
		o.PutUint16(b[offset+2:], kind)
		o.PutUint32(b[offset+4:], n)
		o.PutUint32(b[offset+8:], v)
	}
	field(10, 0x10f, 2, 6, 120)
	field(22, 0x110, 2, 9, 126)
	field(34, 0x8769, 4, 1, 50)
	copy(b[120:], "Canon\x00Canon R5\x00")
	o.PutUint16(b[50:], 5)
	field(52, 0xa434, 2, 4, 0x353346)
	field(64, 0x829a, 5, 1, 140)
	field(76, 0x829d, 5, 1, 148)
	field(88, 0x920a, 5, 1, 156)
	field(100, 0x8827, 3, 1, 80)
	for i, v := range []uint32{1, 250, 18, 10, 35, 1} {
		o.PutUint32(b[140+4*i:], v)
	}
	raw := append([]byte("RIFF\x00\x00\x00\x00WEBPEXIF\xb4\x00\x00\x00"), b...)
	info := photoDetails(raw)
	if info.Camera != "Canon R5" || info.Lens != "F35" || info.Exposure != "35 mm · ƒ/1.8 · 1/250 s · ISO 80" {
		t.Fatal(info)
	}
	o.PutUint32(raw[20+22+8:], 0xffffffff)
	o.PutUint32(raw[20+144:], 0)
	if got := photoDetails(raw); got.Camera != "Canon" || got.Exposure != "35 mm · ƒ/1.8 · ISO 80" {
		t.Fatal(got)
	}
}
