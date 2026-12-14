package media

import (
	"fmt"
	"strings"
)

// Keep only a small allowlist of display fields. Never follow the GPS IFD.
func cameraDetails(raw []byte) string {
	d := readEXIF(raw)
	if d == nil {
		return ""
	}
	var parts []string
	add := func(v string) {
		if v != "" {
			parts = append(parts, v)
		}
	}
	add(strings.TrimSpace(d.text(d.primary, 0x010f) + " " + d.text(d.primary, 0x0110)))
	if p := d.find(d.primary, 0x8769, 4, 1); p != nil {
		off := d.order.Uint32(p)
		add(d.text(off, 0xa434))
		if n := d.rational(off, 0x920a); n > 0 {
			add(fmt.Sprintf("%.4g mm", n))
		}
		if n := d.rational(off, 0x829d); n > 0 {
			add(fmt.Sprintf("f/%.3g", n))
		}
		if n := d.rational(off, 0x829a); n > 0 {
			if n < 0.5 {
				add(fmt.Sprintf("1/%.0f s", 1/n))
			} else {
				add(fmt.Sprintf("%.4g s", n))
			}
		}
		if val := d.find(off, 0x8827, 3, 1); val != nil {
			add(fmt.Sprintf("ISO %d", d.order.Uint16(val)))
		}
	}
	return strings.Join(parts, " · ")
}

func (d *exifDirectory) rational(off uint32, tag uint16) float64 {
	p := d.find(off, tag, 5, 1)
	if p == nil {
		return 0
	}
	pos := uint64(d.order.Uint32(p))
	if pos+8 > uint64(len(d.data)) {
		return 0
	}
	den := d.order.Uint32(d.data[pos+4:])
	if den == 0 {
		return 0
	}
	return float64(d.order.Uint32(d.data[pos:])) / float64(den)
}

func (d *exifDirectory) text(off uint32, tag uint16) string {
	field := d.entry(off, tag, 2)
	if field == nil {
		return ""
	}
	n := uint64(d.order.Uint32(field[4:]))
	if n < 2 || n > 128 {
		return ""
	}
	data := field[8:]
	if n > 4 {
		start := uint64(d.order.Uint32(data))
		if start+n > uint64(len(d.data)) {
			return ""
		}
		data = d.data[start:]
	}
	if data[n-1] != 0 {
		return ""
	}
	for _, b := range data[:n-1] {
		if b < 32 || b > 126 {
			return ""
		}
	}
	return strings.TrimSpace(string(data[:n-1]))
}
