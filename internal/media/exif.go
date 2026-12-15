package media

import (
	"bytes"
	"encoding/binary"
	"time"
)

// Only follow the primary IFD and its Exif pointer. Ignore GPS and thumbnails.
type exifDirectory struct {
	data    []byte
	order   binary.ByteOrder
	primary uint32
}

func readEXIF(raw []byte) *exifDirectory {
	data := exifData(raw)
	if len(data) < 8 {
		return nil
	}
	var order binary.ByteOrder
	switch string(data[:4]) {
	case "II\x2a\x00":
		order = binary.LittleEndian
	case "MM\x00\x2a":
		order = binary.BigEndian
	default:
		return nil
	}
	return &exifDirectory{data, order, order.Uint32(data[4:])}
}

// TIFF offsets are relative to the byte order marker. Check bounds
// before slicing and never follow directory chains.
func (d *exifDirectory) find(offset uint32, tag, kind uint16, count uint32) []byte {
	field := d.entry(offset, tag, kind)
	if field == nil || d.order.Uint32(field[4:]) != count {
		return nil
	}
	return field[8:]
}

func (d *exifDirectory) entry(offset uint32, tag, kind uint16) []byte {
	data, order := d.data, d.order
	if offset < 8 || uint64(offset)+2 > uint64(len(data)) {
		return nil
	}
	dir := data[offset:]
	n := int(order.Uint16(dir))
	dir = dir[2:]
	if n > len(dir)/12 {
		return nil
	}
	for i := 0; i < n; i++ {
		field := dir[12*i:][:12]
		if order.Uint16(field) == tag && order.Uint16(field[2:]) == kind {
			return field
		}
	}
	return nil
}

func photoOrientation(raw []byte) uint16 {
	if d := readEXIF(raw); d != nil {
		// Orientation is a single SHORT stored inline in the primary IFD.
		if field := d.find(d.primary, 0x0112, 3, 1); field != nil {
			if n := d.order.Uint16(field); n >= 1 && n <= 8 {
				return n
			}
		}
	}
	return 1
}

func captureTime(raw []byte) *time.Time {
	t, _ := captureDate(raw)
	return t
}

func captureDate(raw []byte) (*time.Time, bool) {
	d := readEXIF(raw)
	if d == nil {
		return nil, false
	}
	data, order := d.data, d.order
	pointer := d.find(d.primary, 0x8769, 4, 1)
	if pointer == nil {
		return nil, false
	}
	directory := order.Uint32(pointer)
	ascii := func(tag uint16, size uint32) string {
		field := d.find(directory, tag, 2, size)
		if field == nil {
			return ""
		}
		start := order.Uint32(field)
		if uint64(start)+uint64(size) > uint64(len(data)) || data[start+size-1] != 0 {
			return ""
		}
		return string(data[start : start+size-1])
	}
	const layout = "2006:01:02 15:04:05"
	text := ascii(0x9003, 20) // DateTimeOriginal
	t, err := time.Parse(layout, text)
	if err != nil || t.Year() == 0 {
		return nil, false
	}
	if offset := ascii(0x9011, 7); offset != "" { // OffsetTimeOriginal
		if zoned, err := time.Parse(layout+"-07:00", text+offset); err == nil && zoned.Format("-07:00") == offset && offset[1:3] < "24" {
			return &zoned, true
		}
	}
	return &t, false
}

// Locate the Exif payload in the supported image containers.
func exifData(raw []byte) []byte {
	be := binary.BigEndian
	switch {
	case bytes.HasPrefix(raw, []byte{0xff, 0xd8}):
		for b := raw[2:]; len(b) >= 4 && b[0] == 0xff; {
			if b[1] == 0xff {
				b = b[1:]
				continue
			}
			if b[1] == 0xda || b[1] == 0xd9 {
				break
			}
			size := int(be.Uint16(b[2:])) + 2
			if size < 4 || size > len(b) {
				break
			}
			if b[1] == 0xe1 && bytes.HasPrefix(b[4:size], []byte("Exif\x00\x00")) {
				return b[10:size]
			}
			b = b[size:]
		}
	case bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")):
		for b := raw[8:]; len(b) >= 12; {
			n := uint64(be.Uint32(b))
			if n+12 > uint64(len(b)) {
				break
			}
			if string(b[4:8]) == "eXIf" {
				return b[8 : 8+n]
			}
			b = b[12+n:]
		}
	case len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP":
		for b := raw[12:]; len(b) >= 8; {
			n := uint64(binary.LittleEndian.Uint32(b[4:]))
			end := 8 + n + n%2
			if end > uint64(len(b)) {
				break
			}
			if string(b[:4]) == "EXIF" {
				return bytes.TrimPrefix(b[8:8+n], []byte("Exif\x00\x00"))
			}
			b = b[end:]
		}
	}
	return nil
}

// Preserve the camera wall clock. The configured zone only supplies the
// ordering instant when EXIF did not record an offset.
func captureMetadata(raw []byte, zone *time.Location) (*string, *string, bool) {
	t, known := captureDate(raw)
	if t == nil {
		return nil, nil, false
	}
	stamp := t.Format(time.RFC3339)
	instant := *t
	if !known {
		stamp = t.Format(time.DateTime)
		if zone != nil {
			instant = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, zone)
		}
	}
	order := instant.UTC().Format(time.DateTime)
	return &stamp, &order, known
}

func (m MediaItem) CaptureISO() string {
	if m.CapturedAt == nil {
		return ""
	}
	if m.CaptureOffsetKnown {
		return m.CapturedAt.Format(time.RFC3339)
	}
	return m.CapturedAt.Format("2006-01-02T15:04:05")
}
func (m MediaItem) CaptureLabel() string {
	if m.CapturedAt == nil {
		return ""
	}
	if m.CaptureOffsetKnown {
		return m.CapturedAt.Format("Jan 2, 2006 15:04:05 -07:00")
	}
	return m.CapturedAt.Format("Jan 2, 2006 15:04:05") + " (offset unknown)"
}
