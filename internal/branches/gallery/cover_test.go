package gallery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func solidImage(w, h int, c color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func parseRGBTuple(t *testing.T, rgb string) (int, int, int) {
	t.Helper()
	parts := strings.Split(rgb, ",")
	if len(parts) != 3 {
		t.Fatalf("rgb %q must have 3 comma-separated components", rgb)
	}
	r, errR := strconv.Atoi(parts[0])
	g, errG := strconv.Atoi(parts[1])
	b, errB := strconv.Atoi(parts[2])
	if errR != nil || errG != nil || errB != nil {
		t.Fatalf("invalid rgb %q", rgb)
	}
	return r, g, b
}

func TestAnalyzeCoverImageSolidAndFormats(t *testing.T) {
	pngBytes := encodePNG(t, solidImage(32, 24, color.NRGBA{R: 30, G: 120, B: 220, A: 255}))
	sum := sha256.Sum256(pngBytes)
	meta, err := AnalyzeCoverImage(pngBytes)
	if err != nil {
		t.Fatalf("AnalyzeCoverImage(png): %v", err)
	}
	if meta.MimeType != "image/png" || meta.Width != 32 || meta.Height != 24 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	if meta.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256 mismatch: got %s", meta.SHA256)
	}
	if meta.DominantRGB != "30,120,220" {
		t.Fatalf("dominant_rgb = %q, want 30,120,220", meta.DominantRGB)
	}

	jpgBytes := encodeJPEG(t, solidImage(40, 40, color.NRGBA{R: 200, G: 60, B: 40, A: 255}))
	jmeta, err := AnalyzeCoverImage(jpgBytes)
	if err != nil {
		t.Fatalf("AnalyzeCoverImage(jpeg): %v", err)
	}
	if jmeta.MimeType != "image/jpeg" || jmeta.Width != 40 || jmeta.Height != 40 {
		t.Fatalf("unexpected jpeg metadata: %+v", jmeta)
	}
	r, g, b := parseRGBTuple(t, jmeta.DominantRGB)
	if r < 180 || g > 80 || b > 60 {
		t.Fatalf("unexpected jpeg dominant rgb: %s", jmeta.DominantRGB)
	}
}

func TestExtractDominantRGBDarkWithAccent(t *testing.T) {
	img := solidImage(128, 128, color.NRGBA{R: 12, G: 12, B: 14, A: 255})
	// Paint a saturated crimson block covering ~10% of the canvas.
	for y := 40; y < 80; y++ {
		for x := 40; x < 80; x++ {
			img.Set(x, y, color.NRGBA{R: 210, G: 35, B: 55, A: 255})
		}
	}
	got := ExtractDominantRGB(img)
	r, g, b := parseRGBTuple(t, got)
	if r < 190 || g > 60 || b > 80 {
		t.Fatalf("expected crimson accent to dominate dark cover, got %q", got)
	}
	// Verify determinism across repeated calls.
	if got2 := ExtractDominantRGB(img); got2 != got {
		t.Fatalf("non-deterministic dominant rgb: %q vs %q", got, got2)
	}
}

func TestExtractDominantRGBDarkWithTinyHighSatAccent(t *testing.T) {
	cases := []struct {
		name   string
		accent color.NRGBA
	}{
		{name: "bright yellow logo", accent: color.NRGBA{R: 230, G: 194, B: 41, A: 255}},
		{name: "neon green logo", accent: color.NRGBA{R: 175, G: 230, B: 45, A: 255}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img := solidImage(128, 128, color.NRGBA{R: 14, G: 14, B: 16, A: 255})
			// Paint an 18x18 accent block (~2.0% of the 64x64 sampled canvas).
			for y := 50; y < 68; y++ {
				for x := 50; x < 68; x++ {
					img.Set(x, y, tc.accent)
				}
			}
			got := ExtractDominantRGB(img)
			r, g, b := parseRGBTuple(t, got)
			if max(r, g, b) >= 40 || max(r, g, b)-min(r, g, b) >= 16 {
				t.Fatalf("expected low-chroma dark neutral fallback for tiny accent, got %q", got)
			}
			if got2 := ExtractDominantRGB(img); got2 != got {
				t.Fatalf("non-deterministic dominant rgb: %q vs %q", got, got2)
			}
		})
	}
}

func TestExtractDominantRGBLightWithTinyAccent(t *testing.T) {
	img := solidImage(128, 128, color.NRGBA{R: 245, G: 245, B: 246, A: 255})
	// Paint an 18x18 bright-yellow block (~2.0% of the canvas).
	for y := 50; y < 68; y++ {
		for x := 50; x < 68; x++ {
			img.Set(x, y, color.NRGBA{R: 230, G: 194, B: 41, A: 255})
		}
	}
	got := ExtractDominantRGB(img)
	r, g, b := parseRGBTuple(t, got)
	if min(r, g, b) <= 225 {
		t.Fatalf("expected clean light neutral fallback for tiny accent, got %q", got)
	}
	if got2 := ExtractDominantRGB(img); got2 != got {
		t.Fatalf("non-deterministic dominant rgb: %q vs %q", got, got2)
	}
}

func TestExtractDominantRGBFallbackAndInvalid(t *testing.T) {
	if got := ExtractDominantRGB(solidImage(16, 16, color.Black)); got != "0,0,0" {
		t.Fatalf("pure black fallback = %q, want 0,0,0", got)
	}
	if got := ExtractDominantRGB(solidImage(16, 16, color.White)); got != "255,255,255" {
		t.Fatalf("pure white fallback = %q, want 255,255,255", got)
	}
	if got := ExtractDominantRGB(solidImage(16, 16, color.NRGBA{R: 120, G: 120, B: 120, A: 255})); got != "120,120,120" {
		t.Fatalf("gray fallback = %q, want 120,120,120", got)
	}
	if _, err := AnalyzeCoverImage(nil); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("empty data error = %v, want ErrInvalidGalleryInput", err)
	}
	if _, err := AnalyzeCoverImage([]byte("not an image")); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("invalid bytes error = %v, want ErrInvalidGalleryInput", err)
	}
}
