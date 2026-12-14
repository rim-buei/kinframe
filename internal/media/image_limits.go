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
	maxImagePixels = 52_000_000
	maxImageEdge   = 16_384
	invalidImage   = validation.Error("invalid image")
	largeImage     = validation.Error("image exceeds 52 megapixels or 16384 pixels per side")
)

func checkImage(raw []byte) error {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return invalidImage
	}
	if cfg.Width > maxImageEdge || cfg.Height > maxImageEdge || cfg.Width > maxImagePixels/cfg.Height {
		return largeImage
	}
	// For extended WebP, DecodeConfig reports the canvas. The decoder also
	// allocates from the independent VP8 or VP8L frame dimensions.
	if format == "webp" && !matchingWebPFrame(raw, cfg) {
		return invalidImage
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
