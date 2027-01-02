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

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func seedPendingRipTestDB(t *testing.T) (dbPath string, unrippedID, failedID, rippedID, digitalID, revokedID string) {
	t.Helper()
	ctx := context.Background()
	dbPath = filepath.Join(t.TempDir(), "pending.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)

	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Lamp"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	if _, err := ledger.SetDisplayName(ctx, SetDisplayNameRequest{ArtistID: art.Value.ID, DisplayName: "Lamp JP"}); err != nil {
		t.Fatalf("SetDisplayName: %v", err)
	}
	addRel := func(title string, year int, format, label, catNo, barcode string) string {
		r, rerr := ledger.CreateRelease(ctx, CreateReleaseRequest{
			Input: core.CreateReleaseInput{
				Title:         title,
				ReleaseYear:   &year,
				Format:        format,
				Label:         label,
				CatalogNumber: catNo,
				Barcode:       barcode,
				Artists: []core.CreateReleaseArtistInput{{
					ArtistID:     art.Value.ID,
					Position:     1,
					Role:         core.RoleMain,
					CreditedName: "Lamp",
				}},
			},
		})
		if rerr != nil {
			t.Fatalf("CreateRelease(%s): %v", title, rerr)
		}
		return r.Value.ID
	}

	addItem := func(relID string, kind core.CollectionKind, shelf string) string {
		it, ierr := ledger.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{
				ReleaseID:     relID,
				Kind:          kind,
				ShelfLocation: shelf,
				Reason:        "test seed",
				DecidedBy:     "owner",
			},
		})
		if ierr != nil {
			t.Fatalf("AddItem(%s): %v", relID, ierr)
		}
		return it.Value.Item.ID
	}

	rUnripped := addRel("恋人へ", 2004, "CD", "Motel Bleu", "MBRC-005", "4526180005124")
	unrippedID = addItem(rUnripped, core.KindPhysical, "A2-08")

	rFailed := addRel("For Lovers Failed", 2004, "CD", "Motel Bleu", "MBRC-006", "4526180005131")
	failedID = addItem(rFailed, core.KindPhysical, "A2-09")

	rRipped := addRel("ランプ幻想", 2008, "CD", "Botanical House", "BH-001", "4526180005148")
	rippedID = addItem(rRipped, core.KindPhysical, "A2-10")

	rDigital := addRel("ゆめ", 2014, "Digital", "Botanical House", "BH-002", "")
	digitalID = addItem(rDigital, core.KindDigital, "")

	rRevoked := addRel("Revoked Disc", 2010, "LP", "Botanical House", "BH-003", "")
	revokedID = addItem(rRevoked, core.KindPhysical, "Z9-99")
	if _, err := ledger.RevokeItem(ctx, RevokeItemRequest{
		Input: core.RevokeItemInput{ItemID: revokedID, Reason: "sold", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("RevokeItem: %v", err)
	}

	if _, err := assets.EnsureLocation(ctx, "library", "Primary Library", asset.LocationPrimaryLibrary, "loc-lib"); err != nil {
		t.Fatalf("EnsureLocation: %v", err)
	}
	// Attach a valid playable primary audio file set to rippedID -> must be excluded.
	if _, err := assets.RegisterCopy(ctx, RegisterCopyRequest{
		CollectionItemID: rippedID,
		Provenance:       asset.ProvenanceCDRip,
		RootID:           "library",
		RelDir:           "Lamp/2008 - ランプ幻想",
		Role:             asset.RolePrimary,
		VerifyStatus:     asset.VerifyVerified,
		Files: []asset.AssetFile{{
			RelPath:   "01 - Track.flac",
			FileRole:  asset.FileRoleAudio,
			SizeBytes: 1024,
			SHA256:    strings.Repeat("a", 64),
		}},
	}); err != nil {
		t.Fatalf("RegisterCopy ripped: %v", err)
	}
	// Attach a failed primary file set to failedID -> !Playable, must remain pending-rip.
	if _, err := assets.RegisterCopy(ctx, RegisterCopyRequest{
		CollectionItemID: failedID,
		Provenance:       asset.ProvenanceCDRip,
		RootID:           "library",
		RelDir:           "Lamp/2004 - For Lovers Failed",
		Role:             asset.RolePrimary,
		VerifyStatus:     asset.VerifyFailed,
		Files: []asset.AssetFile{{
			RelPath:   "01 - Track.flac",
			FileRole:  asset.FileRoleAudio,
			SizeBytes: 1024,
			SHA256:    strings.Repeat("b", 64),
		}},
	}); err != nil {
		t.Fatalf("RegisterCopy failed: %v", err)
	}
	return dbPath, unrippedID, failedID, rippedID, digitalID, revokedID
}

func TestCollectionPendingRipCLI(t *testing.T) {
	dbPath, unrippedID, failedID, rippedID, digitalID, revokedID := seedPendingRipTestDB(t)

	// JSON output includes unripped + failed physical, excludes ripped/digital/revoked.
	code, out, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"pending-rip", "--db", dbPath, "--json")
	if code != ExitOK {
		t.Fatalf("pending-rip --json exit=%d stderr=%s", code, errOut)
	}
	var res PendingRipResponse
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("unmarshal pending-rip json: %v\nraw=%s", err, out)
	}
	if res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("got total=%d items=%+v, want 2", res.Total, res.Items)
	}
	ids := map[string]PendingRipItem{}
	for _, it := range res.Items {
		ids[it.ItemID] = it
	}
	got, ok := ids[unrippedID]
	if !ok {
		t.Fatalf("expected unripped physical item %s in %+v", unrippedID, res.Items)
	}
	if _, ok := ids[failedID]; !ok {
		t.Fatalf("expected failed non-playable physical item %s in %+v", failedID, res.Items)
	}
	for _, excl := range []string{rippedID, digitalID, revokedID} {
		if _, found := ids[excl]; found {
			t.Fatalf("item %s should have been excluded from pending-rip", excl)
		}
	}
	if got.ReleaseID == "" || got.ArtistDisplay != "Lamp JP" || got.Title != "恋人へ" ||
		got.ReleaseYear == nil || *got.ReleaseYear != 2004 || got.Format != "CD" ||
		got.Barcode != "4526180005124" || got.CatalogNumber != "MBRC-005" ||
		got.ShelfLocation != "A2-08" || got.DigitizationStatus != asset.DigitizationNotRecorded {
		t.Fatalf("unexpected pending-rip item fields: %+v", got)
	}
	wantCmd := "musiclib tidy plan --dir <XLD输出目录> --attach-item " + unrippedID + " --out <plan.json>"
	if got.AttachCommand != wantCmd {
		t.Fatalf("attach_command = %q, want %q", got.AttachCommand, wantCmd)
	}

	// Verify exact JSON keys required by contract.
	var rawMap map[string]any
	if err := json.Unmarshal([]byte(out), &rawMap); err != nil {
		t.Fatal(err)
	}
	rawItems, _ := rawMap["items"].([]any)
	firstObj, _ := rawItems[0].(map[string]any)
	for _, k := range []string{
		"item_id", "release_id", "artist_display", "title", "release_year",
		"format", "barcode", "catalog_number", "shelf_location", "digitization_status", "attach_command",
	} {
		if _, exists := firstObj[k]; !exists {
			t.Fatalf("missing required JSON field %q in %v", k, firstObj)
		}
	}

	// Human-readable output includes metadata and attach command template.
	code, txt, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"pending-rip", "--db", dbPath)
	if code != ExitOK {
		t.Fatalf("pending-rip text exit=%d stderr=%s", code, errOut)
	}
	for _, want := range []string{
		"待抓轨实体唱片（共 2 件）",
		"Lamp JP — 恋人へ (2004 / Motel Bleu MBRC-005 / 4526180005124)",
		"item_id=" + unrippedID,
		wantCmd,
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("human output missing %q:\n%s", want, txt)
		}
	}

	// --query filtering (NFC / case-insensitive).
	code, qOut, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"pending-rip", "--db", dbPath, "--query", "4526180005124", "--json")
	if code != ExitOK {
		t.Fatalf("pending-rip --query exit=%d stderr=%s", code, errOut)
	}
	var qRes PendingRipResponse
	if err := json.Unmarshal([]byte(qOut), &qRes); err != nil || qRes.Total != 1 || qRes.Items[0].ItemID != unrippedID {
		t.Fatalf("query result = %+v (err=%v), want 1 item %s", qRes, err, unrippedID)
	}

	// Non-matching query returns empty JSON array (not null).
	code, eOut, _ := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"pending-rip", "--db", dbPath, "--query", "no-such-record", "--json")
	if code != ExitOK || !strings.Contains(eOut, `"items": []`) || !strings.Contains(eOut, `"total": 0`) {
		t.Fatalf("empty query output unexpected: code=%d out=%s", code, eOut)
	}
}

