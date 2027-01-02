package gallery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
)

// CoverMetadata holds decoded dimensions, MIME type, SHA-256 digest, and the
// extracted dominant RGB string ("R,G,B") for a cover image.
type CoverMetadata struct {
	MimeType    string `json:"mime_type"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	DominantRGB string `json:"dominant_rgb"`
	SHA256      string `json:"sha256"`
}

// AnalyzeCoverImage decodes a JPEG or PNG image from raw bytes, verifies its
// dimensions, computes its lowercase hex SHA-256 digest, and extracts a
// deterministic dominant RGB ambient color.
func AnalyzeCoverImage(data []byte) (CoverMetadata, error) {
	if len(data) == 0 {
		return CoverMetadata{}, fmt.Errorf("%w: cover image data is empty", ErrInvalidGalleryInput)
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])

	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return CoverMetadata{}, fmt.Errorf("%w: decode cover image: %v", ErrInvalidGalleryInput, err)
	}
	var mimeType string
	switch format {
	case "jpeg":
		mimeType = "image/jpeg"
	case "png":
		mimeType = "image/png"
	default:
		return CoverMetadata{}, fmt.Errorf("%w: unsupported cover image format %q (only jpeg and png are supported)", ErrInvalidGalleryInput, format)
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return CoverMetadata{}, fmt.Errorf("%w: invalid cover image dimensions %dx%d", ErrInvalidGalleryInput, w, h)
	}

	return CoverMetadata{
		MimeType:    mimeType,
		Width:       w,
		Height:      h,
		DominantRGB: ExtractDominantRGB(img),
		SHA256:      sha,
	}, nil
}

type colorBucket struct {
	sumR   float64
	sumG   float64
	sumB   float64
	count  int
	weight float64
}

// ExtractDominantRGB deterministically samples an image on at most a 64x64
// grid, filters out transparent, near-black, near-white, and very
// low-saturation background pixels, and picks the strongest 4-bit-per-channel
// color bucket weighted by saturation. When no chromatic pixels survive (such
// as pure black, pure white, or grayscale covers), it falls back safely to the
// average color of all opaque pixels (or "0,0,0" if none exist).
func ExtractDominantRGB(img image.Image) string {
	if img == nil {
		return "0,0,0"
	}
	b := img.Bounds()
	dx, dy := b.Dx(), b.Dy()
	if dx <= 0 || dy <= 0 {
		return "0,0,0"
	}

	stepX := (dx + 63) / 64
	stepY := (dy + 63) / 64
	if stepX < 1 {
		stepX = 1
	}
	if stepY < 1 {
		stepY = 1
	}

	buckets := make(map[int]*colorBucket)
	var allSumR, allSumG, allSumB float64
	allCount := 0
	chromaticCount := 0
	achromaticOrDarkCount := 0

	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x1000 {
				continue
			}

			var r, g, bl int
			if a16 < 0xffff {
				r = clampByte(int(math.Round(float64(r16) * 255.0 / float64(a16))))
				g = clampByte(int(math.Round(float64(g16) * 255.0 / float64(a16))))
				bl = clampByte(int(math.Round(float64(b16) * 255.0 / float64(a16))))
			} else {
				r = int(r16 >> 8)
				g = int(g16 >> 8)
				bl = int(b16 >> 8)
			}

			allSumR += float64(r)
			allSumG += float64(g)
			allSumB += float64(bl)
			allCount++

			maxC := max(r, g, bl)
			minC := min(r, g, bl)
			chroma := maxC - minC
			if maxC < 26 || minC > 230 || chroma < 16 {
				achromaticOrDarkCount++
				continue
			}
			hsvSat := float64(chroma) / float64(maxC)
			if hsvSat < 0.18 {
				achromaticOrDarkCount++
				continue
			}

			key := ((r >> 4) << 8) | ((g >> 4) << 4) | (bl >> 4)
			bk, ok := buckets[key]
			if !ok {
				bk = &colorBucket{}
				buckets[key] = bk
			}
			bk.sumR += float64(r)
			bk.sumG += float64(g)
			bk.sumB += float64(bl)
			bk.count++
			bk.weight += 1.0 + 1.5*hsvSat
			chromaticCount++
		}
	}

	if len(buckets) == 0 {
		if allCount == 0 {
			return "0,0,0"
		}
		return formatRGB(
			allSumR/float64(allCount),
			allSumG/float64(allCount),
			allSumB/float64(allCount),
		)
	}

	// Tiny-accent guard: when a cover is overwhelmingly dark/grayscale/white
	// (>= 85%) and chromatic pixels occupy < 4% of the sampled canvas (e.g. a
	// small bright-yellow title on a black sleeve), avoid letting the accent
	// hijack the ambient backdrop and fall back to the neutral opaque average.
	if allCount > 0 &&
		float64(chromaticCount)/float64(allCount) < 0.04 &&
		float64(achromaticOrDarkCount)/float64(allCount) >= 0.85 {
		return formatRGB(
			allSumR/float64(allCount),
			allSumG/float64(allCount),
			allSumB/float64(allCount),
		)
	}

	bestKey := -1
	var best *colorBucket
	for key, bk := range buckets {
		if best == nil ||
			bk.weight > best.weight ||
			(bk.weight == best.weight && bk.count > best.count) ||
			(bk.weight == best.weight && bk.count == best.count && key < bestKey) {
			bestKey = key
			best = bk
		}
	}

	return formatRGB(
		best.sumR/float64(best.count),
		best.sumG/float64(best.count),
		best.sumB/float64(best.count),
	)
}

func formatRGB(r, g, b float64) string {
	return fmt.Sprintf("%d,%d,%d",
		clampByte(int(math.Round(r))),
		clampByte(int(math.Round(g))),
		clampByte(int(math.Round(b))),
	)
}

func clampByte(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}
