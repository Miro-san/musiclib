package tidy

import (
	"path"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/hygiene"
)

func evalSource(t *testing.T, absDir string, alb hygiene.AlbumInput) AlbumSource {
	t.Helper()
	cfg := hygiene.DefaultConfig()
	cfg.SanitizeFileName = archive.SanitizeFileName
	rep := hygiene.Evaluate(alb.AlbumRef, nil, nil, []hygiene.AlbumInput{alb}, cfg, map[string]string{"ffprobe": "test"}, "2026-12-28T00:00:00Z")
	return AlbumSource{AbsDir: absDir, Input: alb, Report: rep.Albums[0]}
}

func TestBuildPlanSingleMultiCompilationAndYearUnknown(t *testing.T) {
	cfg := hygiene.DefaultConfig()
	cfg.SanitizeFileName = archive.SanitizeFileName

	t.Run("single disc NFD normalized to NFC and long CJK stem shared with lrc", func(t *testing.T) {
		longTitle := strings.Repeat("夜曲", 60) // 360 UTF-8 bytes > 255
		nfdArtist := "Cafe\u0301"
		alb := hygiene.AlbumInput{
			AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "album1"},
			Tracks: []hygiene.TrackInput{{
				FileName: "01.flac", RelPath: "01.flac", Ext: ".flac", SizeBytes: 100, SHA256: "aaa",
				Tags: core.Tags{Title: longTitle, Artist: nfdArtist, AlbumArtist: nfdArtist, Album: "Album", Date: "2020", Track: "1", TrackTotal: "1"},
			}},
			Entries: []hygiene.EntryInput{
				{FileName: "01.lrc", RelPath: "01.lrc", IsRegular: true},
				{FileName: "book.pdf", RelPath: "book.pdf", IsRegular: true},
				{FileName: ".DS_Store", RelPath: ".DS_Store", IsRegular: true},
			},
		}
		plan, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/album1", alb)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
			ToolVersions: map[string]string{"ffprobe": "test"}, GeneratedAt: "2026-12-28T00:00:00Z",
		})
		if err != nil {
			t.Fatal(err)
		}
		if plan.Status != PlanStatusReady {
			t.Fatalf("expected ready, got %s (blockers=%v pending=%v)", plan.Status, plan.Albums[0].Blockers, plan.Albums[0].PendingDecisions)
		}
		ap := plan.Albums[0]
		if !strings.HasPrefix(ap.TargetAlbumRelDir, "Caf\u00e9/2020 - Album") {
			t.Fatalf("expected NFC normalized dir, got %q", ap.TargetAlbumRelDir)
		}
		trTarget := ap.Tracks[0].TargetRelPath
		if len(trTarget) > 255 {
			t.Fatalf("target filename exceeds 255 UTF-8 bytes: %d", len(trTarget))
		}
		var lrcTarget, pdfTarget string
		for _, sc := range ap.Sidecars {
			if sc.Action == "same_dir_lrc" {
				lrcTarget = sc.TargetRelPath
			}
			if sc.Action == "booklet" {
				pdfTarget = sc.TargetRelPath
			}
		}
		if strings.TrimSuffix(lrcTarget, ".lrc") != strings.TrimSuffix(trTarget, path.Ext(trTarget)) {
			t.Fatalf("lrc stem mismatch: lrc=%q track=%q", lrcTarget, trTarget)
		}
		if pdfTarget != "Booklet/book.pdf" {
			t.Fatalf("pdf target = %q, want Booklet/book.pdf", pdfTarget)
		}
		// Verify request hash tamper detection.
		if err := VerifyPlanHash(plan); err != nil {
			t.Fatalf("VerifyPlanHash failed on valid plan: %v", err)
		}
		plan.Albums[0].AlbumTitle = "Tampered"
		if err := VerifyPlanHash(plan); err == nil {
			t.Fatal("expected hash mismatch after tampering")
		}
	})

	t.Run("multi-disc compilation requires explicit album_artist confirmation", func(t *testing.T) {
		alb := hygiene.AlbumInput{
			AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "comp"},
			Tracks: []hygiene.TrackInput{
				{
					FileName: "d1t1.flac", RelPath: "d1t1.flac", Ext: ".flac", SizeBytes: 10, SHA256: "1",
					Tags: core.Tags{Title: "One", Artist: "Alice", Album: "Comp", Disc: "1", Track: "1"},
				},
				{
					FileName: "d2t1.flac", RelPath: "d2t1.flac", Ext: ".flac", SizeBytes: 10, SHA256: "2",
					Tags: core.Tags{Title: "Two", Artist: "Bob", Album: "Comp", Disc: "2", Track: "1"},
				},
			},
		}
		planPending, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/comp", alb)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
			Overrides: DecisionOverrides{YearUnknown: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if planPending.Albums[0].Status != AlbumStatusNeedsDecision {
			t.Fatalf("expected needs_decision without explicit album_artist, got %s (pending=%v)", planPending.Albums[0].Status, planPending.Albums[0].PendingDecisions)
		}

		plan, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/comp", alb)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
			Overrides: DecisionOverrides{YearUnknown: true, AlbumArtist: "Various Artists"},
		})
		if err != nil {
			t.Fatal(err)
		}
		ap := plan.Albums[0]
		if ap.Status != AlbumStatusReady {
			t.Fatalf("expected ready with explicit Various Artists override, got %s (pending=%v)", ap.Status, ap.PendingDecisions)
		}
		if ap.TargetAlbumRelDir != "Various Artists/Comp" || !ap.YearUnknown || !ap.IsMultiDisc || !ap.IsCompilation {
			t.Fatalf("unexpected album plan: %+v", ap)
		}
		if ap.Tracks[0].TargetRelPath != "Disc 01/01 - Alice - One.flac" || ap.Tracks[1].TargetRelPath != "Disc 02/01 - Bob - Two.flac" {
			t.Fatalf("unexpected track targets: %q, %q", ap.Tracks[0].TargetRelPath, ap.Tracks[1].TargetRelPath)
		}
	})

	t.Run("solo album with collab track is not treated as compilation", func(t *testing.T) {
		alb := hygiene.AlbumInput{
			AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "shesays"},
			Tracks: []hygiene.TrackInput{
				{FileName: "01.flac", RelPath: "01.flac", Ext: ".flac", SizeBytes: 10, SHA256: "1", Tags: core.Tags{Title: "她说", Artist: "林俊杰", Album: "她说", Track: "1", TrackTotal: "4"}},
				{FileName: "02.flac", RelPath: "02.flac", Ext: ".flac", SizeBytes: 10, SHA256: "2", Tags: core.Tags{Title: "爱笑的眼睛", Artist: "林俊杰", Album: "她说", Track: "2", TrackTotal: "4"}},
				{FileName: "03.flac", RelPath: "03.flac", Ext: ".flac", SizeBytes: 10, SHA256: "3", Tags: core.Tags{Title: "当你", Artist: "林俊杰", Album: "她说", Track: "3", TrackTotal: "4"}},
				{FileName: "04.flac", RelPath: "04.flac", Ext: ".flac", SizeBytes: 10, SHA256: "4", Tags: core.Tags{Title: "保护色", Artist: "林俊杰,张韶涵", Album: "她说", Track: "4", TrackTotal: "4"}},
			},
		}
		planPending, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/shesays", alb)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
			Overrides: DecisionOverrides{YearUnknown: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if planPending.Albums[0].Status != AlbumStatusNeedsDecision {
			t.Fatalf("expected needs_decision for missing album_artist with collab track, got %s (pending=%v)", planPending.Albums[0].Status, planPending.Albums[0].PendingDecisions)
		}

		plan, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/shesays", alb)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
			Overrides: DecisionOverrides{YearUnknown: true, AlbumArtist: "林俊杰"},
		})
		if err != nil {
			t.Fatal(err)
		}
		ap := plan.Albums[0]
		if ap.Status != AlbumStatusReady || ap.IsCompilation || ap.TargetAlbumRelDir != "林俊杰/她说" {
			t.Fatalf("unexpected solo collab plan: status=%s comp=%v target=%q", ap.Status, ap.IsCompilation, ap.TargetAlbumRelDir)
		}
		if ap.Tracks[0].TargetRelPath != "01 - 她说.flac" || ap.Tracks[3].TargetRelPath != "04 - 保护色.flac" {
			t.Fatalf("unexpected solo track filenames: %q, %q", ap.Tracks[0].TargetRelPath, ap.Tracks[3].TargetRelPath)
		}
		if ap.Tracks[0].TagPatch.Compilation != nil || ap.Tracks[0].TagPatch.AlbumArtist == nil || *ap.Tracks[0].TagPatch.AlbumArtist != "林俊杰" {
			t.Fatalf("unexpected tag patch: %+v", ap.Tracks[0].TagPatch)
		}

		// Source tracks that already carry ALBUMARTIST=林俊杰 must also stay non-compilation.
		albTagged := alb
		albTagged.Tracks = append([]hygiene.TrackInput(nil), alb.Tracks...)
		for i := range albTagged.Tracks {
			albTagged.Tracks[i].Tags.AlbumArtist = "林俊杰"
			albTagged.Tracks[i].Tags.Date = "2010"
		}
		planTagged, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/shesays", albTagged)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
		})
		if err != nil {
			t.Fatal(err)
		}
		apt := planTagged.Albums[0]
		if apt.Status != AlbumStatusReady || apt.IsCompilation || apt.Tracks[3].TargetRelPath != "04 - 保护色.flac" {
			t.Fatalf("tagged solo album with collab track treated as compilation: %+v", apt)
		}
	})

	t.Run("single-disc H-003 disc_total aligned with hygiene", func(t *testing.T) {
		alb := hygiene.AlbumInput{
			AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "single_disk"},
			Tracks: []hygiene.TrackInput{
				{
					FileName: "01.m4a", RelPath: "01.m4a", Ext: ".m4a", SizeBytes: 10, SHA256: "1",
					Tags:       core.Tags{Title: "Intro", Artist: "宋冬野", AlbumArtist: "宋冬野", Album: "再想想", Date: "2026"},
					HasRawDisc: true, RawDiscNum: 1, RawDiscTotal: 1,
					HasRawTrack: true, RawTrackNum: 1, RawTrackTotal: 2,
				},
				{
					FileName: "02.m4a", RelPath: "02.m4a", Ext: ".m4a", SizeBytes: 10, SHA256: "2",
					Tags:       core.Tags{Title: "Outro", Artist: "宋冬野", AlbumArtist: "宋冬野", Album: "再想想", Date: "2026"},
					HasRawDisc: true, RawDiscNum: 1, RawDiscTotal: 0,
					HasRawTrack: true, RawTrackNum: 2, RawTrackTotal: 0,
				},
			},
		}
		plan, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/single_disk", alb)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
		})
		if err != nil {
			t.Fatal(err)
		}
		ap := plan.Albums[0]
		if ap.IsMultiDisc {
			t.Fatal("expected IsMultiDisc=false for single-disc album")
		}
		tp := ap.Tracks[1].TagPatch
		if tp.TrackTotal == nil || *tp.TrackTotal != 2 || tp.DiscNumber == nil || *tp.DiscNumber != 1 || tp.DiscTotal == nil || *tp.DiscTotal != 1 {
			t.Fatalf("expected track_total=2 and disc=1/1 patch, got %+v", tp)
		}

		// Single-disc album with NO disc tags must NOT patch DiscTotal.
		albNoDisc := hygiene.AlbumInput{
			AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "no_disc"},
			Tracks: []hygiene.TrackInput{
				{
					FileName: "01.flac", RelPath: "01.flac", Ext: ".flac", SizeBytes: 10, SHA256: "1",
					Tags: core.Tags{Title: "A", Artist: "X", AlbumArtist: "X", Album: "Al", Date: "2024", Track: "1"},
				},
			},
		}
		pNoDisc, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/no_disc", albNoDisc)}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
		})
		if err != nil {
			t.Fatal(err)
		}
		if pNoDisc.Albums[0].Tracks[0].TagPatch.DiscTotal != nil {
			t.Fatalf("unexpected DiscTotal patch when no disc tags present: %+v", pNoDisc.Albums[0].Tracks[0].TagPatch)
		}
	})

	t.Run("processed fingerprint marks album already_processed", func(t *testing.T) {
		alb := hygiene.AlbumInput{
			AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "done"},
			Tracks: []hygiene.TrackInput{{
				FileName: "01.flac", RelPath: "01.flac", Ext: ".flac", SizeBytes: 10, SHA256: "xyz",
				Tags: core.Tags{Title: "T", Artist: "A", AlbumArtist: "A", Album: "Al", Date: "2022", Track: "1", TrackTotal: "1"},
			}},
		}
		src := evalSource(t, "/inbox/done", alb)
		plan, err := BuildPlan([]AlbumSource{src}, BuildOptions{
			ArchiveRootID: "lib", ArchiveRootDir: "/lib", Config: cfg,
			ProcessedSet: map[string]bool{src.Report.AlbumFingerprint: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if plan.Status != PlanStatusNoOp || plan.Albums[0].Status != AlbumStatusAlreadyProcessed {
			t.Fatalf("expected already_processed no-op, got plan=%s album=%s", plan.Status, plan.Albums[0].Status)
		}
	})

	t.Run("idempotency key format", func(t *testing.T) {
		if got := IdempotencyKeyFor("sha256:abc", 2, "add_item"); got != "tidy:sha256:abc:2:add_item" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestResizeOnlySelectedDisplayCover(t *testing.T) {
	for _, ext := range []string{".mp3", ".flac", ".m4a"} {
		t.Run(ext, func(t *testing.T) {
			alb := hygiene.AlbumInput{
				AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "album"},
				Tracks: []hygiene.TrackInput{{FileName: "01" + ext, RelPath: "01" + ext, Ext: ext, SizeBytes: 100, SHA256: "abc",
					Tags:           core.Tags{Title: "Track", Artist: "Artist", AlbumArtist: "Artist", Album: "Album", Date: "2020", Track: "1", TrackTotal: "1"},
					EmbeddedCovers: []hygiene.CoverInfo{{Width: 1200, Height: 1200}, {Width: 500, Height: 500}},
				}},
			}
			plan, err := BuildPlan([]AlbumSource{evalSource(t, "/inbox/album", alb)}, BuildOptions{ArchiveRootID: "library", ArchiveRootDir: "/library", Config: hygiene.DefaultConfig()})
			if err != nil {
				t.Fatal(err)
			}
			if plan.Status == PlanStatusBlocked || !plan.Albums[0].Tracks[0].ResizeEmbedCover {
				t.Fatalf("front not scheduled: %+v", plan.Albums[0])
			}
			covers := alb.Tracks[0].EmbeddedCovers
			covers[0], covers[1] = covers[1], covers[0]
			plan, err = BuildPlan([]AlbumSource{evalSource(t, "/inbox/album", alb)}, BuildOptions{ArchiveRootID: "library", ArchiveRootDir: "/library", Config: hygiene.DefaultConfig()})
			if err != nil || plan.Albums[0].Tracks[0].ResizeEmbedCover {
				t.Fatalf("back triggered resize: %v", err)
			}
		})
	}
}

func TestTwoEditionsMustNotPublishToOneAlbumDirectory(t *testing.T) {
	plan := TidyPlan{Status: PlanStatusReady, Albums: []AlbumPlan{
		{Status: AlbumStatusReady, TargetAlbumRelDir: "Cafe\u0301/1991 - Demo"},
		{Status: AlbumStatusReady, TargetAlbumRelDir: "CAFÉ/1991 - Demo"},
		{Status: AlbumStatusAlreadyProcessed, TargetAlbumRelDir: "Café/1991 - Demo"},
	}}
	MarkTargetConflicts(&plan)
	if plan.Status != PlanStatusBlocked || plan.Albums[0].Status != AlbumStatusBlocked ||
		plan.Albums[1].Status != AlbumStatusBlocked || plan.Albums[2].Status != AlbumStatusAlreadyProcessed {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}

func TestProcessedRecordsRootTargetAndRegisterOnly(t *testing.T) {
	cfg := hygiene.DefaultConfig()
	cfg.SanitizeFileName = archive.SanitizeFileName
	alb := hygiene.AlbumInput{
		AlbumRef: hygiene.LogicalRef{RootID: "inbox", RelPath: "album"},
		Tracks: []hygiene.TrackInput{{
			FileName: "01.flac", RelPath: "01.flac", Ext: ".flac", SizeBytes: 10, SHA256: "xyz",
			Tags: core.Tags{Title: "T", Artist: "A", AlbumArtist: "A", Album: "Al", Date: "2022", Track: "1", TrackTotal: "1"},
		}},
	}
	src := evalSource(t, "/inbox/album", alb)
	rec := ProcessedRecord{
		AlbumFingerprint: src.Report.AlbumFingerprint,
		ArchiveRootID:    "lib1",
		ArchiveRootDir:   "/lib1",
		TargetRelDir:     "A/2022 - Al",
		LedgerCompleted:  false,
	}
	recs := map[string][]ProcessedRecord{src.Report.AlbumFingerprint: {rec}}
	exists := map[string]bool{"a/2022 - al": true}

	// Same root, target exists, no ledger intent -> already_processed.
	p1, err := BuildPlan([]AlbumSource{src}, BuildOptions{
		ArchiveRootID: "lib1", ArchiveRootDir: "/lib1", Config: cfg,
		ProcessedRecords: recs, ExistingTargetDirs: exists,
	})
	if err != nil || p1.Status != PlanStatusNoOp || p1.Albums[0].Status != AlbumStatusAlreadyProcessed {
		t.Fatalf("same root no intent: err=%v plan=%+v", err, p1)
	}
	// Different archive root -> full ready plan (not skipped).
	p2, err := BuildPlan([]AlbumSource{src}, BuildOptions{
		ArchiveRootID: "lib2", ArchiveRootDir: "/lib2", Config: cfg,
		ProcessedRecords: recs, ExistingTargetDirs: exists,
		CollectionIntent: CollectionIntent{Claim: true, Kind: "digital"},
	})
	if err != nil || p2.Status != PlanStatusReady || p2.Albums[0].RegisterOnly {
		t.Fatalf("different root should run full plan: err=%v plan=%+v", err, p2)
	}
	// Same root, target exists, --claim added, ledger not completed -> register_only.
	p3, err := BuildPlan([]AlbumSource{src}, BuildOptions{
		ArchiveRootID: "lib1", ArchiveRootDir: "/lib1", Config: cfg,
		ProcessedRecords: recs, ExistingTargetDirs: exists,
		CollectionIntent: CollectionIntent{Claim: true, Kind: "digital"},
	})
	if err != nil || p3.Status != PlanStatusReady || !p3.Albums[0].RegisterOnly {
		t.Fatalf("same root pending claim should be register_only: err=%v plan=%+v", err, p3)
	}
	// Same root, target exists, ledger already completed -> already_processed (no duplicate).
	recsDone := map[string][]ProcessedRecord{src.Report.AlbumFingerprint: {{
		AlbumFingerprint: src.Report.AlbumFingerprint, ArchiveRootID: "lib1", ArchiveRootDir: "/lib1",
		TargetRelDir: "A/2022 - Al", LedgerCompleted: true,
	}}}
	p4, err := BuildPlan([]AlbumSource{src}, BuildOptions{
		ArchiveRootID: "lib1", ArchiveRootDir: "/lib1", Config: cfg,
		ProcessedRecords: recsDone, ExistingTargetDirs: exists,
		CollectionIntent: CollectionIntent{Claim: true, Kind: "digital"},
	})
	if err != nil || p4.Status != PlanStatusNoOp || p4.Albums[0].Status != AlbumStatusAlreadyProcessed {
		t.Fatalf("ledger already done should be no-op: err=%v plan=%+v", err, p4)
	}
	// Target directory missing -> re-run full plan.
	p5, err := BuildPlan([]AlbumSource{src}, BuildOptions{
		ArchiveRootID: "lib1", ArchiveRootDir: "/lib1", Config: cfg,
		ProcessedRecords: recs, ExistingTargetDirs: map[string]bool{},
	})
	if err != nil || p5.Status != PlanStatusReady || p5.Albums[0].RegisterOnly {
		t.Fatalf("missing target should re-plan: err=%v plan=%+v", err, p5)
	}
}
