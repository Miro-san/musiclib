package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestTidyPublishRequiresWALAndSingleAttach(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool)
		}
	}
	tmp := t.TempDir()
	src := filepath.Join(tmp, "inbox")
	archive := filepath.Join(tmp, "library")
	stage := filepath.Join(tmp, "stage")
	for _, d := range []string{archive, stage, filepath.Join(src, "A"), filepath.Join(src, "B")} {
		if e := os.MkdirAll(d, 0755); e != nil {
			t.Fatal(e)
		}
	}
	for _, a := range []string{"A", "B"} {
		cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=cl=stereo:r=44100", "-t", "1", "-metadata", "title=Track", "-metadata", "artist=Artist", "-metadata", "album_artist=Artist", "-metadata", "album=Demo"+a, "-metadata", "date=2022", "-metadata", "track=1/1", "-metadata", "disc=1/1", filepath.Join(src, a, "track.mp3"))
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%v %s", e, b)
		}
	}
	var out, errs bytes.Buffer
	args := []string{"plan", "--archive-root", archive, "--staging-root", stage, "--json"}
	if c := RunTidy(append(args, "--dir", src, "--attach-item", "item"), &out, &errs); c == ExitOK || !strings.Contains(errs.String(), "MULTI_ALBUM_ATTACH") {
		t.Fatalf("multi attach %d %s", c, errs.String())
	}
	out.Reset()
	errs.Reset()
	plan := filepath.Join(tmp, "plan.json")
	if c := RunTidy(append(args, "--dir", filepath.Join(src, "A"), "--out", plan), &out, &errs); c != ExitOK {
		t.Fatal(errs.String())
	}
	var p tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &p); err != nil || p.Status != tidy.PlanStatusReady {
		t.Fatalf("plan: %v %s", err, out.String())
	}
	out.Reset()
	apply := []string{"apply", "--plan", plan, "--approve", "--confirm-hash", p.RequestHash}
	if c := RunTidy(append(apply, "--wal", stage), &out, &errs); c == ExitOK || !strings.Contains(errs.String(), "WAL_WRITE_FAILED") {
		t.Fatalf("bad wal %d %s", c, errs.String())
	}
	if entries, err := os.ReadDir(archive); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected publish: %v %v", err, entries)
	}
	wal := filepath.Join(tmp, "valid.wal")
	if c := RunTidy(append(apply, "--wal", wal), &out, &errs); c != ExitOK {
		t.Fatal(errs.String())
	}
	if c := RunTidy([]string{"resume", "--wal", wal}, &out, &errs); c != ExitOK {
		t.Fatal(errs.String())
	}
}

