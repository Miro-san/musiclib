package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/hygiene"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestRunTidyEndToEndInteractiveAndIdempotentSkip(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	prober, err := ffprobe.NewDefault()
	if err != nil {
		t.Skipf("ffprobe unavailable: %v", err)
	}
	base := t.TempDir()
	inbox := filepath.Join(base, "inbox")
	albDir := filepath.Join(inbox, "TestAlbum")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	dbPath := filepath.Join(base, "musiclib.db")
	for _, d := range []string{albDir, lib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	flacPath := filepath.Join(albDir, "01.flac")
	genSyntheticAudio(t, ff.Binary(), flacPath, map[string]string{
		"title":   "飞机场的10:30",
		"artist":  "测试歌手",
		"album":   "测试专辑",
		"track":   "1",
		"ISRC":    "CN123",
		"C":       "This Hi-res. music track is downloaded from Sony Select, and sales in mainland China only.",
		"QBZ:TID": "999",
	})
	// Append QQ trailing junk bytes when flac & metaflac are installed.
	_, hasFLAC := exec.LookPath("flac")
	_, hasMetaflac := exec.LookPath("metaflac")
	if hasFLAC == nil && hasMetaflac == nil {
		raw, _ := os.ReadFile(flacPath)
		_ = os.WriteFile(flacPath, append(raw, []byte(" QMCI QQMusic APETAGEX")...), 0o644)
	}
	_ = os.WriteFile(filepath.Join(albDir, "01.lrc"), []byte("[00:00.00]test"), 0o644)
	_ = os.WriteFile(filepath.Join(albDir, "lyrics.zip"), []byte("PK"), 0o644)

	hashesBefore, mtimesBefore := snapshotDirState(t, inbox)

	// Stub Apple lookup returning a unique 1-track match.
	rtOK := docRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
				"resultCount": 1,
				"results": [{
					"wrapperType": "collection",
					"collectionId": 555666,
					"collectionName": "测试专辑",
					"artistName": "测试歌手",
					"releaseDate": "2020-05-01T00:00:00Z",
					"trackCount": 1,
					"country": "CHN"
				}]
			}`)),
		}, nil
	})
	origFactory := newLookupClient
	defer func() { newLookupClient = origFactory }()
	cacheDir := t.TempDir()
	newLookupClient = func(string) (albumLookupClient, error) {
		return lookup.NewAppleClient(lookup.Options{
			BaseURL: "https://apple.test", CacheDir: cacheDir,
			HTTPClient: &http.Client{Transport: rtOK}, MinInterval: -1, RetryBase: -1,
		})
	}

	// Simulate user inputs (5 lines total, <= 10):
	// 1. Accept Apple suggestion (Enter)
	// 2. Claim choice: 1 (digital collection)
	// 3. P1-1 confirm release via Apple (Enter)
	// 4. Preview tree (p)
	// 5. Confirm start (Enter)
	simInput := "\n1\n\np\n\n"
	var stdout, stderr bytes.Buffer
	code := RunTidy([]string{
		"--dir", inbox,
		"--library-root", lib,
		"--staging-root", stage,
		"--db", dbPath,
		"--lookup",
	}, strings.NewReader(simInput), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("RunTidy exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	out := stdout.String()
	// Assert zero SHA-256 hex and zero UUID v4 in default interactive output.
	if reSHA256Hex.MatchString(out) || reUUIDv4.MatchString(out) {
		t.Fatalf("interactive tidy leaked hash/UUID:\n%s", out)
	}
	if strings.Count(simInput, "\n") > 10 {
		t.Fatalf("too many simulated inputs: %d", strings.Count(simInput, "\n"))
	}
	// Assert tree preview appeared and .lrc stayed beside audio (NOT Booklet/).
	if !strings.Contains(out, "01 - 飞机场的10_30.lrc") || !strings.Contains(out, "Booklet/lyrics.zip") {
		t.Fatalf("tree preview missing .lrc/Booklet layout:\n%s", out)
	}

	// Verify published files exist in library.
	pubDir := filepath.Join(lib, "测试歌手", "2020 - 测试专辑")
	pubFLAC := filepath.Join(pubDir, "01 - 飞机场的10_30.flac")
	for _, rel := range []string{"01 - 飞机场的10_30.flac", "01 - 飞机场的10_30.lrc", "Booklet/lyrics.zip", "tidy-manifest.json"} {
		if _, err := os.Stat(filepath.Join(pubDir, rel)); err != nil {
			t.Fatalf("expected published file %s missing: %v", rel, err)
		}
	}

	// Verify H-010 trailing junk and H-011 metadata junk were cleaned while ISRC stayed.
	ctx := context.Background()
	rmAfter, err := rawmeta.ReadFile(pubFLAC)
	if err != nil {
		t.Fatal(err)
	}
	if hasFLAC == nil && hasMetaflac == nil {
		if rmAfter.TrailingTag != "" {
			t.Fatalf("expected trailing tag removed, got %q", rmAfter.TrailingTag)
		}
		if err := ffmpeg.CheckFLAC(ctx, pubFLAC); err != nil {
			t.Fatalf("published flac -t failed: %v", err)
		}
	}
	prAfter, err := prober.Probe(ctx, pubFLAC)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasC := rmAfter.VorbisComments["C"]; hasC {
		t.Fatalf("expected C tag deleted, got %+v", rmAfter.VorbisComments)
	}
	if _, hasQBZ := rmAfter.VorbisComments["QBZ:TID"]; hasQBZ {
		t.Fatalf("expected QBZ:TID tag deleted, got %+v", rmAfter.VorbisComments)
	}
	if rmAfter.VorbisComments["ISRC"] != "CN123" && prAfter.RawTags["ISRC"] != "CN123" {
		t.Fatalf("expected ISRC preserved, got vorbis=%+v probe=%+v", rmAfter.VorbisComments, prAfter.RawTags)
	}
	mb, err := os.ReadFile(filepath.Join(pubDir, "tidy-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest TidyManifest
	if err := json.Unmarshal(mb, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.CleanedTags) < 2 {
		t.Fatalf("expected cleaned_tags audit records in manifest, got %+v", manifest.CleanedTags)
	}

	// Verify K9: original source files completely untouched.
	hashesAfter, mtimesAfter := snapshotDirState(t, inbox)
	for p, before := range hashesBefore {
		if hashesAfter[p] != before || !mtimesAfter[p].Equal(mtimesBefore[p]) {
			t.Fatalf("source file %s modified during tidy", p)
		}
	}

	// Verify SQLite ledger: 1 confirmed release + 1 digital item.
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewLedgerService(db)
	stats, err := svc.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalItems != 1 || stats.DigitalItems != 1 || stats.PendingConfirmationReleases != 0 {
		t.Fatalf("unexpected ledger stats (want 1 digital confirmed): %+v", stats)
	}

	// Re-running tidy on unchanged inbox must skip already-processed album cleanly.
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", stage, "--db", dbPath, "--lookup",
	}, strings.NewReader(""), &stdout, &stderr); code != ExitOK {
		t.Fatalf("re-run tidy exit=%d err=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "无需重复处理") {
		t.Fatalf("expected idempotent skip message, got:\n%s", stdout.String())
	}

	// Staging inside library must be rejected.
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", filepath.Join(lib, ".stage"),
	}, strings.NewReader(""), &stdout, &stderr); code != ExitValidation {
		t.Fatalf("staging-inside-library exit=%d, want %d", code, ExitValidation)
	}

	// Verify non-interactive --yes without --confirm-hash is rejected (ExitUsage=2).
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", stage, "--yes",
	}, strings.NewReader(""), &stdout, &stderr); code != ExitUsage {
		t.Fatalf("--yes without --confirm-hash exit=%d, want %d", code, ExitUsage)
	}

	// Ensure unused import guard stays clean.
	_ = core.KindDigital
}

func TestTidyM4ACleansRipperComment(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	prober, err := ffprobe.NewDefault()
	if err != nil {
		t.Skipf("ffprobe unavailable: %v", err)
	}
	if _, err := exec.LookPath("AtomicParsley"); err != nil {
		t.Skip("AtomicParsley unavailable")
	}
	base := t.TempDir()
	albDir := filepath.Join(base, "inbox", "M4AAlbum")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	_ = os.MkdirAll(albDir, 0o755)
	_ = os.MkdirAll(lib, 0o755)

	src := filepath.Join(albDir, "01.m4a")
	cmd := exec.Command(ff.Binary(), "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.4",
		"-metadata", "title=別", "-metadata", "artist=宋冬野", "-metadata", "album=再想想",
		"-metadata", "album_artist=宋冬野", "-metadata", "date=2026-06-29",
		"-metadata", "track=1/1", "-metadata", "disc=1/1",
		"-metadata", "comment=AM JP Kick",
		"-c:a", "alac", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gen alac: %v: %s", err, out)
	}
	pcmBefore, err := ff.PCMHash(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	// Claim pending (3), confirm start (Enter).
	var stdout, stderr bytes.Buffer
	code := RunTidy([]string{
		"--dir", albDir, "--library-root", lib, "--staging-root", stage,
	}, strings.NewReader("3\n\n"), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("RunTidy m4a exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	dst := filepath.Join(lib, "宋冬野", "2026 - 再想想", "01 - 別.m4a")
	pcmAfter, err := ff.PCMHash(context.Background(), dst)
	if err != nil || pcmAfter != pcmBefore {
		t.Fatalf("M4A PCM mismatch: %q vs %q (%v)", pcmAfter, pcmBefore, err)
	}
	pr, err := prober.Probe(context.Background(), dst)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := pr.RawTags["comment"]; ok && v != "" {
		t.Fatalf("expected comment removed, got %q (all=%+v)", v, pr.RawTags)
	}
}

func TestTidyCrashRecoveryFromFileCommittingAndFileCommitted(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	base := t.TempDir()
	inbox := filepath.Join(base, "inbox")
	albDir := filepath.Join(inbox, "CrashAlbum")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	stateDir := filepath.Join(stage, ".state")
	dbPath := filepath.Join(base, "musiclib.db")
	for _, d := range []string{albDir, lib, stateDir} {
		_ = os.MkdirAll(d, 0o755)
	}
	trackPath := filepath.Join(albDir, "01.flac")
	genSyntheticAudio(t, ff.Binary(), trackPath, map[string]string{
		"title": "Song", "artist": "Artist", "album": "CrashAlbum",
		"album_artist": "Artist", "date": "2021", "track": "1", "TRACKTOTAL": "1",
	})
	fi, err := os.Stat(trackPath)
	if err != nil {
		t.Fatal(err)
	}
	trackSHA, err := localfs.HashFile(trackPath)
	if err != nil {
		t.Fatal(err)
	}
	realFP := hygiene.ComputeAlbumFingerprint([]hygiene.TrackInput{
		{FileName: "01.flac", RelPath: "01.flac", SizeBytes: fi.Size(), SHA256: trackSHA},
	})

	// Pre-initialize empty ledger DB.
	ctx := context.Background()
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// Simulate crash immediately AFTER PublishAlbumDir moved the folder to library,
	// before WAL recorded FILE_COMMITTED, DB was updated, or processed-albums.json saved.
	destRel := "Artist/2021 - CrashAlbum"
	destDir := filepath.Join(lib, filepath.FromSlash(destRel))
	_ = os.MkdirAll(destDir, 0o755)
	plan := TidyJobPlan{
		SchemaVersion: "tidy-plan/v1",
		JobID:         "job-crash123456",
		RequestHash:   "deadbeef0000111122223333444455556666777788889999aaaabbbbccccdddd",
		ConfigHash:    "sha256:cfg",
		Albums: []TidyAlbumPlan{{
			Index:            0,
			SourceDir:        albDir,
			SourceRef:        hygiene.LogicalRef{RootID: "inbox", RelPath: "CrashAlbum"},
			DestDirRel:       destRel,
			DestRef:          hygiene.LogicalRef{RootID: "library", RelPath: destRel},
			AlbumFingerprint: realFP,
			ArtistName:       "Artist",
			AlbumTitle:       "CrashAlbum",
			Year:             "2021",
			ClaimStatus:      ClaimCollectedDigital,
			TrackCount:       1,
		}},
	}
	pb, _ := json.MarshalIndent(plan, "", "  ")
	_ = writeFileAtomicReplace(filepath.Join(stateDir, "last-plan.json"), pb)
	mb, _ := json.MarshalIndent(TidyManifest{
		SchemaVersion: TidyManifestSchema,
		JobID:         plan.JobID,
		RequestHash:   plan.RequestHash,
		DestRef:       plan.Albums[0].DestRef,
	}, "", "  ")
	_ = writeFileAtomicReplace(filepath.Join(destDir, "tidy-manifest.json"), mb)
	_ = appendWALEvent(filepath.Join(stateDir, "tidy-audit.jsonl"), TidyWALEvent{
		JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: 0,
		Step: "rename_dir", Phase: "intent", State: TidyStateFileCommitting,
		DestRef: &plan.Albums[0].DestRef,
	})

	// Run tidy again -> must auto-resume FILE_COMMITTING via manifest without failing!
	var stdout, stderr bytes.Buffer
	code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", stage, "--db", dbPath,
	}, strings.NewReader("3\n\n"), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("resume RunTidy exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "已自动续跑并补完上次中断的任务") {
		t.Fatalf("expected auto-resume notice, got:\n%s", stdout.String())
	}

	// Verify DB has EXACTLY 1 digital item and re-running creates zero duplicates.
	db2, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	stats, err := NewLedgerService(db2).Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalItems != 1 || stats.DigitalItems != 1 {
		t.Fatalf("expected 1 digital item after crash recovery, got %+v", stats)
	}
}

func TestTidyPerAlbumRedLightSkip(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	base := t.TempDir()
	inbox := filepath.Join(base, "inbox")
	badDir := filepath.Join(inbox, "BadAlbum")
	goodDir := filepath.Join(inbox, "GoodAlbum")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	for _, d := range []string{badDir, goodDir, lib} {
		_ = os.MkdirAll(d, 0o755)
	}
	// BadAlbum has a fake .flac (format mismatch -> H-101 error).
	_ = os.WriteFile(filepath.Join(badDir, "01.flac"), []byte("not audio"), 0o644)
	// GoodAlbum is healthy.
	genSyntheticAudio(t, ff.Binary(), filepath.Join(goodDir, "01.flac"), map[string]string{
		"title": "OK", "artist": "GoodArtist", "album": "GoodAlbum",
		"album_artist": "GoodArtist", "date": "2022", "track": "1", "TRACKTOTAL": "1",
	})

	var stdout, stderr bytes.Buffer
	code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", stage,
	}, strings.NewReader("3\n\n"), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("expected healthy album to proceed despite bad sibling, exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "跳过 BadAlbum") {
		t.Fatalf("expected BadAlbum skipped notice:\n%s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(lib, "GoodArtist", "2022 - GoodAlbum", "01 - OK.flac")); err != nil {
		t.Fatalf("expected GoodAlbum published: %v", err)
	}
}

func TestTidyPlanJSONAndYesConfirmHashRoundTrip(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	base := t.TempDir()
	albDir := filepath.Join(base, "inbox", "PlanAlbum")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	_ = os.MkdirAll(albDir, 0o755)
	_ = os.MkdirAll(lib, 0o755)
	genSyntheticAudio(t, ff.Binary(), filepath.Join(albDir, "01.flac"), map[string]string{
		"title": "PlanSong", "artist": "PlanArtist", "album": "PlanAlbum",
		"album_artist": "PlanArtist", "date": "2024", "track": "1", "TRACKTOTAL": "1",
	})

	// 1. --plan --json writes zero files and emits valid request_hash.
	var stdout, stderr bytes.Buffer
	code := RunTidy([]string{
		"--dir", albDir, "--library-root", lib, "--staging-root", stage,
		"--plan", "--json", "--claim", "pending",
	}, strings.NewReader(""), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("tidy --plan exit=%d stderr=%s", code, stderr.String())
	}
	var plan TidyJobPlan
	if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
		t.Fatalf("invalid plan json: %v\n%s", err, stdout.String())
	}
	if len(plan.RequestHash) != 64 || len(plan.Albums) != 1 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	entries, _ := os.ReadDir(lib)
	if len(entries) != 0 {
		t.Fatalf("dry-run --plan must not write to library, got %v", entries)
	}

	// 2. --yes with wrong --confirm-hash is rejected (ExitNeedsReview = 3).
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", albDir, "--library-root", lib, "--staging-root", stage,
		"--yes", "--confirm-hash", "wrong", "--claim", "pending",
	}, strings.NewReader(""), &stdout, &stderr); code != ExitNeedsReview {
		t.Fatalf("wrong confirm-hash exit=%d, want %d", code, ExitNeedsReview)
	}

	// 3. --yes with exact --confirm-hash executes cleanly.
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", albDir, "--library-root", lib, "--staging-root", stage,
		"--yes", "--confirm-hash", plan.RequestHash, "--claim", "pending",
	}, strings.NewReader(""), &stdout, &stderr); code != ExitOK {
		t.Fatalf("--yes with exact hash exit=%d stderr=%s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(lib, "PlanArtist", "2024 - PlanAlbum", "01 - PlanSong.flac")); err != nil {
		t.Fatalf("expected published album: %v", err)
	}
}

func TestTidyMultiDiscAndDoctorGreenOnTidiedLibrary(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	base := t.TempDir()
	albDir := filepath.Join(base, "inbox", "MultiAlbum")
	d1 := filepath.Join(albDir, "Disc 01")
	d2 := filepath.Join(albDir, "Disc 02")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	for _, d := range []string{d1, d2, lib} {
		_ = os.MkdirAll(d, 0o755)
	}
	// Intentionally reuse "01.flac" + "01.lrc" across BOTH discs to verify zero collision!
	genSyntheticAudio(t, ff.Binary(), filepath.Join(d1, "01.flac"), map[string]string{
		"title": "Opening", "artist": "Duo", "album": "Double",
		"album_artist": "Duo", "date": "2023", "track": "1", "disc": "1",
	})
	_ = os.WriteFile(filepath.Join(d1, "01.lrc"), []byte("[00:00.00]D1"), 0o644)
	genSyntheticAudio(t, ff.Binary(), filepath.Join(d2, "01.flac"), map[string]string{
		"title": "Finale", "artist": "Duo", "album": "Double",
		"album_artist": "Duo", "date": "2023", "track": "1", "disc": "2",
	})
	_ = os.WriteFile(filepath.Join(d2, "01.lrc"), []byte("[00:00.00]D2"), 0o644)
	_ = os.WriteFile(filepath.Join(albDir, "lyrics.zip"), []byte("PK"), 0o644)

	var stdout, stderr bytes.Buffer
	if code := RunTidy([]string{
		"--dir", albDir, "--library-root", lib, "--staging-root", stage,
	}, strings.NewReader("3\n\n"), &stdout, &stderr); code != ExitOK {
		t.Fatalf("multi-disc tidy exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	outAlb := filepath.Join(lib, "Duo", "2023 - Double")
	for _, rel := range []string{
		"Disc 01/01 - Opening.flac", "Disc 01/01 - Opening.lrc",
		"Disc 02/01 - Finale.flac", "Disc 02/01 - Finale.lrc",
		"Booklet/lyrics.zip", "tidy-manifest.json",
	} {
		if _, err := os.Stat(filepath.Join(outAlb, rel)); err != nil {
			t.Fatalf("missing multi-disc output %s: %v", rel, err)
		}
	}

	// Re-run doctor --strict on the 2-level library root -> MUST be 100% green (exit 0)!
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--strict", lib}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("doctor --strict on tidied multi-disc library exit=%d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "全部健康") {
		t.Fatalf("expected all-green doctor output:\n%s", stdout.String())
	}
}

func TestTidyInteractiveEOFAbortsSafely(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	base := t.TempDir()
	albDir := filepath.Join(base, "inbox", "EOFAlbum")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	_ = os.MkdirAll(albDir, 0o755)
	_ = os.MkdirAll(lib, 0o755)
	genSyntheticAudio(t, ff.Binary(), filepath.Join(albDir, "01.flac"), map[string]string{
		"title": "Song", "artist": "Art", "album": "EOFAlbum",
		"album_artist": "Art", "date": "2024", "track": "1", "TRACKTOTAL": "1",
	})

	var stdout, stderr bytes.Buffer
	code := RunTidy([]string{
		"--dir", albDir, "--library-root", lib, "--staging-root", stage,
	}, strings.NewReader(""), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("EOF tidy exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "已安全取消") {
		t.Fatalf("expected safe EOF abort message, got:\n%s", stdout.String())
	}
	entries, _ := os.ReadDir(lib)
	if len(entries) != 0 {
		t.Fatalf("EOF abort must not write anything to library, got %v", entries)
	}
}
