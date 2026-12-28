package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestAssetLifecycleEndToEnd(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "ledger.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	ledger := NewLedgerService(db)
	artist, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Test Artist"})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{Input: core.CreateReleaseInput{
		Title:       "Test Album",
		ReleaseYear: intPtrHelper(2024),
		Artists: []core.CreateReleaseArtistInput{{
			ArtistID:     artist.Value.ID,
			Position:     1,
			Role:         core.RoleMain,
			CreditedName: "Test Artist",
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	item, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{
		ReleaseID: rel.Value.ID,
		Kind:      core.KindPhysical,
		Reason:    "owner bought CD",
		DecidedBy: "owner",
	}})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// Create primary and backup synthetic directories.
	primRoot := filepath.Join(tmp, "primary")
	bakRoot := filepath.Join(tmp, "backup")
	relDir := "Test Artist/2024 - Test Album"
	primDir := filepath.Join(primRoot, filepath.FromSlash(relDir))
	bakDir := filepath.Join(bakRoot, filepath.FromSlash(relDir))
	for _, d := range []string{primDir, bakDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "01 - Track.flac"), []byte("audio-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "cover.jpg"), []byte("cover-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var out, errBuf bytes.Buffer
	if code := RunAsset([]string{"location", "add", "--db", dbPath, "--root-id", "nas", "--name", "NAS", "--kind", "primary_library"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("location add nas failed (%d): %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := RunAsset([]string{"location", "add", "--db", dbPath, "--root-id", "cold", "--name", "Cold HDD", "--kind", "backup"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("location add cold failed (%d): %s", code, errBuf.String())
	}

	// Register primary copy.
	out.Reset()
	errBuf.Reset()
	if code := RunAsset([]string{
		"register", "--db", dbPath, "--item", item.Value.Item.ID, "--root-id", "nas",
		"--dir", primDir, "--rel-dir", relDir, "--provenance", "cd_rip", "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("asset register failed (%d): %s", code, errBuf.String())
	}
	var regResp struct {
		Registered struct {
			Copy struct {
				ID string `json:"id"`
			} `json:"copy"`
			FileSet struct {
				ID string `json:"id"`
			} `json:"file_set"`
		} `json:"registered"`
	}
	if err := json.Unmarshal(out.Bytes(), &regResp); err != nil {
		t.Fatalf("decode register resp: %v", err)
	}

	// After registering only primary, status must be digitized + single_copy_only.
	out.Reset()
	if code := RunAsset([]string{"status", "--db", dbPath, "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("asset status failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), `"single_copy_only"`) || !strings.Contains(out.String(), `"digitized"`) {
		t.Fatalf("expected digitized + single_copy_only, got:\n%s", out.String())
	}

	// Verify primary copy.
	out.Reset()
	if code := RunAsset([]string{"verify", "--db", dbPath, "--file-set", regResp.Registered.FileSet.ID, "--root-dir", primRoot}, &out, &errBuf); code != ExitOK {
		t.Fatalf("asset verify primary failed (%d): %s%s", code, out.String(), errBuf.String())
	}

	// Register backup copy and verify it transitions to verified_backed_up.
	out.Reset()
	if code := RunAsset([]string{
		"backup-register", "--db", dbPath, "--copy", regResp.Registered.Copy.ID,
		"--root-id", "cold", "--dir", bakDir, "--rel-dir", relDir,
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("asset backup-register failed (%d): %s%s", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := RunAsset([]string{"status", "--db", dbPath, "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("asset status 2 failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), `"verified_backed_up"`) {
		t.Fatalf("expected verified_backed_up, got:\n%s", out.String())
	}

	// Tamper backup file and verify asset verify catches it with ExitValidation and flips to attention_required.
	if err := os.WriteFile(filepath.Join(bakDir, "01 - Track.flac"), []byte("corrupted!"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunAsset([]string{"backup-register", "--db", dbPath, "--copy", regResp.Registered.Copy.ID, "--root-id", "cold", "--dir", bakDir, "--rel-dir", relDir + "-v2"}, &out, &errBuf); code != ExitValidation {
		t.Fatalf("expected ExitValidation for tampered backup-register, got %d", code)
	}
	// Verify primary still untouched and collection_items count is still 1 (K2).
	db2, err := storage.OpenNoMigrate(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	stats, err := NewLedgerService(db2).Stats(ctx)
	if err != nil || stats.TotalItems != 1 || stats.PhysicalItems != 1 || stats.DigitalItems != 0 {
		t.Fatalf("unexpected ledger stats (K2 violated?): %+v err=%v", stats, err)
	}
}

func TestAssetBackupRejectsAliasesAndFilterSingleItem(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "ledger.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ledger := NewLedgerService(db)
	artist, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Artist"})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{Input: core.CreateReleaseInput{
		Title: "Album", ReleaseYear: intPtrHelper(2024),
		Artists: []core.CreateReleaseArtistInput{{ArtistID: artist.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Artist"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	item1, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindPhysical, Reason: "buy 1", DecidedBy: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	item2, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindDigital, Reason: "buy 2", DecidedBy: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	itemRevoked, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindPhysical, AdditionalCopy: true, Reason: "buy 3", DecidedBy: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.RevokeItem(ctx, RevokeItemRequest{Input: core.RevokeItemInput{ItemID: itemRevoked.Value.Item.ID, Reason: "sold", DecidedBy: "owner"}}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	primDir := filepath.Join(tmp, "nas", "Album")
	hardlinkDir := filepath.Join(tmp, "hardlink-bak", "Album")
	symlinkParent := filepath.Join(tmp, "sym-bak")
	for _, d := range []string{primDir, hardlinkDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	trackPath := filepath.Join(primDir, "01.flac")
	if err := os.WriteFile(trackPath, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(trackPath, filepath.Join(hardlinkDir, "01.flac")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tmp, "nas"), symlinkParent); err != nil {
		t.Fatal(err)
	}

	var out, errs bytes.Buffer
	for _, loc := range [][]string{
		{"location", "add", "--db", dbPath, "--root-id", "nas", "--name", "NAS", "--kind", "primary_library"},
		{"location", "add", "--db", dbPath, "--root-id", "cold", "--name", "Cold", "--kind", "backup"},
	} {
		if c := RunAsset(loc, &out, &errs); c != ExitOK {
			t.Fatalf("loc add failed: %s", errs.String())
		}
	}
	out.Reset()
	errs.Reset()
	if c := RunAsset([]string{"register", "--db", dbPath, "--item", item1.Value.Item.ID, "--root-id", "nas", "--dir", primDir, "--rel-dir", "Album", "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("register failed: %s", errs.String())
	}
	var reg struct {
		Registered struct {
			Copy struct {
				ID string `json:"id"`
			} `json:"copy"`
			FileSet struct {
				ID string `json:"id"`
			} `json:"file_set"`
		} `json:"registered"`
	}
	if err := json.Unmarshal(out.Bytes(), &reg); err != nil {
		t.Fatal(err)
	}
	if c := RunAsset([]string{"verify", "--db", dbPath, "--file-set", reg.Registered.FileSet.ID, "--root-dir", filepath.Join(tmp, "nas")}, &out, &errs); c != ExitOK {
		t.Fatalf("verify failed: %s", errs.String())
	}

	for name, args := range map[string][]string{
		"same-dir-two-root-ids": {"backup-register", "--db", dbPath, "--copy", reg.Registered.Copy.ID, "--root-id", "cold", "--dir", primDir, "--rel-dir", "Album-alias"},
		"same-root-id":          {"backup-register", "--db", dbPath, "--copy", reg.Registered.Copy.ID, "--root-id", "nas", "--dir", primDir, "--rel-dir", "Album-2"},
		"symlink-parent-alias":  {"backup-register", "--db", dbPath, "--copy", reg.Registered.Copy.ID, "--root-id", "cold", "--dir", filepath.Join(symlinkParent, "Album"), "--rel-dir", "Album-sym"},
		"hardlink-copy":         {"backup-register", "--db", dbPath, "--copy", reg.Registered.Copy.ID, "--root-id", "cold", "--dir", hardlinkDir, "--rel-dir", "Album-hl"},
	} {
		t.Run(name, func(t *testing.T) {
			var o, e bytes.Buffer
			if c := RunAsset(args, &o, &e); c != ExitValidation {
				t.Fatalf("expected ExitValidation for %s, got %d out=%s err=%s", name, c, o.String(), e.String())
			}
		})
	}

	// Single-item status pushdown returns only item1 and hides item2 & revoked item.
	out.Reset()
	errs.Reset()
	if c := RunAsset([]string{"status", "--db", dbPath, "--item", item1.Value.Item.ID, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("status item1 failed: %s", errs.String())
	}
	if !strings.Contains(out.String(), item1.Value.Item.ID) || strings.Contains(out.String(), item2.Value.Item.ID) || strings.Contains(out.String(), itemRevoked.Value.Item.ID) {
		t.Fatalf("single item filter leaked other items: %s", out.String())
	}
	out.Reset()
	if c := RunAsset([]string{"status", "--db", dbPath, "--item", itemRevoked.Value.Item.ID, "--json"}, &out, &errs); c != ExitOK {
		t.Fatalf("status revoked failed: %s", errs.String())
	}
	if !strings.Contains(out.String(), `"items": []`) {
		t.Fatalf("expected empty items for revoked item, got %s", out.String())
	}
}

func intPtrHelper(v int) *int { return &v }