func TestTidyPlanPendingRipHintsReadOnlyAndHashInvariant(t *testing.T) {
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	tmp := t.TempDir()
	albumDir := filepath.Join(tmp, "cafe-album")
	archRoot := filepath.Join(tmp, "library")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(archRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	// NFD title "Cafe\u0301" (é decomposed) and lowercase artist with extra spaces.
	gen := exec.Command(runner.Binary(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.3",
		"-ar", "44100", "-sample_fmt", "s16",
		"-metadata", "TITLE=Track One",
		"-metadata", "ARTIST=  bjork  ",
		"-metadata", "ALBUM=Cafe\u0301",
		"-metadata", "ALBUMARTIST=  bjork  ",
		"-metadata", "DATE=2001",
		"-metadata", "TRACKNUMBER=1/1",
		filepath.Join(albumDir, "01.flac"),
	)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("synth flac: %v: %s", err, out)
	}

	ctx := context.Background()
	dbPath := filepath.Join(tmp, "hints.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ledger := NewLedgerService(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Bjork"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.SetDisplayName(ctx, SetDisplayNameRequest{ArtistID: art.Value.ID, DisplayName: "比约克"}); err != nil {
		t.Fatal(err)
	}
	year := 2001
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:       "Café",
			ReleaseYear: &year,
			Format:      "CD",
			Artists: []core.CreateReleaseArtistInput{{
				ArtistID:     art.Value.ID,
				Position:     1,
				Role:         core.RoleMain,
				CreditedName: "Bjork",
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	item1, err := ledger.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindPhysical, Reason: "first", DecidedBy: "owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// 1. Baseline plan without DB (missing DB path silently skipped).
	missingDB := filepath.Join(tmp, "nonexistent.db")
	var baseJSON, baseErr bytes.Buffer
	if code := RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", archRoot, "--db", missingDB, "--skip-quality", "--json",
	}, &baseJSON, &baseErr); code != ExitOK {
		t.Fatalf("tidy plan missing db failed (%d): %s", code, baseErr.String())
	}
	var basePlan tidy.TidyPlan
	if err := json.Unmarshal(baseJSON.Bytes(), &basePlan); err != nil {
		t.Fatal(err)
	}
	if len(basePlan.Albums[0].PendingRipHints) != 0 {
		t.Fatalf("expected no hints without db, got %+v", basePlan.Albums[0].PendingRipHints)
	}

	// 2. Plan with DB matches 1 pending-rip item by NFC + case/whitespace-insensitive artist+title.
	var hintJSON, hintErr bytes.Buffer
	if code := RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", archRoot, "--db", dbPath, "--skip-quality", "--json",
	}, &hintJSON, &hintErr); code != ExitOK {
		t.Fatalf("tidy plan with db failed (%d): %s", code, hintErr.String())
	}
	var hintPlan tidy.TidyPlan
	if err := json.Unmarshal(hintJSON.Bytes(), &hintPlan); err != nil {
		t.Fatal(err)
	}
	if len(hintPlan.Albums[0].PendingRipHints) != 1 || hintPlan.Albums[0].PendingRipHints[0].ItemID != item1.Value.Item.ID {
		t.Fatalf("expected 1 hint for %s, got %+v", item1.Value.Item.ID, hintPlan.Albums[0].PendingRipHints)
	}
	if hintPlan.Status != basePlan.Status {
		t.Fatalf("hint changed plan.Status: %s vs %s", hintPlan.Status, basePlan.Status)
	}
	// VerifyPlanHash must succeed on the unmutated plan (with PendingRipHints attached).
	if err := tidy.VerifyPlanHash(hintPlan); err != nil {
		t.Fatalf("VerifyPlanHash failed: %v", err)
	}
	// RequestHash must be invariant to PendingRipHints (align GeneratedAt on a copy).
	alignedHintPlan := hintPlan
	alignedHintPlan.GeneratedAt = basePlan.GeneratedAt
	hWithHint, err := tidy.ComputeRequestHash(alignedHintPlan)
	if err != nil {
		t.Fatalf("ComputeRequestHash(alignedHintPlan): %v", err)
	}
	hBase, err := tidy.ComputeRequestHash(basePlan)
	if err != nil {
		t.Fatalf("ComputeRequestHash(basePlan): %v", err)
	}
	if hWithHint != hBase {
		t.Fatalf("PendingRipHints changed RequestHash: %s != %s", hWithHint, hBase)
	}

	summary := RenderTidyPlanSummaryFor(hintPlan, "")
	wantLine := "提示: 账本中存在待抓轨实体盘 [Café / CD] (item_id=" + item1.Value.Item.ID + ")，如本次为该盘抓轨，请加 --attach-item " + item1.Value.Item.ID + " 重新生成提案"
	if !strings.Contains(summary, wantLine) {
		t.Fatalf("summary missing hint line %q:\n%s", wantLine, summary)
	}

	// 3. --claim suppresses hints.
	var claimJSON, claimErr bytes.Buffer
	if code := RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", archRoot, "--db", dbPath,
		"--claim", "--kind", "digital", "--skip-quality", "--json",
	}, &claimJSON, &claimErr); code != ExitOK {
		t.Fatalf("tidy plan --claim failed (%d): %s", code, claimErr.String())
	}
	var claimPlan tidy.TidyPlan
	_ = json.Unmarshal(claimJSON.Bytes(), &claimPlan)
	if len(claimPlan.Albums[0].PendingRipHints) != 0 {
		t.Fatalf("--claim should suppress hints, got %+v", claimPlan.Albums[0].PendingRipHints)
	}

	// 4. --attach-item suppresses hints.
	var attachJSON, attachErr bytes.Buffer
	if code := RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", archRoot, "--db", dbPath,
		"--attach-item", item1.Value.Item.ID, "--skip-quality", "--json",
	}, &attachJSON, &attachErr); code != ExitOK {
		t.Fatalf("tidy plan --attach-item failed (%d): %s", code, attachErr.String())
	}
	var attachPlan tidy.TidyPlan
	_ = json.Unmarshal(attachJSON.Bytes(), &attachPlan)
	if len(attachPlan.Albums[0].PendingRipHints) != 0 {
		t.Fatalf("--attach-item should suppress hints, got %+v", attachPlan.Albums[0].PendingRipHints)
	}

	// 5. >3 matches (4 total copies) suppresses hints.
	db2, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ledger2 := NewLedgerService(db2)
	for i := 0; i < 3; i++ {
		if _, err := ledger2.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{
				ReleaseID:      rel.Value.ID,
				Kind:           core.KindPhysical,
				AdditionalCopy: true,
				Reason:         "extra copy",
				DecidedBy:      "owner",
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	_ = db2.Close()

	var manyJSON, manyErr bytes.Buffer
	if code := RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", archRoot, "--db", dbPath, "--skip-quality", "--json",
	}, &manyJSON, &manyErr); code != ExitOK {
		t.Fatalf("tidy plan 4 matches failed (%d): %s", code, manyErr.String())
	}
	var manyPlan tidy.TidyPlan
	_ = json.Unmarshal(manyJSON.Bytes(), &manyPlan)
	if len(manyPlan.Albums[0].PendingRipHints) != 0 {
		t.Fatalf("expected >3 matches to suppress hints, got %+v", manyPlan.Albums[0].PendingRipHints)
	}
}
