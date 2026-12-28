package tagger

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"

	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

// NormalizeEmbeddedCover ensures an embedded cover is a Baseline JPEG with its
// longest edge <= maxPx. If imgBytes is already a Baseline JPEG within maxPx,
// changed is false and the original bytes are returned untouched.
func NormalizeEmbeddedCover(imgBytes []byte, maxPx int) (jpegBytes []byte, changed bool, err error) {
	if maxPx <= 0 {
		maxPx = 800
	}
	info, _ := rawmeta.InspectImageBytes(imgBytes)
	maxDim := info.Width
	if info.Height > maxDim {
		maxDim = info.Height
	}
	if info.MIMEType == "image/jpeg" && !info.Progressive && maxDim > 0 && maxDim <= maxPx {
		return imgBytes, false, nil
	}

	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, false, fmt.Errorf("tagger: decode embedded cover: %w", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, false, fmt.Errorf("tagger: invalid embedded cover dimensions %dx%d", w, h)
	}
	dst := src
	if w > maxPx || h > maxPx {
		nw, nh := fitWithin(w, h, maxPx)
		dst = resizeBilinear(src, nw, nh)
	}
	var out bytes.Buffer
	// Go stdlib image/jpeg always emits Baseline Sequential JPEG (SOF0).
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90}); err != nil {
		return nil, false, fmt.Errorf("tagger: encode baseline jpeg: %w", err)
	}
	return out.Bytes(), true, nil
}

// PrepareExternalCoverJPEG returns external cover.jpg bytes. Existing JPEGs
// are kept byte-for-byte without re-encoding to preserve maximum quality; PNGs
// are converted to high-quality Baseline JPEG.
func PrepareExternalCoverJPEG(imgBytes []byte) ([]byte, error) {
	info, _ := rawmeta.InspectImageBytes(imgBytes)
	if info.MIMEType == "image/jpeg" {
		return imgBytes, nil
	}
	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, fmt.Errorf("tagger: decode external cover: %w", err)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, src, &jpeg.Options{Quality: 95}); err != nil {
		return nil, fmt.Errorf("tagger: encode external cover jpeg: %w", err)
	}
	return out.Bytes(), nil
}

func fitWithin(w, h, maxPx int) (int, int) {
	if w >= h {
		nh := int(math.Round(float64(h) * float64(maxPx) / float64(w)))
		if nh < 1 {
			nh = 1
		}
		return maxPx, nh
	}
	nw := int(math.Round(float64(w) * float64(maxPx) / float64(h)))
	if nw < 1 {
		nw = 1
	}
	return nw, maxPx
}

func resizeBilinear(src image.Image, nw, nh int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xRatio := float64(sw) / float64(nw)
	yRatio := float64(sh) / float64(nh)
	for y := 0; y < nh; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(sh-1) {
			sy = float64(sh - 1)
		}
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := sy - float64(y0)
		for x := 0; x < nw; x++ {
			sx := (float64(x)+0.5)*xRatio - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(sw-1) {
				sx = float64(sw - 1)
			}
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := sx - float64(x0)

			r00, g00, b00, a00 := src.At(sb.Min.X+x0, sb.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(sb.Min.X+x1, sb.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(sb.Min.X+x0, sb.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(sb.Min.X+x1, sb.Min.Y+y1).RGBA()

			interp := func(c00, c10, c01, c11 uint32) uint8 {
				top := float64(c00)*(1-wx) + float64(c10)*wx
				bot := float64(c01)*(1-wx) + float64(c11)*wx
				val := (top*(1-wy) + bot*wy) / 257.0
				if val < 0 {
					return 0
				}
				if val > 255 {
					return 255
				}
				return uint8(math.Round(val))
			}
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = interp(r00, r10, r01, r11)
			dst.Pix[off+1] = interp(g00, g10, g01, g11)
			dst.Pix[off+2] = interp(b00, b10, b01, b11)
			dst.Pix[off+3] = interp(a00, a10, a01, a11)
		}
	}
	return dst
}
