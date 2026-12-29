package tagger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func artView(t *testing.T, path string) *rawmeta.Artwork {
	t.Helper()
	a, err := rawmeta.ReadArtwork(path)
	mustOK(t, err)
	return a
}
func pngBack(t *testing.T) []byte {
	var b bytes.Buffer
	mustOK(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 41, 37))))
	return b.Bytes()
}

func synthTrack(t *testing.T, path string, opts ...string) {
	t.Helper()
	args := []string{"-v", "error", "-f", "lavfi", "-i", "sine=duration=0.41", "-ar", "44100"}
	args = append(args, opts...)
	out, err := exec.Command("ffmpeg", append(args, path)...).CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
}

func checkEdit(t *testing.T, path string, target int, edit func([]byte) error) {
	t.Helper()
	r, _ := requireMediaTools(t)
	ctx := context.Background()
	before := artView(t, path)
	if i, err := before.Primary(); err != nil || i != target || len(before.Pictures) != 3 {
		t.Fatalf("primary %d: %v", i, err)
	}
	pcm, err := r.PCMHash(ctx, path)
	mustOK(t, err)
	frames, err := before.AudioDigest(path)
	mustOK(t, err)
	jpeg := makeJPEG(t, 128, 128)
	mustOK(t, edit(jpeg))
	after := artView(t, path)
	mustOK(t, before.Verify(after, jpeg))
	got, err := r.PCMHash(ctx, path)
	mustOK(t, err)
	audio, err := after.AudioDigest(path)
	mustOK(t, err)
	if got != pcm || audio != frames {
		t.Fatal("audio changed")
	}
	if !bytes.Equal(after.Pictures[target].Data, jpeg) || bytes.Equal(before.Pictures[target].Data, jpeg) {
		t.Fatal("wrong target")
	}
	for i, p := range before.Pictures {
		if i != target && !bytes.Equal(p.Raw, after.Pictures[i].Raw) {
			t.Fatalf("changed block %d", i)
		}
	}
	rm, err := rawmeta.ReadFile(path)
	mustOK(t, err)
	if len(rm.EmbeddedCovers) != 3 || rm.EmbeddedCovers[target].Width != 128 {
		t.Fatalf("diagnostic readback: %+v", rm.EmbeddedCovers)
	}
	// Corrupt the final, unselected block length. The edit must fail
	// without publishing a partial result.
	data, err := os.ReadFile(path)
	mustOK(t, err)
	i := after.Pictures[2].Offset
	switch filepath.Ext(path) {
	case ".flac":
		i++
	case ".mp3":
		i += 4
	}
	data[i] = 0xff
	mustOK(t, os.WriteFile(path, data, 0600))
	if edit(jpeg) == nil {
		t.Fatal("corrupt ancillary picture accepted")
	}
	check, err := os.ReadFile(path)
	mustOK(t, err)
	if !bytes.Equal(check, data) {
		t.Fatal("failed edit modified file")
	}
}

func TestMultiAPIC(t *testing.T) {
	requireMediaTools(t)
	for _, v := range []byte{3, 4} {
		t.Run(fmt.Sprint(v), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "staged.mp3")
			synthTrack(t, path, "-id3v2_version", "0")
			audio, err := os.ReadFile(path)
			mustOK(t, err)
			var body []byte
			for i, pic := range [][]byte{pngBack(t), makeJPEG(t, 920, 900), makeJPEG(t, 102, 96)} {
				mime := "image/jpeg"
				if i == 0 {
					mime = "image/png"
				}
				p := append([]byte{1}, mime...)
				p = append(p, 0, []byte{4, 3, 6}[i], 0xff, 0xfe, byte('A'+i), 0, 0, 0)
				p = append(p, pic...)
				body = append(body, "APIC"...)
				if v == 3 {
					body = big.AppendUint32(body, uint32(len(p)))
				} else {
					body = append(body, encodeSyncsafe(len(p))...)
				}
				body = append(body, 0, 0)
				body = append(body, p...)
			}
			header := append([]byte{'I', 'D', '3', v, 0, 0}, encodeSyncsafe(len(body))...)
			mustOK(t, os.WriteFile(path, append(append(header, body...), audio...), 0600))
			checkEdit(t, path, 1, func(j []byte) error { return WriteMP3(path, TagPatch{Title: strPtr("世界")}, j) })
		})
	}
}

func box(name string, b []byte) []byte {
	h := big.AppendUint32(nil, uint32(len(b)+8))
	return append(append(h, name...), b...)
}
func TestMultiCovr(t *testing.T) {
	requireMediaTools(t)
	for _, fast := range []bool{false, true} {
		t.Run(fmt.Sprintf("faststart=%t", fast), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "staged.m4a")
			opts := []string{"-c:a", "alac"}
			if fast {
				opts = append(opts, "-movflags", "+faststart")
			}
			synthTrack(t, path, opts...)
			src, err := os.ReadFile(path)
			mustOK(t, err)
			var data []byte
			for i, img := range [][]byte{makeJPEG(t, 900, 900), pngBack(t), makeJPEG(t, 64, 64)} {
				kind := byte(13)
				if i == 1 {
					kind = 14
				}
				data = append(data, box("data", append([]byte{0, 0, 0, kind, 0, 0, 0, byte(i)}, img...))...)
			}
			covr := box("covr", data)
			var pos int
			for _, k := range []string{"moov", "udta", "meta", "ilst"} {
				i := bytes.Index(src, []byte(k)) - 4
				if i < 0 {
					t.Fatal(k)
				}
				n := int(big.Uint32(src[i:]))
				pos = i + n
				big.PutUint32(src[i:], uint32(n+len(covr)))
			}
			if fast {
				i := bytes.Index(src, []byte("stco")) + 12
				big.PutUint32(src[i:], big.Uint32(src[i:])+uint32(len(covr)))
			}
			out := append(bytes.Clone(src[:pos]), covr...)
			out = append(out, src[pos:]...)
			mustOK(t, os.WriteFile(path, out, 0600))
			checkEdit(t, path, 0, func(j []byte) error { return WriteMP4(context.Background(), path, TagPatch{}, j, Options{}) })
		})
	}
}

