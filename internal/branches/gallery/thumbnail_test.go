package gallery

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func makeTestJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeTestPNG(t *testing.T, w, h int, translucent bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if translucent && x < w/2 {
				img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 120, B: 200, A: 0})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 200, G: 60, B: 80, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestParseThumbWidthWhitelist(t *testing.T) {
	if w, err := ParseThumbWidth("300"); err != nil || w != 300 {
		t.Fatalf("ParseThumbWidth(300) = (%d, %v)", w, err)
	}
	if w, err := ParseThumbWidth("600"); err != nil || w != 600 {
		t.Fatalf("ParseThumbWidth(600) = (%d, %v)", w, err)
	}
	for _, bad := range []string{"", "0", "-1", "150", "299", "301", "599", "900", "1200", "abc", "300px"} {
		if _, err := ParseThumbWidth(bad); !errors.Is(err, ErrInvalidThumbWidth) {
			t.Fatalf("ParseThumbWidth(%q) err = %v, want ErrInvalidThumbWidth", bad, err)
		}
	}
}

func TestGenerateThumbnailJPEGAndNoUpscale(t *testing.T) {
	// 1200x800 -> w=300 => 300x200 JPEG
	src := makeTestJPEG(t, 1200, 800, color.RGBA{R: 40, G: 90, B: 180, A: 255})
	out, mime, resized, err := GenerateThumbnail(src, "image/jpeg", 300)
	if err != nil {
		t.Fatalf("GenerateThumbnail: %v", err)
	}
	if !resized || mime != "image/jpeg" {
		t.Fatalf("got resized=%v mime=%q, want true image/jpeg", resized, mime)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if format != "jpeg" || cfg.Width != 300 || cfg.Height != 200 {
		t.Fatalf("output = %s %dx%d, want jpeg 300x200", format, cfg.Width, cfg.Height)
	}

	// Smaller source (240x240) must not upscale.
	small := makeTestJPEG(t, 240, 240, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	outSmall, mimeSmall, resizedSmall, err := GenerateThumbnail(small, "image/jpeg", 300)
	if err != nil {
		t.Fatalf("GenerateThumbnail small: %v", err)
	}
	if resizedSmall || mimeSmall != "image/jpeg" || !bytes.Equal(outSmall, small) {
		t.Fatalf("expected small image to pass through untouched (resized=%v mime=%q)", resizedSmall, mimeSmall)
	}
}

func TestGenerateThumbnailPNGOpaqueVsAlpha(t *testing.T) {
	// Opaque PNG -> JPEG q=85
	opaque := makeTestPNG(t, 900, 900, false)
	outOpaque, mimeOpaque, resizedOpaque, err := GenerateThumbnail(opaque, "image/png", 300)
	if err != nil {
		t.Fatalf("GenerateThumbnail opaque png: %v", err)
	}
	if !resizedOpaque || mimeOpaque != "image/jpeg" {
		t.Fatalf("opaque PNG got resized=%v mime=%q, want true image/jpeg", resizedOpaque, mimeOpaque)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(outOpaque))
	if err != nil || format != "jpeg" || cfg.Width != 300 || cfg.Height != 300 {
		t.Fatalf("opaque PNG output = %s %dx%d err=%v", format, cfg.Width, cfg.Height, err)
	}

	// Translucent PNG -> stays PNG with alpha preserved (no white compositing)
	alpha := makeTestPNG(t, 900, 900, true)
	outAlpha, mimeAlpha, resizedAlpha, err := GenerateThumbnail(alpha, "image/png", 300)
	if err != nil {
		t.Fatalf("GenerateThumbnail alpha png: %v", err)
	}
	if !resizedAlpha || mimeAlpha != "image/png" {
		t.Fatalf("alpha PNG got resized=%v mime=%q, want true image/png", resizedAlpha, mimeAlpha)
	}
	decoded, format, err := image.Decode(bytes.NewReader(outAlpha))
	if err != nil || format != "png" {
		t.Fatalf("decode alpha output: format=%s err=%v", format, err)
	}
	if decoded.Bounds().Dx() != 300 || decoded.Bounds().Dy() != 300 {
		t.Fatalf("alpha PNG dims = %dx%d, want 300x300", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}
	_, _, _, leftA := decoded.At(20, 150).RGBA()
	if leftA != 0 {
		t.Fatalf("expected transparent left pixel alpha=0, got %d", leftA)
	}
	_, _, _, rightA := decoded.At(280, 150).RGBA()
	if rightA != 0xffff {
		t.Fatalf("expected opaque right pixel alpha=65535, got %d", rightA)
	}
}

func TestGenerateThumbnailUnsupportedAndInvalid(t *testing.T) {
	if _, _, _, err := GenerateThumbnail([]byte("not an image"), "image/webp", 300); !errors.Is(err, ErrUnsupportedThumbFormat) {
		t.Fatalf("expected ErrUnsupportedThumbFormat, got %v", err)
	}
	if _, _, _, err := GenerateThumbnail(nil, "image/jpeg", 300); !errors.Is(err, ErrUnsupportedThumbFormat) {
		t.Fatalf("expected ErrUnsupportedThumbFormat for empty, got %v", err)
	}
}
