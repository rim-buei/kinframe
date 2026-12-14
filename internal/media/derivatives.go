package media

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"strings"

	"github.com/rim-buei/kinframe/internal/validation"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	thumbMaxEdge   = 320
	previewMaxEdge = 1280
	jpegQuality    = 85
)

// Derivative is an encoded JPEG plus dimensions.
type Derivative struct {
	JPEG   []byte
	Width  int
	Height int
}

// BuildImageDerivatives decodes an image and produces thumb + preview JPEGs.
func BuildImageDerivatives(raw []byte) (origW, origH int, thumb, preview Derivative, err error) {
	if err = checkImage(raw); err != nil {
		return
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, Derivative{}, Derivative{}, invalidImage
	}
	b := img.Bounds()
	origW, origH = b.Dx(), b.Dy()
	if origW <= 0 || origH <= 0 {
		return 0, 0, Derivative{}, Derivative{}, invalidImage
	}
	// CatmullRom allocates scratch space proportional to source height times
	// destination width. Bound that intermediate even for tall panoramas.
	var src image.Image = img
	if max(origW, origH) > 2*previewMaxEdge {
		src = resize(img, 2*previewMaxEdge, xdraw.ApproxBiLinear)
	}
	small := resize(src, previewMaxEdge, xdraw.CatmullRom)
	small = orient(small, photoOrientation(raw))
	thumb, err = encodeJPEG(resize(small, thumbMaxEdge, xdraw.CatmullRom))
	if err != nil {
		return 0, 0, Derivative{}, Derivative{}, err
	}
	preview, err = encodeJPEG(small)
	if err != nil {
		return 0, 0, Derivative{}, Derivative{}, err
	}
	return origW, origH, thumb, preview, nil
}

// BuildVideoStubDerivatives returns placeholder thumb/preview JPEGs for videos.
func BuildVideoStubDerivatives() (thumb, preview Derivative, err error) {
	thumb, err = solidJPEG(thumbMaxEdge, thumbMaxEdge*3/4, color.RGBA{R: 40, G: 50, B: 55, A: 255})
	if err != nil {
		return Derivative{}, Derivative{}, err
	}
	preview, err = solidJPEG(previewMaxEdge, previewMaxEdge*3/4, color.RGBA{R: 40, G: 50, B: 55, A: 255})
	return thumb, preview, err
}

func resize(src image.Image, maxEdge int, scaler xdraw.Scaler) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := fit(w, h, maxEdge)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	scaler.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func encodeJPEG(dst *image.RGBA) (Derivative, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return Derivative{}, err
	}
	return Derivative{JPEG: buf.Bytes(), Width: dst.Rect.Dx(), Height: dst.Rect.Dy()}, nil
}

func solidJPEG(w, h int, c color.Color) (Derivative, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	return encodeJPEG(img)
}

func fit(w, h, maxEdge int) (int, int) {
	if w <= 0 || h <= 0 {
		return maxEdge, maxEdge
	}
	if w <= maxEdge && h <= maxEdge {
		return w, h
	}
	if w >= h {
		return maxEdge, max(1, h*maxEdge/w)
	}
	return max(1, w*maxEdge/h), maxEdge
}

func classifyContentType(ct, filename string) (Kind, error) {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	name := strings.ToLower(filename)
	switch {
	case strings.HasPrefix(ct, "image/jpeg"), strings.HasPrefix(ct, "image/png"),
		strings.HasPrefix(ct, "image/gif"), strings.HasPrefix(ct, "image/webp"),
		strings.HasSuffix(name, ".jpg"), strings.HasSuffix(name, ".jpeg"),
		strings.HasSuffix(name, ".png"), strings.HasSuffix(name, ".gif"), strings.HasSuffix(name, ".webp"):
		return KindPhoto, nil
	case strings.HasPrefix(ct, "video/"),
		strings.HasSuffix(name, ".mp4"), strings.HasSuffix(name, ".mov"),
		strings.HasSuffix(name, ".webm"), strings.HasSuffix(name, ".m4v"):
		return KindVideo, nil
	default:
		return "", validation.Error("unsupported content type")
	}
}

// orient works on the bounded preview, so a rotation never duplicates the
// full-resolution decode. Both exported JPEGs contain upright pixels.
func orient(src *image.RGBA, orientation uint16) *image.RGBA {
	if orientation <= 1 || orientation > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if orientation >= 5 {
		w, h = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < src.Rect.Dy(); y++ {
		for x := 0; x < src.Rect.Dx(); x++ {
			dx, dy := x, y
			if orientation >= 5 {
				dx, dy = y, x
			}
			switch orientation {
			case 2, 3, 6, 7:
				dx = w - 1 - dx
			}
			switch orientation {
			case 3, 4, 7, 8:
				dy = h - 1 - dy
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return dst
}