func addFLACArt(t *testing.T, src, dst string) {
	in, err := os.Open(src)
	mustOK(t, err)
	defer in.Close()
	out, err := os.Create(dst)
	mustOK(t, err)
	_, err = io.CopyN(out, in, 42)
	mustOK(t, err)
	// APPLICATION, front between two scans, then original comments and padding.
	_, err = out.Write([]byte("\x02\x00\x00\x08TEST\x00\xff\x00\x01"))
	mustOK(t, err)
	for i, img := range [][]byte{pngBack(t), makeJPEG(t, 990, 990), makeJPEG(t, 72, 72)} {
		meta, err := rawmeta.InspectImageBytes(img)
		mustOK(t, err)
		b := big.AppendUint32(nil, []uint32{4, 3, 6}[i])
		for _, s := range []string{meta.MIMEType, []string{"back", "正面", "disc"}[i]} {
			b = big.AppendUint32(b, uint32(len(s)))
			b = append(b, s...)
		}
		for _, n := range []int{meta.Width, meta.Height, 24, 0, len(img)} {
			b = big.AppendUint32(b, uint32(n))
		}
		b = append(b, img...)
		_, err = out.Write(big.AppendUint32(nil, 6<<24|uint32(len(b))))
		mustOK(t, err)
		_, err = out.Write(b)
		mustOK(t, err)
	}
	_, err = io.Copy(out, in)
	mustOK(t, err)
	mustOK(t, out.Close())
}

func TestMultiFLAC(t *testing.T) {
	requireMediaTools(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "staged.flac")
	src := filepath.Join(dir, "src.flac")
	synthTrack(t, src)
	addFLACArt(t, src, path)
	checkEdit(t, path, 1, func(j []byte) error { return WriteFLAC(context.Background(), path, TagPatch{}, j, Options{}) })
}

func fileSum(t *testing.T, path string) string {
	f, err := os.Open(path)
	mustOK(t, err)
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	mustOK(t, err)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestLargeH010(t *testing.T) {
	if testing.Short() {
		t.Skip("large fixture")
	}
	r, _ := requireMediaTools(t)
	dir := t.TempDir()
	base := filepath.Join(dir, "base.flac")
	cmd := exec.Command(r.Binary(), "-v", "error", "-f", "lavfi", "-i", "anoisesrc=duration=320:sample_rate=48000:seed=42", "-sample_fmt", "s16", "-compression_level", "0", base)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	native := filepath.Join(dir, "native.flac")
	addFLACArt(t, base, native)
	wrapped := filepath.Join(dir, "wrapped.flac")
	dst := filepath.Join(dir, "stage.flac")
	f, err := os.Create(wrapped)
	mustOK(t, err)
	_, err = f.Write([]byte("ID3\x04\x00\x00\x00\x00\x00\x04\x00\x00\x00\x00"))
	mustOK(t, err)
	in, err := os.Open(native)
	mustOK(t, err)
	size, err := io.Copy(f, in)
	mustOK(t, err)
	mustOK(t, in.Close())
	if size < 25<<20 {
		t.Fatal("expected large FLAC")
	}
	tail := bytes.Repeat([]byte{0x51}, 64<<10)
	copy(tail[211:], "QMCI")
	copy(tail[len(tail)-32:], "APETAGEX")
	_, err = f.Write(tail)
	mustOK(t, err)
	mustOK(t, f.Close())
	digest := fileSum(t, wrapped)
	ctx := context.Background()
	var start, end runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&start)
	info, err := rawmeta.ReadFile(wrapped)
	mustOK(t, err)
	if info.LeadingTag == "" || info.TrailingTag != "QMCI/APETAGEX" || len(info.EmbeddedCovers) != 3 {
		t.Fatalf("detection: %+v", info)
	}
	mustOK(t, StageCleanFLAC(ctx, wrapped, dst, digest))
	runtime.ReadMemStats(&end)
	allocated := end.TotalAlloc - start.TotalAlloc
	t.Logf("native=%d B, detect+stage Go TotalAlloc=%d B", size, allocated)
	if allocated > 12<<20 {
		t.Fatalf("whole-track allocation: %d", allocated)
	}
	if fileSum(t, wrapped) != digest || fileSum(t, native) != fileSum(t, dst) {
		t.Fatal("source or native bytes changed")
	}
	actual, err := rawmeta.ReadFile(dst)
	mustOK(t, err)
	if actual.StreamInfoMD5 != info.StreamInfoMD5 || actual.LeadingTag != "" || actual.TrailingTag != "" {
		t.Fatal("STREAMINFO/wrapper mismatch")
	}
	mustOK(t, artView(t, wrapped).Verify(artView(t, dst), nil))
	pcm, err := r.PCMHash(ctx, native)
	mustOK(t, err)
	got, err := r.PCMHash(ctx, dst)
	mustOK(t, err)
	if got != pcm {
		t.Fatal("PCM changed")
	}
	if StageCleanFLAC(ctx, wrapped, dst, digest) == nil {
		t.Fatal("reused existing destination")
	}
}
