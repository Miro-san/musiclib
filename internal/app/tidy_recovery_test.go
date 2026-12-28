package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
)

func TestTidyRecoveryRechecksPublishedAlbum(t *testing.T) {
	for _, tc := range []struct {
		name, phase string
		bad         bool
	}{
		{"rename-before-done", "intent", false}, {"missing-audio", "done", true}, {"changed-audio", "done", true}, {"wrong-manifest", "done", true}, {"db-required", "done", true}, {"broken-log", "done", true}, {"ledger-done-index-pending", "done", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			wal := filepath.Join(dir, "events.jsonl")
			idx := filepath.Join(dir, "processed.jsonl")
			dest := filepath.Join(dir, "album")
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			must(os.Mkdir(dest, 0755))
			audio := filepath.Join(dest, "01.mp3")
			must(os.WriteFile(audio, []byte("bytes"), 0644))
			digest, err := localfs.HashFile(audio)
			must(err)
			m := tidy.TidyManifest{SchemaVersion: tidy.ManifestSchemaVersion, RequestHash: "req", ArchiveRootID: "archive", TargetRelDir: "album", AlbumFingerprint: "album-fp", Artifacts: []tidy.ManifestArtifact{{RelPath: "01.mp3", SizeBytes: 5, Role: "audio", SHA256: digest}}}
			if tc.name == "db-required" || tc.name == "ledger-done-index-pending" {
				m.CollectionIntent.Claim = true
			}
			ev := tidy.WALEntry{RequestHash: m.RequestHash, AlbumIndex: 0, Step: "atomic_commit", Phase: tc.phase, TargetDir: dest, TargetRelDir: m.TargetRelDir, ArchiveRootID: m.ArchiveRootID, AlbumFingerprint: m.AlbumFingerprint, CollectionIntent: m.CollectionIntent}
			if tc.name == "wrong-manifest" {
				m.RequestHash = "other"
			}
			b, err := json.Marshal(m)
			must(err)
			must(os.WriteFile(filepath.Join(dest, "tidy-manifest.json"), b, 0644))
			must(appendWAL(wal, ev))
			switch tc.name {
			case "missing-audio":
				must(os.Remove(audio))
			case "changed-audio":
				must(os.WriteFile(audio, []byte("BYTES"), 0644))
			case "broken-log":
				must(localfs.AppendLineSynced(wal, []byte("{")))
			case "ledger-done-index-pending":
				ev.Step = "ledger_and_asset"
				must(appendWAL(wal, ev))
			}
			var out, errs bytes.Buffer
			for i := 0; i < 2; i++ {
				code := RunTidy([]string{"resume", "--wal", wal, "--processed-index", idx, "--json"}, &out, &errs)
				if (code != ExitOK) != tc.bad {
					t.Fatalf("unexpected status %d: %s %s", code, out.String(), errs.String())
				}
			}
			b, err = os.ReadFile(idx)
			if tc.bad {
				if !os.IsNotExist(err) {
					t.Fatalf("unexpected index %q", b)
				}
				return
			}
			must(err)
			if bytes.Count(b, []byte("\n")) != 1 {
				t.Fatalf("expected one index record, got %q", b)
			}
		})
	}
}