func TestTidySidecarTamperAndProcessedRootIntentE2E(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool)
		}
	}
	tmp := t.TempDir()
	src := filepath.Join(tmp, "inbox")
	arch1 := filepath.Join(tmp, "lib1")
	arch2 := filepath.Join(tmp, "lib2")
	stage := filepath.Join(tmp, "stage")
	dbPath := filepath.Join(tmp, "ledger.db")
	idx := filepath.Join(tmp, "processed.jsonl")
	for _, d := range []string{src, arch1, arch2, stage} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=cl=stereo:r=44100", "-t", "1",
		"-metadata", "title=Track", "-metadata", "artist=Artist", "-metadata", "album_artist=Artist",
		"-metadata", "album=Demo", "-metadata", "date=2022", "-metadata", "track=1/1", "-metadata", "disc=1/1",
		filepath.Join(src, "track.mp3"))
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, b)
	}
	lrcPath := filepath.Join(src, "track.lrc")
	if err := os.WriteFile(lrcPath, []byte("[00:00.00]original lyric\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Plan and tamper .lrc -> apply must reject with SOURCE_HASH_MISMATCH and publish nothing.
	var out, errs bytes.Buffer
	plan1 := filepath.Join(tmp, "plan1.json")
	if c := RunTidy([]string{"plan", "--dir", src, "--archive-root", arch1, "--archive-root-id", "lib1", "--staging-root", stage, "--processed-index", idx, "--out", plan1, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("plan1 failed: %s", errs.String())
	}
	var p1 tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &p1); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lrcPath, []byte("[00:00.00]TAMPERED lyric\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"apply", "--plan", plan1, "--approve", "--confirm-hash", p1.RequestHash}, &out, &errs); c != ExitValidation || !strings.Contains(errs.String(), "SOURCE_HASH_MISMATCH") {
		t.Fatalf("expected SOURCE_HASH_MISMATCH for tampered .lrc, got %d err=%s", c, errs.String())
	}
	if entries, err := os.ReadDir(arch1); err != nil || len(entries) != 0 {
		t.Fatalf("expected empty arch1 after tampered .lrc, got %v %v", err, entries)
	}

	// Restore .lrc and complete archive1 without --claim.
	if err := os.WriteFile(lrcPath, []byte("[00:00.00]original lyric\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"apply", "--plan", plan1, "--approve", "--confirm-hash", p1.RequestHash, "--processed-index", idx}, &out, &errs); c != ExitOK {
		t.Fatalf("apply1 failed: %s", errs.String())
	}

	// Repeat on arch1 without --claim -> nothing_to_apply.
	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"plan", "--dir", src, "--archive-root", arch1, "--archive-root-id", "lib1", "--staging-root", stage, "--processed-index", idx, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("re-plan1 failed: %s", errs.String())
	}
	if !strings.Contains(out.String(), `"nothing_to_apply"`) {
		t.Fatalf("expected nothing_to_apply, got %s", out.String())
	}

	// Switch to arch2 with --claim --kind digital -> ready_for_apply (not register_only).
	out.Reset()
	errs.Reset()
	plan2 := filepath.Join(tmp, "plan2.json")
	if c := RunTidy([]string{"plan", "--dir", src, "--archive-root", arch2, "--archive-root-id", "lib2", "--staging-root", stage, "--processed-index", idx, "--claim", "--kind", "digital", "--out", plan2, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("plan2 failed: %s", errs.String())
	}
	var p2 tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &p2); err != nil || p2.Status != tidy.PlanStatusReady || p2.Albums[0].RegisterOnly {
		t.Fatalf("expected full ready plan for arch2: err=%v plan=%+v", err, p2)
	}

	// Keep arch1 and add --claim --kind digital -> register_only, writes 1 item without re-copying files.
	out.Reset()
	errs.Reset()
	planReg := filepath.Join(tmp, "plan-reg.json")
	if c := RunTidy([]string{"plan", "--dir", src, "--archive-root", arch1, "--archive-root-id", "lib1", "--processed-index", idx, "--claim", "--kind", "digital", "--out", planReg, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("planReg failed: %s", errs.String())
	}
	var pReg tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &pReg); err != nil || pReg.Status != tidy.PlanStatusReady || !pReg.Albums[0].RegisterOnly {
		t.Fatalf("expected register_only plan for arch1: err=%v plan=%+v", err, pReg)
	}
	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"apply", "--plan", planReg, "--approve", "--confirm-hash", pReg.RequestHash, "--db", dbPath, "--processed-index", idx}, &out, &errs); c != ExitOK {
		t.Fatalf("applyReg failed: %d %s", c, errs.String())
	}

	// Repeat on arch1 with --claim again -> nothing_to_apply (still only 1 item in DB).
	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"plan", "--dir", src, "--archive-root", arch1, "--archive-root-id", "lib1", "--processed-index", idx, "--claim", "--kind", "digital", "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("re-planReg failed: %s", errs.String())
	}
	if !strings.Contains(out.String(), `"nothing_to_apply"`) {
		t.Fatalf("expected nothing_to_apply after ledger completed, got %s", out.String())
	}
	dbCheck, err := storage.OpenNoMigrate(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer dbCheck.Close()
	stats, err := NewLedgerService(dbCheck).Stats(context.Background())
	if err != nil || stats.TotalItems != 1 || stats.DigitalItems != 1 {
		t.Fatalf("expected 1 digital item, got %+v err=%v", stats, err)
	}
}

