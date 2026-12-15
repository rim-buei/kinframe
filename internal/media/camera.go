package media

import (
	"fmt"
	"strings"
)

// Camera stores only selected EXIF fields. Never follow the GPS IFD.
type Camera struct {
	Make            string  `json:"make,omitempty"`
	Model           string  `json:"model,omitempty"`
	Lens            string  `json:"lens,omitempty"`
	FocalMM         float64 `json:"focal_mm,omitempty"`
	Aperture        float64 `json:"aperture,omitempty"`
	ExposureSeconds float64 `json:"exposure_seconds,omitempty"`
	ISO             uint16  `json:"iso,omitempty"`
}

func readCamera(raw []byte) Camera {
	var c Camera
	d := readEXIF(raw)
	if d == nil {
		return c
	}
	c.Make = d.text(d.primary, 0x010f)
	c.Model = d.text(d.primary, 0x0110)
	if p := d.find(d.primary, 0x8769, 4, 1); p != nil {
		off := d.order.Uint32(p)
		c.Lens = d.text(off, 0xa434)
		c.FocalMM = d.rational(off, 0x920a)
		c.Aperture = d.rational(off, 0x829d)
		c.ExposureSeconds = d.rational(off, 0x829a)
		if v := d.find(off, 0x8827, 3, 1); v != nil {
			c.ISO = d.order.Uint16(v)
		}
	}
	return c
}

func (m MediaItem) CameraDetails() string { return m.Camera.String() }

func (c Camera) String() string {
	var parts []string
	for _, v := range []string{strings.TrimSpace(c.Make + " " + c.Model), c.Lens} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	if c.FocalMM > 0 {
		parts = append(parts, fmt.Sprintf("%.4g mm", c.FocalMM))
	}
	if c.Aperture > 0 {
		parts = append(parts, fmt.Sprintf("f/%.3g", c.Aperture))
	}
	if n := c.ExposureSeconds; n > 0 {
		if n < 0.5 {
			parts = append(parts, fmt.Sprintf("1/%.0f s", 1/n))
		} else {
			parts = append(parts, fmt.Sprintf("%.4g s", n))
		}
	}
	if c.ISO > 0 {
		parts = append(parts, fmt.Sprintf("ISO %d", c.ISO))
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
