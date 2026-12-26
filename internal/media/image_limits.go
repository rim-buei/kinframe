package media

import (
	"bytes"
	"image"

	"github.com/rim-buei/kinframe/internal/validation"
	"golang.org/x/image/riff"
	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
)

const (
	maxImagePixels    = 52_000_000
	maxImageEdge      = 16_384
	maxPanoramaPixels = 80_000_000
	maxPanoramaEdge   = 32_768
	invalidImage      = validation.Error("invalid image")
	largeImage        = validation.Error("image exceeds pixel or edge limit")
)

func checkImage(raw []byte) error {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return invalidImage
	}
	if err := checkDimensions(format, cfg.Width, cfg.Height); err != nil {
		return err
	}
	// For extended WebP, DecodeConfig reports the canvas. The decoder also
	// allocates from the independent VP8 or VP8L frame dimensions.
	if format == "webp" && !matchingWebPFrame(raw, cfg) {
		return invalidImage
	}
	return nil
}

func checkDimensions(format string, width, height int) error {
	// Phone panoramas can exceed 60 MP. HEIF reaches this check as JPEG.
	// Keep the tighter limits for other decoders and ordinary aspect ratios.
	pixels, edge := maxImagePixels, maxImageEdge
	long, short := max(width, height), min(width, height)
	if format == "jpeg" && long/short >= 2 {
		pixels, edge = maxPanoramaPixels, maxPanoramaEdge
	}
	if long > edge || long > pixels/short {
		return largeImage
	}
	return nil
}

func matchingWebPFrame(raw []byte, canvas image.Config) bool {
	_, chunks, err := riff.NewReader(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	for {
		id, n, r, err := chunks.Next()
		if err != nil {
			return false
		}
		switch string(id[:]) {
		case "VP8 ":
			decoder := vp8.NewDecoder()
			decoder.Init(r, int(n))
			frame, err := decoder.DecodeFrameHeader()
			return err == nil && frame.Width == canvas.Width && frame.Height == canvas.Height
		case "VP8L":
			frame, err := vp8l.DecodeConfig(r)
			return err == nil && frame.Width == canvas.Width && frame.Height == canvas.Height
		}
	}
}
