package gallery

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
)

const (
	// MaxThumbSourceBytes caps raw cover/hero file bytes decoded into memory.
	MaxThumbSourceBytes = 20 << 20 // 20 MiB
	// MaxThumbSourcePixels guards against decompression bombs before full decode.
	MaxThumbSourcePixels = 36_000_000 // 36 MP
	// ThumbJPEGQuality is the Baseline JPEG quality used for thumbnail outputs.
	ThumbJPEGQuality = 85
)

var (
	// ErrInvalidThumbWidth is returned when ?w= is missing or outside the whitelist.
	ErrInvalidThumbWidth = errors.New("thumbnail width must be 300 or 600")
	// ErrUnsupportedThumbFormat is returned when source image bytes cannot be decoded as JPEG or PNG.
	ErrUnsupportedThumbFormat = errors.New("unsupported thumbnail image format")
	// ErrThumbSourceTooLarge is returned when source image exceeds memory or pixel guards.
	ErrThumbSourceTooLarge = errors.New("thumbnail source image exceeds safety limits")
)

// ParseThumbWidth validates the fixed thumbnail width whitelist (300 or 600).
func ParseThumbWidth(raw string) (int, error) {
	switch raw {
	case "300":
		return 300, nil
	case "600":
		return 600, nil
	default:
		return 0, fmt.Errorf("%w: got %q", ErrInvalidThumbWidth, raw)
	}
}

// GenerateThumbnail downscales JPEG or PNG bytes to targetW using pure-Go
// box/area-averaging resampling. Source images with width <= targetW are
// returned untouched (never upscaled). Alpha-bearing PNGs stay PNG; all other
// decoded images are encoded as Baseline JPEG (q=85) without white compositing.
func GenerateThumbnail(raw []byte, origMime string, targetW int) (out []byte, contentType string, resized bool, err error) {
	if targetW != 300 && targetW != 600 {
		return nil, "", false, fmt.Errorf("%w: %d", ErrInvalidThumbWidth, targetW)
	}
	if len(raw) == 0 {
		return nil, "", false, fmt.Errorf("%w: empty image data", ErrUnsupportedThumbFormat)
	}
	if len(raw) > MaxThumbSourceBytes {
		return nil, "", false, fmt.Errorf("%w: %d bytes > %d", ErrThumbSourceTooLarge, len(raw), MaxThumbSourceBytes)
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, "", false, fmt.Errorf("%w: %v", ErrUnsupportedThumbFormat, err)
	}
	if format != "jpeg" && format != "png" {
		return nil, "", false, fmt.Errorf("%w: %q", ErrUnsupportedThumbFormat, format)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", false, fmt.Errorf("%w: invalid dimensions %dx%d", ErrUnsupportedThumbFormat, cfg.Width, cfg.Height)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxThumbSourcePixels {
		return nil, "", false, fmt.Errorf("%w: %dx%d pixels > %d", ErrThumbSourceTooLarge, cfg.Width, cfg.Height, MaxThumbSourcePixels)
	}

	resolvedMime := origMime
	if resolvedMime == "" {
		if format == "png" {
			resolvedMime = "image/png"
		} else {
			resolvedMime = "image/jpeg"
		}
	}

	// Never upscale small images.
	if cfg.Width <= targetW {
		return raw, resolvedMime, false, nil
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", false, fmt.Errorf("%w: decode %v", ErrUnsupportedThumbFormat, err)
	}

	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= targetW {
		return raw, resolvedMime, false, nil
	}

	nw := targetW
	nh := int(math.Round(float64(sh) * float64(targetW) / float64(sw)))
	if nh < 1 {
		nh = 1
	}

	dst, hasAlpha := resizeAreaNRGBA(src, nw, nh)

	var buf bytes.Buffer
	if format == "png" && hasAlpha {
		if err := png.Encode(&buf, dst); err != nil {
			return nil, "", false, fmt.Errorf("encode png thumbnail: %w", err)
		}
		return buf.Bytes(), "image/png", true, nil
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: ThumbJPEGQuality}); err != nil {
		return nil, "", false, fmt.Errorf("encode jpeg thumbnail: %w", err)
	}
	return buf.Bytes(), "image/jpeg", true, nil
}

// resizeAreaNRGBA performs exact fractional box/area-averaging downsampling in
// premultiplied RGBA space and writes unpremultiplied NRGBA pixels. It also
// reports whether any sampled source pixel or output pixel is translucent.
func resizeAreaNRGBA(src image.Image, nw, nh int) (*image.NRGBA, bool) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	hasAlpha := false

	scaleX := float64(sw) / float64(nw)
	scaleY := float64(sh) / float64(nh)

	for dy := 0; dy < nh; dy++ {
		sy0 := float64(dy) * scaleY
		sy1 := float64(dy+1) * scaleY
		iyStart := int(math.Floor(sy0))
		iyEnd := int(math.Ceil(sy1))
		if iyEnd > sh {
			iyEnd = sh
		}

		for dx := 0; dx < nw; dx++ {
			sx0 := float64(dx) * scaleX
			sx1 := float64(dx+1) * scaleX
			ixStart := int(math.Floor(sx0))
			ixEnd := int(math.Ceil(sx1))
			if ixEnd > sw {
				ixEnd = sw
			}

			var sumR, sumG, sumB, sumA, sumW float64
			for sy := iyStart; sy < iyEnd; sy++ {
				wy := math.Min(float64(sy+1), sy1) - math.Max(float64(sy), sy0)
				if wy <= 0 {
					continue
				}
				srcY := sb.Min.Y + sy
				for sx := ixStart; sx < ixEnd; sx++ {
					wx := math.Min(float64(sx+1), sx1) - math.Max(float64(sx), sx0)
					if wx <= 0 {
						continue
					}
					w := wx * wy
					r16, g16, b16, a16 := src.At(sb.Min.X+sx, srcY).RGBA()
					if a16 < 0xffff {
						hasAlpha = true
					}
					sumR += float64(r16) * w
					sumG += float64(g16) * w
					sumB += float64(b16) * w
					sumA += float64(a16) * w
					sumW += w
				}
			}

			off := dst.PixOffset(dx, dy)
			if sumW <= 0 || sumA <= 0 {
				dst.Pix[off+0] = 0
				dst.Pix[off+1] = 0
				dst.Pix[off+2] = 0
				dst.Pix[off+3] = 0
				hasAlpha = true
				continue
			}

			// Unpremultiply RGB by premultiplied alpha sumA, then scale alpha to 0..255.
			r := clampByte(int(math.Round((sumR / sumA) * 255.0)))
			g := clampByte(int(math.Round((sumG / sumA) * 255.0)))
			b := clampByte(int(math.Round((sumB / sumA) * 255.0)))
			a := clampByte(int(math.Round((sumA / sumW) / 257.0)))
			if a < 255 {
				hasAlpha = true
			}
			dst.Pix[off+0] = uint8(r)
			dst.Pix[off+1] = uint8(g)
			dst.Pix[off+2] = uint8(b)
			dst.Pix[off+3] = uint8(a)
		}
	}
	return dst, hasAlpha
}
