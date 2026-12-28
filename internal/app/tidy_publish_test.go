package app

import (
	"bytes"
	"encoding/json"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
