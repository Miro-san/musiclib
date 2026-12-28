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
