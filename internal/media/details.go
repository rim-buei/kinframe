package media

import (
	"bytes"
	"fmt"
	"image"
	"strings"
	"unicode"
)

// Details contains only display metadata. Never persist the entire EXIF or tag map.
type Details struct {
	Camera, Lens, Exposure string
	Width, Height          int
	Seconds                int
}

func cleanTag(s string) string {
	s = strings.TrimSpace(strings.TrimRight(s, "\x00"))
	if len(s) > 128 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	return strings.ToValidUTF8(s, "")
}

func camera(makeName, model string) string {
	makeName, model = cleanTag(makeName), cleanTag(model)
	if strings.HasPrefix(strings.ToLower(model), strings.ToLower(makeName)) {
		return model
	}
	return strings.TrimSpace(makeName + " " + model)
}

func (d *exifDirectory) value(dir uint32, tag, kind uint16, size uint32) []byte {
	f := d.entry(dir, tag, kind)
	if f == nil {
		return nil
	}
	n := uint64(d.order.Uint32(f[4:])) * uint64(size)
	if n == 0 || n > 129 {
		return nil
	}
	if n <= 4 {
		return f[8 : 8+n]
	}
	start := uint64(d.order.Uint32(f[8:]))
	if start+n > uint64(len(d.data)) {
		return nil
	}
	return d.data[start : start+n]
}

func photoDetails(raw []byte) Details {
	var info Details
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil {
		info.Width, info.Height = cfg.Width, cfg.Height
		if photoOrientation(raw) >= 5 {
			info.Width, info.Height = info.Height, info.Width
		}
	}
	d := readEXIF(raw)
	if d == nil {
		return info
	}
	text := func(dir uint32, tag uint16) string { return cleanTag(string(d.value(dir, tag, 2, 1))) }
	info.Camera = camera(text(d.primary, 0x10f), text(d.primary, 0x110))
	ptr := d.find(d.primary, 0x8769, 4, 1)
	if ptr == nil {
		return info
	}
	dir := d.order.Uint32(ptr)
	info.Lens = text(dir, 0xa434)
	rational := func(tag uint16) float64 {
		b := d.value(dir, tag, 5, 8)
		if len(b) != 8 || d.order.Uint32(b[4:]) == 0 {
			return 0
		}
		return float64(d.order.Uint32(b)) / float64(d.order.Uint32(b[4:]))
	}
	var values []string
	if v := rational(0x920a); v > 0 {
		values = append(values, fmt.Sprintf("%.4g mm", v))
	}
	if v := rational(0x829d); v > 0 {
		values = append(values, fmt.Sprintf("ƒ/%.3g", v))
	}
	if v := rational(0x829a); v > 0 {
		if v < 0.5 {
			values = append(values, fmt.Sprintf("1/%.0f s", 1/v))
		} else {
			values = append(values, fmt.Sprintf("%.4g s", v))
		}
	}
	if b := d.value(dir, 0x8827, 3, 2); len(b) >= 2 {
		if iso := d.order.Uint16(b); iso > 0 && iso < 65535 {
			values = append(values, fmt.Sprintf("ISO %d", iso))
		}
	}
	info.Exposure = strings.Join(values, " · ")
	return info
}