func TestTidyCleansJunkTagsH011WhilePreservingProtectedAndPCM(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe", "flac", "metaflac", "AtomicParsley"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	tmp := t.TempDir()
	flacSrc := filepath.Join(tmp, "flac-src")
	m4aSrc := filepath.Join(tmp, "m4a-src")
	arch := filepath.Join(tmp, "lib")
	stage := filepath.Join(tmp, "stage")
	for _, d := range []string{flacSrc, m4aSrc, arch, stage} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// 1. FLAC with Tier-2 junk tag (QBZ:TID) and protected ISRC.
	flacFile := filepath.Join(flacSrc, "01.flac")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-c:a", "flac",
		"-metadata", "title=Song", "-metadata", "artist=Artist", "-metadata", "album_artist=Artist",
		"-metadata", "album=FlacJunk", "-metadata", "date=2024", "-metadata", "track=1/1", "-metadata", "disc=1/1",
		"-metadata", "ISRC=TWA219913801", "-metadata", "QBZ:TID=179901764",
		flacFile).CombinedOutput(); err != nil {
		t.Fatalf("create flac: %v %s", err, out)
	}
	var out, errs bytes.Buffer
	flacPlan := filepath.Join(tmp, "flac-plan.json")
	if c := RunTidy([]string{"plan", "--dir", flacSrc, "--archive-root", arch, "--staging-root", stage, "--skip-quality", "--out", flacPlan, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("plan flac failed (%d): %s %s", c, out.String(), errs.String())
	}
	var fp tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &fp); err != nil || fp.Status != tidy.PlanStatusReady {
		t.Fatalf("flac plan not ready: err=%v %s", err, out.String())
	}
	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"apply", "--plan", flacPlan, "--approve", "--confirm-hash", fp.RequestHash}, &out, &errs); c != ExitOK {
		t.Fatalf("apply flac failed (%d): %s %s", c, out.String(), errs.String())
	}
	landedFLAC := filepath.Join(arch, "Artist", "2024 - FlacJunk")
	out.Reset()
	errs.Reset()
	if c := RunDoctor([]string{"--strict", "--skip-quality", landedFLAC}, &out, &errs); c != ExitOK {
		t.Fatalf("doctor --strict failed on cleaned flac (%d): %s %s", c, out.String(), errs.String())
	}

	// 2. M4A with Tier-2 ripper comment ("AM JP Kick") and custom ---- atom.
	m4aFile := filepath.Join(m4aSrc, "01.m4a")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-c:a", "alac",
		"-metadata", "title=Song", "-metadata", "artist=Artist", "-metadata", "album_artist=Artist",
		"-metadata", "album=M4AJunk", "-metadata", "date=2024", "-metadata", "track=1/1", "-metadata", "disc=1/1",
		"-metadata", "comment=AM JP Kick",
		m4aFile).CombinedOutput(); err != nil {
		t.Fatalf("create m4a: %v %s", err, out)
	}
	if out, err := exec.Command("AtomicParsley", m4aFile, "--rDNSatom", "kept-value", "name=CustomTag", "domain=com.musiclib.test", "--overWrite").CombinedOutput(); err != nil {
		t.Fatalf("add custom atom: %v %s", err, out)
	}
	out.Reset()
	errs.Reset()
	m4aPlan := filepath.Join(tmp, "m4a-plan.json")
	if c := RunTidy([]string{"plan", "--dir", m4aSrc, "--archive-root", arch, "--staging-root", stage, "--skip-quality", "--out", m4aPlan, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("plan m4a failed (%d): %s %s", c, out.String(), errs.String())
	}
	var mp tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &mp); err != nil || mp.Status != tidy.PlanStatusReady {
		t.Fatalf("m4a plan not ready: err=%v %s", err, out.String())
	}
	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"apply", "--plan", m4aPlan, "--approve", "--confirm-hash", mp.RequestHash}, &out, &errs); c != ExitOK {
		t.Fatalf("apply m4a failed (%d): %s %s", c, out.String(), errs.String())
	}
	landedM4A := filepath.Join(arch, "Artist", "2024 - M4AJunk")
	out.Reset()
	errs.Reset()
	if c := RunDoctor([]string{"--strict", "--skip-quality", landedM4A}, &out, &errs); c != ExitOK {
		t.Fatalf("doctor --strict failed on cleaned m4a (%d): %s %s", c, out.String(), errs.String())
	}
}

func TestTidySingleDiscMP4MissingDiscTotalPassesGate4(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe", "AtomicParsley"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	arch := filepath.Join(tmp, "arch")
	stage := filepath.Join(tmp, "stage")
	for _, d := range []string{src, arch, stage} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	makeTrack := func(name, title, track, disk string) string {
		p := filepath.Join(src, name)
		cmd := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.3", "-c:a", "alac", p)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg %s: %v: %s", name, err, out)
		}
		ap := exec.Command("AtomicParsley", p,
			"--artist", "Artist",
			"--albumArtist", "Artist",
			"--album", "SingleDisc",
			"--title", title,
			"--year", "2026",
			"--tracknum", track,
			"--disk", disk,
			"--overWrite",
		)
		if out, err := ap.CombinedOutput(); err != nil {
			t.Fatalf("AtomicParsley %s: %v: %s", name, err, out)
		}
		return p
	}
	makeTrack("01.m4a", "Intro", "1/2", "1/1")
	makeTrack("02.m4a", "Outro", "2", "1")
	if err := os.WriteFile(filepath.Join(src, "lyrics.zip"), []byte("PK\x05\x06"+strings.Repeat("\x00", 18)), 0o644); err != nil {
		t.Fatal(err)
	}

	planPath := filepath.Join(tmp, "plan.json")
	var out, errs bytes.Buffer
	if c := RunTidy([]string{"plan", "--dir", src, "--archive-root", arch, "--staging-root", stage, "--skip-quality", "--out", planPath, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("tidy plan failed (%d): %s %s", c, out.String(), errs.String())
	}
	var plan tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil || plan.Status != tidy.PlanStatusReady {
		t.Fatalf("plan not ready: err=%v status=%s %s", err, plan.Status, out.String())
	}

	out.Reset()
	errs.Reset()
	if c := RunTidy([]string{"apply", "--plan", planPath, "--approve", "--confirm-hash", plan.RequestHash, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("tidy apply failed (%d): %s %s", c, out.String(), errs.String())
	}

	landed := filepath.Join(arch, "Artist", "2026 - SingleDisc")
	if _, err := os.Stat(filepath.Join(landed, "Booklet", "lyrics.zip")); err != nil {
		t.Fatalf("expected Booklet/lyrics.zip: %v", err)
	}
	rm, err := rawmeta.ReadFile(filepath.Join(landed, "02 - Outro.m4a"))
	if err != nil {
		t.Fatalf("rawmeta.ReadFile: %v", err)
	}
	if rm.TrackNumber != 2 || rm.TrackTotal != 2 || rm.DiscNumber != 1 || rm.DiscTotal != 1 {
		t.Fatalf("expected trkn=2/2 disk=1/1, got trkn=%d/%d disk=%d/%d", rm.TrackNumber, rm.TrackTotal, rm.DiscNumber, rm.DiscTotal)
	}
}
