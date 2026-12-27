package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// stubProber returns fixed tags for synthetic audio files (no external tools).
type stubProber struct{}

func (stubProber) Probe(_ context.Context, path string) (core.TagProbeResult, error) {
	switch filepath.Base(path) {
	case "01.m4a":
		return core.TagProbeResult{RawTags: map[string]string{
			"title": "第一首", "artist": "歌手甲", "album": "测试专辑", "track": "1/2", "date": "2026-01-02",
		}}, nil
	case "02.m4a":
		return core.TagProbeResult{RawTags: map[string]string{
			"title": "第二首", "artist": "歌手甲", "album": "测试专辑", "track": "2/2", "date": "2026-01-02",
		}}, nil
	}
	return core.TagProbeResult{}, nil
}

type proposalEnv struct {
	dir         string
	root        string
	proposal    archive.Proposal
	proposalWay string
}

func buildProposalEnv(t *testing.T) proposalEnv {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"01.m4a": "audio-one", "02.m4a": "audio-two", "cover.jpg": "jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	album, err := localfs.ScanAlbum(context.Background(), dir, stubProber{})
	if err != nil {
		t.Fatalf("ScanAlbum: %v", err)
	}
	hashes, err := localfs.HashAlbumFiles(album)
	if err != nil {
		t.Fatalf("HashAlbumFiles: %v", err)
	}
	root := filepath.Join(t.TempDir(), "archive-out")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir archive root: %v", err)
	}
	in := archive.ProposalInput{
		Album:       album,
		FileHashes:  hashes,
		ArchiveRoot: root,
		Options:     archive.DefaultNamingOptions(),
	}
	p, err := archive.BuildProposal(context.Background(), in, emptyCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	return writeProposal(t, p, dir, root)
}

func writeProposal(t *testing.T, p archive.Proposal, dir, root string) proposalEnv {
	t.Helper()
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatalf("marshal proposal: %v", err)
	}
	path := filepath.Join(t.TempDir(), "proposal.json")
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatalf("write proposal: %v", err)
	}
	return proposalEnv{dir: dir, root: root, proposal: p, proposalWay: path}
}

func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			out[filepath.ToSlash(rel)+"/"] = "dir"
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		sum := sha256.Sum256(data)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", dir, err)
	}
	return out
}

func equalSnapshots(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func runApply(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := RunApply(args, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func runPlan(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := RunPlan(args, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func TestApplyDryRunApproveRejectCancelFlow(t *testing.T) {
	env := buildProposalEnv(t)
	albumBefore := snapshotDir(t, env.dir)
	rootBefore := snapshotDir(t, env.root)

	// Dry-run (default): valid, no approval, zero writes.
	code, out, errOut := runApply(t, "--plan", env.proposalWay)
	if code != ExitOK {
		t.Fatalf("dry-run exit = %d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "[dry-run]") || !strings.Contains(out, "尚未批准") || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("dry-run output missing markers:\n%s", out)
	}
	if !strings.Contains(out, "→ 歌手甲/2026 - 测试专辑/01 - 第一首.m4a") {
		t.Fatalf("dry-run summary missing target path:\n%s", out)
	}

	// Approve without confirm-hash → 3, re-confirmation required.
	code, _, errOut = runApply(t, "--plan", env.proposalWay, "--approve")
	if code != ExitNeedsReview || !strings.Contains(errOut, "需要重新确认") || !strings.Contains(errOut, env.proposal.RequestHash) {
		t.Fatalf("approve without confirm: code=%d stderr=%s", code, errOut)
	}
	// Wrong confirm-hash → 3.
	code, _, errOut = runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", "deadbeef")
	if code != ExitNeedsReview || !strings.Contains(errOut, "不一致") {
		t.Fatalf("approve wrong confirm: code=%d stderr=%s", code, errOut)
	}
	// Correct confirm-hash → 0 (R-003a validates only, zero writes).
	code, out, errOut = runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", env.proposal.RequestHash)
	if code != ExitOK {
		t.Fatalf("approve exit = %d stderr=%s", code, errOut)
	}
	for _, want := range []string{"审批验证通过", "确认哈希: " + env.proposal.RequestHash, "源文件 SHA-256 一致", "实际文件系统目标无冲突", "R-003a", "不执行数据库写入、文件复制或标签修改"} {
		if !strings.Contains(out, want) {
			t.Fatalf("approve output missing %q:\n%s", want, out)
		}
	}

	// Reject / cancel: 0, zero writes.
	code, out, _ = runApply(t, "--plan", env.proposalWay, "--reject")
	if code != ExitOK || !strings.Contains(out, "已拒绝") || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("reject: code=%d out=%s", code, out)
	}
	code, out, _ = runApply(t, "--plan", env.proposalWay, "--cancel")
	if code != ExitOK || !strings.Contains(out, "已取消") || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("cancel: code=%d out=%s", code, out)
	}

	// No side effects anywhere: sources and archive root unchanged.
	if !equalSnapshots(albumBefore, snapshotDir(t, env.dir)) {
		t.Fatal("album directory was modified by apply")
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, env.root)) {
		t.Fatal("archive root was modified by apply")
	}
}

func TestApplyTamperedProposalRejectedZeroWrites(t *testing.T) {
	env := buildProposalEnv(t)
	raw, err := os.ReadFile(env.proposalWay)
	if err != nil {
		t.Fatalf("read proposal: %v", err)
	}
	if err := os.WriteFile(env.proposalWay, bytes.Replace(raw, []byte("01 - 第一首.m4a"), []byte("01 - 被篡改.m4a"), 1), 0o644); err != nil {
		t.Fatalf("tamper: %v", err)
	}
	albumBefore := snapshotDir(t, env.dir)
	rootBefore := snapshotDir(t, env.root)
	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", env.proposal.RequestHash)
	if code != ExitValidation {
		t.Fatalf("tampered exit = %d, want %d; stderr=%s", code, ExitValidation, errOut)
	}
	if !strings.Contains(errOut, "完整性校验失败") || !strings.Contains(errOut, "未写入任何内容") {
		t.Fatalf("tampered stderr = %s", errOut)
	}
	if !equalSnapshots(albumBefore, snapshotDir(t, env.dir)) || !equalSnapshots(rootBefore, snapshotDir(t, env.root)) {
		t.Fatal("tampered apply modified files")
	}
}

func TestApplySourceChangedRejectedZeroWrites(t *testing.T) {
	env := buildProposalEnv(t)
	if err := os.WriteFile(filepath.Join(env.dir, "01.m4a"), []byte("changed bytes"), 0o644); err != nil {
		t.Fatalf("change source: %v", err)
	}
	rootBefore := snapshotDir(t, env.root)
	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", env.proposal.RequestHash)
	if code != ExitValidation {
		t.Fatalf("source-changed exit = %d, want %d; stderr=%s", code, ExitValidation, errOut)
	}
	if !strings.Contains(errOut, "SHA-256 与提案不一致") || !strings.Contains(errOut, "01.m4a") {
		t.Fatalf("source-changed stderr = %s", errOut)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, env.root)) {
		t.Fatal("source-changed apply modified archive root")
	}
}

func TestApplyFilesystemTargetConflictRejectedZeroWrites(t *testing.T) {
	env := buildProposalEnv(t)
	target := filepath.Join(env.root, filepath.FromSlash(env.proposal.Tracks[0].TargetPath))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir target dir: %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("write existing target: %v", err)
	}
	rootBefore := snapshotDir(t, env.root)
	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", env.proposal.RequestHash)
	if code != ExitValidation {
		t.Fatalf("conflict exit = %d, want %d; stderr=%s", code, ExitValidation, errOut)
	}
	if !strings.Contains(errOut, "归档目标已存在") || !strings.Contains(errOut, env.proposal.Tracks[0].TargetPath) {
		t.Fatalf("conflict stderr = %s", errOut)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, env.root)) {
		t.Fatal("conflict apply modified archive root")
	}
}

func TestApplyMissingArchiveRootRejectedNotCreated(t *testing.T) {
	env := buildProposalEnv(t)
	if err := os.RemoveAll(env.root); err != nil {
		t.Fatalf("remove root: %v", err)
	}
	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", env.proposal.RequestHash)
	if code != ExitValidation {
		t.Fatalf("missing-root exit = %d, want %d; stderr=%s", code, ExitValidation, errOut)
	}
	if !strings.Contains(errOut, "does not exist") {
		t.Fatalf("missing-root stderr = %s", errOut)
	}
	if _, err := os.Stat(env.root); !os.IsNotExist(err) {
		t.Fatalf("archive root was created by apply: %v", err)
	}
}

func TestApplyNeedsReviewRefusedExit3(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "01.m4a"), []byte("audio"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	album := core.AlbumCandidate{
		Dir: dir,
		Tracks: []core.TrackCandidate{{
			FileName: "01.m4a", Path: filepath.Join(dir, "01.m4a"), Ext: ".m4a", SizeBytes: 5,
			Tags: core.Tags{}, RawTags: map[string]string{}, MissingFields: core.MissingFirstBatch(core.Tags{}),
		}},
	}
	hashes, err := localfs.HashAlbumFiles(album)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	root := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	p, err := archive.BuildProposal(context.Background(), archive.ProposalInput{Album: album, FileHashes: hashes, ArchiveRoot: root, Options: archive.DefaultNamingOptions()}, emptyCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	env := writeProposal(t, p, dir, root)
	rootBefore := snapshotDir(t, root)
	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", env.proposal.RequestHash)
	if code != ExitNeedsReview {
		t.Fatalf("needs_review exit = %d, want %d; stderr=%s", code, ExitNeedsReview, errOut)
	}
	if !strings.Contains(errOut, "不可应用") || !strings.Contains(errOut, "未写入任何内容") || !strings.Contains(errOut, "缺少") {
		t.Fatalf("needs_review stderr = %s", errOut)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("needs_review apply modified archive root")
	}
}

func TestApplyUsageAndBadProposal(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := RunApply(nil, &out, &errBuf); code != ExitUsage {
		t.Fatalf("no --plan exit = %d, want 2", code)
	}
	if code := RunApply([]string{"--plan", "x", "--approve", "--reject"}, &out, &errBuf); code != ExitUsage {
		t.Fatalf("conflicting actions exit = %d, want 2", code)
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("not json"), 0o644); err != nil {
		t.Fatalf("write bad: %v", err)
	}
	code, _, errOut := runApply(t, "--plan", bad)
	if code != ExitValidation || !strings.Contains(errOut, "解析失败") {
		t.Fatalf("bad JSON: code=%d stderr=%s", code, errOut)
	}
	code, _, errOut = runApply(t, "--plan", filepath.Join(t.TempDir(), "missing.json"))
	if code != ExitValidation || !strings.Contains(errOut, "无法读取") {
		t.Fatalf("missing plan: code=%d stderr=%s", code, errOut)
	}
}

func TestPlanUsageAndNoSideEffectsOnMissingRoot(t *testing.T) {
	// Missing --dir → usage 2.
	code, _, _ := runPlan(t)
	if code != ExitUsage {
		t.Fatalf("plan without --dir exit = %d, want 2", code)
	}
	// Nonexistent album dir → runtime 5.
	code, _, errOut := runPlan(t, "--dir", filepath.Join(t.TempDir(), "nope"))
	if code != ExitRuntime {
		t.Fatalf("plan nonexistent dir exit = %d, want 5; stderr=%s", code, errOut)
	}
	// Bad template → usage 2.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "01.m4a"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	code, _, errOut = runPlan(t, "--dir", dir, "--template", "{artist}/{bogus}/{title}.{ext}")
	if code != ExitUsage || !strings.Contains(errOut, "naming template") {
		t.Fatalf("bad template exit = %d stderr=%s", code, errOut)
	}
	// Nonexistent --db is never created → runtime 5.
	dbPath := filepath.Join(t.TempDir(), "missing.db")
	code, _, errOut = runPlan(t, "--dir", dir, "--db", dbPath)
	if code != ExitRuntime || !strings.Contains(errOut, "does not exist") {
		t.Fatalf("missing db exit = %d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("plan created the catalog database: %v", err)
	}
}

func requireRealFixture(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("MUSICLIB_TEST_ALBUM")
	if dir == "" {
		t.Skip("MUSICLIB_TEST_ALBUM not set; skipping real-fixture CLI test")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("MUSICLIB_TEST_ALBUM is set but fixture directory is missing: %v", err)
	}
	return dir
}

func TestPlanAndApplyRealAlbumCLIFlow(t *testing.T) {
	fixture := requireRealFixture(t)
	root := filepath.Join(t.TempDir(), "archive-out")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "proposal.json")
	code, out, errOut := runPlan(t, "--dir", fixture, "--archive-root", root, "--out", outPath)
	if code != ExitOK {
		t.Fatalf("plan exit = %d stderr=%s", code, errOut)
	}
	for _, want := range []string{
		"MusicLib 提案 prp_", "可批准（ready_for_approval）",
		"→ 宋冬野/2026 - 再想想/01 - 雨 (Intro).m4a",
		"再想想 歌词文件.zip",
		"musiclib apply --plan " + outPath + " --approve --confirm-hash ",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan summary missing %q:\n%s", want, out)
		}
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read proposal file: %v", err)
	}
	var p archive.Proposal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal proposal: %v", err)
	}
	if err := archive.VerifyProposalHash(p); err != nil {
		t.Fatalf("proposal hash verification: %v", err)
	}
	if p.Status != archive.ProposalReady || len(p.Tracks) == 0 || len(p.Sources) < len(p.Tracks) {
		t.Fatalf("proposal status/tracks/sources = %q/%d/%d", p.Status, len(p.Tracks), len(p.Sources))
	}
	if !strings.Contains(out, fmt.Sprintf("逐文件审阅（%d）", len(p.Tracks))) {
		t.Fatalf("summary track count mismatch:\n%s", out)
	}

	rootBefore := snapshotDir(t, root)
	code, out, errOut = runApply(t, "--plan", outPath, "--approve", "--confirm-hash", p.RequestHash)
	if code != ExitOK {
		t.Fatalf("apply approve exit = %d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "审批验证通过") || !strings.Contains(out, "确认哈希: "+p.RequestHash) {
		t.Fatalf("approve output:\n%s", out)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("apply approve modified archive root (R-003a must be zero-write)")
	}
	// --json mode prints parseable JSON.
	code, out, errOut = runPlan(t, "--dir", fixture, "--archive-root", root, "--json")
	if code != ExitOK {
		t.Fatalf("plan --json exit = %d stderr=%s", code, errOut)
	}
	var pj archive.Proposal
	if err := json.Unmarshal([]byte(out), &pj); err != nil {
		t.Fatalf("plan --json output is not JSON: %v\n%s", err, out)
	}
	if err := archive.VerifyProposalHash(pj); err != nil {
		t.Fatalf("plan --json hash: %v", err)
	}
}

func seedTwoVersionCatalog(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "catalog.db")
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	ts := "2026-12-26T00:00:00Z"
	exec := func(q string, args ...any) {
		if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('a1', '宋冬野', 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO releases (id, title, release_year, version, created_at, updated_at) VALUES ('r1', '再想想', 2020, 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO releases (id, title, release_year, version, created_at, updated_at) VALUES ('r2', '再想想', 2026, 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r1', 'a1', 1, 'main', '宋冬野')`)
	exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r2', 'a1', 1, 'main', '宋冬野')`)
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	return dbPath
}

func TestPlanChooseReleaseThenApproveRealAlbum(t *testing.T) {
	fixture := requireRealFixture(t)
	dbPath := seedTwoVersionCatalog(t)
	dbBefore, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db: %v", err)
	}
	root := filepath.Join(t.TempDir(), "archive-out")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	plan1 := filepath.Join(t.TempDir(), "p1.json")
	code, out, errOut := runPlan(t, "--dir", fixture, "--db", dbPath, "--archive-root", root, "--out", plan1)
	if code != ExitOK {
		t.Fatalf("plan with db exit = %d stderr=%s", code, errOut)
	}
	for _, want := range []string{"需人工确认", "候选发行版本（2 个", "id=r1", "id=r2", "--choose-release"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ambiguous plan output missing %q:\n%s", want, out)
		}
	}
	// Apply on needs_review proposal → 3 and zero writes.
	code, _, errOut = runApply(t, "--plan", plan1)
	if code != ExitNeedsReview || !strings.Contains(errOut, "不可应用") {
		t.Fatalf("apply needs_review: code=%d stderr=%s", code, errOut)
	}

	// Explicit human choice resolves the ambiguity without editing tags.
	plan2 := filepath.Join(t.TempDir(), "p2.json")
	code, out, errOut = runPlan(t, "--dir", fixture, "--db", dbPath, "--archive-root", root, "--choose-release", "r2", "--out", plan2)
	if code != ExitOK {
		t.Fatalf("plan --choose-release exit = %d stderr=%s", code, errOut)
	}
	for _, want := range []string{"可批准（ready_for_approval）", "人工选择: release_id=r2（来自 2 个候选）", "选择依据:", "← 人工选择"} {
		if !strings.Contains(out, want) {
			t.Fatalf("chosen plan output missing %q:\n%s", want, out)
		}
	}
	raw, err := os.ReadFile(plan2)
	if err != nil {
		t.Fatalf("read p2: %v", err)
	}
	var p archive.Proposal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal p2: %v", err)
	}
	if err := archive.VerifyProposalHash(p); err != nil {
		t.Fatalf("p2 hash: %v", err)
	}
	if p.Identity.Release.Selection == nil || p.Identity.Release.Selection.ReleaseID != "r2" {
		t.Fatalf("selection not in JSON: %+v", p.Identity.Release.Selection)
	}

	// Approve with the chosen proposal's hash.
	rootBefore := snapshotDir(t, root)
	code, out, errOut = runApply(t, "--plan", plan2, "--approve", "--confirm-hash", p.RequestHash)
	if code != ExitOK {
		t.Fatalf("apply chosen exit = %d stderr=%s", code, errOut)
	}
	for _, want := range []string{"审批验证通过", "人工选定 release_id=r2（来自 2 个候选）", "确认哈希: " + p.RequestHash} {
		if !strings.Contains(out, want) {
			t.Fatalf("approve chosen output missing %q:\n%s", want, out)
		}
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("approve modified archive root")
	}
	dbAfter, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db after: %v", err)
	}
	if !bytes.Equal(dbBefore, dbAfter) {
		t.Fatal("catalog database bytes changed during plan/apply")
	}

	// Invalid candidate id → usage error listing is not needed but clear message.
	code, _, errOut = runPlan(t, "--dir", fixture, "--db", dbPath, "--archive-root", root, "--choose-release", "r9")
	if code != ExitUsage || !strings.Contains(errOut, "不在专辑级候选列表") {
		t.Fatalf("bad choose id: code=%d stderr=%s", code, errOut)
	}
}

func withStubProber(t *testing.T) {
	t.Helper()
	old := newProber
	newProber = func() (core.TagProber, error) { return stubProber{}, nil }
	t.Cleanup(func() { newProber = old })
}

func syntheticAlbumDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"01.m4a": "audio-one", "02.m4a": "audio-two", "cover.jpg": "jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func seedCatalog(t *testing.T, artistName, albumTitle string, years ...int) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "catalog.db")
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	ts := "2026-12-26T00:00:00Z"
	exec := func(q string, args ...any) {
		if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('a1', ?, 1, ?, ?)`, artistName, ts, ts)
	for i, y := range years {
		rid := fmt.Sprintf("r%d", i+1)
		exec(`INSERT INTO releases (id, title, release_year, version, created_at, updated_at) VALUES (?, ?, ?, 1, ?, ?)`, rid, albumTitle, y, ts, ts)
		exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, 'a1', 1, 'main', ?)`, rid, artistName)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	return dbPath
}

// TestPlanSuccessAndOutSafetyWithStubProber covers the plan success path
// without ffprobe or the real fixture (always runs in default go test).
func TestPlanSuccessAndOutSafetyWithStubProber(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	root := filepath.Join(t.TempDir(), "archive-out")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "proposal.json")
	code, out, errOut := runPlan(t, "--dir", dir, "--archive-root", root, "--out", outPath)
	if code != ExitOK {
		t.Fatalf("plan stub exit = %d stderr=%s", code, errOut)
	}
	for _, want := range []string{
		"可批准（ready_for_approval）", "逐文件审阅（2）",
		"→ 歌手甲/2026 - 测试专辑/01 - 第一首.m4a",
		"结构化提案已写入: " + outPath,
		"musiclib apply --plan " + outPath + " --approve --confirm-hash ",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("stub plan summary missing %q:\n%s", want, out)
		}
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read proposal: %v", err)
	}
	var p archive.Proposal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := archive.VerifyProposalHash(p); err != nil {
		t.Fatalf("verify hash: %v", err)
	}
	if p.Status != archive.ProposalReady || len(p.Tracks) != 2 {
		t.Fatalf("stub proposal = %q/%d", p.Status, len(p.Tracks))
	}
	// Dry-run/approve on the stub proposal works end-to-end without ffprobe.
	rootBefore := snapshotDir(t, root)
	if code, out, errOut := runApply(t, "--plan", outPath, "--approve", "--confirm-hash", p.RequestHash); code != ExitOK {
		t.Fatalf("stub approve exit=%d stderr=%s", code, errOut)
	} else if !strings.Contains(out, "审批验证通过") {
		t.Fatalf("stub approve output:\n%s", out)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("stub approve modified archive root")
	}

	// --out must never overwrite an existing file.
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	before := snapshotDir(t, filepath.Dir(outPath))
	code, _, errOut = runPlan(t, "--dir", dir, "--archive-root", root, "--out", outPath)
	if code != ExitUsage || !strings.Contains(errOut, "输出文件已存在（拒绝覆盖）") {
		t.Fatalf("existing --out: code=%d stderr=%s", code, errOut)
	}
	if !equalSnapshots(before, snapshotDir(t, filepath.Dir(outPath))) {
		t.Fatal("refused --out modified the existing file or left temp files")
	}
	// --out inside the source album dir is refused.
	note := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(note, []byte("keep me"), 0o644); err != nil {
		t.Fatalf("write note: %v", err)
	}
	albumBefore := snapshotDir(t, dir)
	code, _, errOut = runPlan(t, "--dir", dir, "--archive-root", root, "--out", note)
	if code != ExitUsage || !strings.Contains(errOut, "不得写入源专辑目录") {
		t.Fatalf("--out in album dir: code=%d stderr=%s", code, errOut)
	}
	if !equalSnapshots(albumBefore, snapshotDir(t, dir)) {
		t.Fatal("refused --out modified album directory")
	}
	// --out equal to --db is refused.
	dbPath := filepath.Join(t.TempDir(), "catalog.db")
	code, _, errOut = runPlan(t, "--dir", dir, "--db", dbPath, "--out", dbPath)
	if code != ExitUsage || !strings.Contains(errOut, "不得指向目录数据库") {
		t.Fatalf("--out == --db: code=%d stderr=%s", code, errOut)
	}
	// -h exits 0 without running.
	if code, _, _ := runPlan(t, "-h"); code != ExitOK {
		t.Fatalf("plan -h exit = %d, want 0", code)
	}
	// --json emits pure JSON even when archive root is missing; warning on stderr.
	missingRoot := filepath.Join(t.TempDir(), "no-such-root")
	code, out, errOut = runPlan(t, "--dir", dir, "--archive-root", missingRoot, "--json")
	if code != ExitOK {
		t.Fatalf("plan --json missing root exit=%d stderr=%s", code, errOut)
	}
	var pj archive.Proposal
	if err := json.Unmarshal([]byte(out), &pj); err != nil {
		t.Fatalf("plan --json output not parseable: %v\n%s", err, out)
	}
	if !strings.Contains(errOut, "归档根目录不存在") {
		t.Fatalf("--json missing-root warning missing on stderr: %q", errOut)
	}
	if _, err := os.Stat(missingRoot); !os.IsNotExist(err) {
		t.Fatalf("plan created archive root: %v", err)
	}
}

// TestPlanChooseReleaseAndApproveWithStubProber covers candidate selection and
// approval without ffprobe/fixture (default go test), including the clean
// read-only catalog requirement (no WAL companions created).
func TestPlanChooseReleaseAndApproveWithStubProber(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	root := filepath.Join(t.TempDir(), "archive-out")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	dbPath := seedCatalog(t, "歌手甲", "测试专辑", 2020, 2026)
	dbBefore, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db: %v", err)
	}
	dbDirBefore := dirListingOf(t, filepath.Dir(dbPath))

	p1 := filepath.Join(t.TempDir(), "p1.json")
	code, out, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", root, "--out", p1)
	if code != ExitOK {
		t.Fatalf("stub ambiguous plan exit=%d stderr=%s", code, errOut)
	}
	for _, want := range []string{"需人工确认", "候选发行版本（2 个", "id=r1", "id=r2", "--choose-release"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ambiguous stub summary missing %q:\n%s", want, out)
		}
	}
	if code, _, _ := runApply(t, "--plan", p1); code != ExitNeedsReview {
		t.Fatalf("apply needs_review exit = %d, want 3", code)
	}

	p2 := filepath.Join(t.TempDir(), "p2.json")
	code, out, errOut = runPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", root, "--choose-release", "r2", "--out", p2)
	if code != ExitOK {
		t.Fatalf("stub chosen plan exit=%d stderr=%s", code, errOut)
	}
	for _, want := range []string{"可批准（ready_for_approval）", "人工选择: release_id=r2（来自 2 个候选）", "选择依据:", "← 人工选择"} {
		if !strings.Contains(out, want) {
			t.Fatalf("chosen stub summary missing %q:\n%s", want, out)
		}
	}
	raw, err := os.ReadFile(p2)
	if err != nil {
		t.Fatalf("read p2: %v", err)
	}
	var p archive.Proposal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal p2: %v", err)
	}
	if err := archive.VerifyProposalHash(p); err != nil {
		t.Fatalf("p2 hash: %v", err)
	}
	if p.Identity.Release.Selection == nil || p.Identity.Release.Selection.ReleaseID != "r2" {
		t.Fatalf("selection = %+v", p.Identity.Release.Selection)
	}
	rootBefore := snapshotDir(t, root)
	code, out, errOut = runApply(t, "--plan", p2, "--approve", "--confirm-hash", p.RequestHash)
	if code != ExitOK {
		t.Fatalf("stub chosen approve exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "人工选定 release_id=r2（来自 2 个候选）") {
		t.Fatalf("approve chosen output:\n%s", out)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("stub approve modified archive root")
	}
	dbAfter, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db after: %v", err)
	}
	if !bytes.Equal(dbBefore, dbAfter) {
		t.Fatal("catalog database bytes changed")
	}
	if got := dirListingOf(t, filepath.Dir(dbPath)); !equalStringSlices(got, dbDirBefore) {
		t.Fatalf("catalog directory changed (WAL companions created?): %v -> %v", dbDirBefore, got)
	}
	// Invalid candidate id → clear usage error.
	code, _, errOut = runPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", root, "--choose-release", "r9")
	if code != ExitUsage || !strings.Contains(errOut, "不在专辑级候选列表") {
		t.Fatalf("stub bad choose id: code=%d stderr=%s", code, errOut)
	}
}

func dirListingOf(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	out := make([]string, 0, len(ents))
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestApplyRejectsTraversalTargetEvenWithValidHash: a hand-crafted (rehashed)
// proposal pointing outside the archive root is refused with zero writes.
func TestApplyRejectsTraversalTargetEvenWithValidHash(t *testing.T) {
	env := buildProposalEnv(t)
	p := env.proposal
	p.Tracks = append([]archive.TrackProposal(nil), p.Tracks...)
	p.Tracks[0].TargetPath = "../escape/01.m4a"
	h, err := archive.ComputeRequestHash(p)
	if err != nil {
		t.Fatalf("ComputeRequestHash: %v", err)
	}
	p.RequestHash = h
	p.ProposalID = "prp_" + h[:16]
	env = writeProposal(t, p, env.dir, env.root)

	rootBefore := snapshotDir(t, env.root)
	escapeDir := filepath.Join(filepath.Dir(env.root), "escape")
	if _, err := os.Stat(escapeDir); !os.IsNotExist(err) {
		t.Fatalf("unexpected escape dir before apply: %v", err)
	}
	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", h)
	if code != ExitValidation {
		t.Fatalf("traversal exit = %d, want %d; stderr=%s", code, ExitValidation, errOut)
	}
	if !strings.Contains(errOut, "目标路径不安全") || !strings.Contains(errOut, "..") {
		t.Fatalf("traversal stderr = %s", errOut)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, env.root)) {
		t.Fatal("traversal apply modified archive root")
	}
	if _, err := os.Stat(escapeDir); !os.IsNotExist(err) {
		t.Fatalf("apply created path outside archive root: %v", err)
	}
}

func TestApplySymlinkArchiveRootConflictDetected(t *testing.T) {
	env := buildProposalEnv(t)
	realRoot := filepath.Join(t.TempDir(), "real-archive")
	target := filepath.Join(realRoot, filepath.FromSlash(env.proposal.Tracks[0].TargetPath))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	linkRoot := filepath.Join(t.TempDir(), "archive-link")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	p := env.proposal
	p.ArchiveRoot = linkRoot
	h, err := archive.ComputeRequestHash(p)
	if err != nil {
		t.Fatalf("ComputeRequestHash: %v", err)
	}
	p.RequestHash = h
	p.ProposalID = "prp_" + h[:16]
	env = writeProposal(t, p, env.dir, linkRoot)
	realBefore := snapshotDir(t, realRoot)

	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", h)
	if code != ExitValidation {
		t.Fatalf("symlink root conflict exit = %d, want %d; stderr=%s", code, ExitValidation, errOut)
	}
	if !strings.Contains(errOut, "归档目标已存在") {
		t.Fatalf("symlink root stderr = %s", errOut)
	}
	if !equalSnapshots(realBefore, snapshotDir(t, realRoot)) {
		t.Fatal("symlink root apply modified real archive directory")
	}
}

func TestApplyUnknownFieldTrailingAndRejectSemantics(t *testing.T) {
	env := buildProposalEnv(t)
	raw, err := os.ReadFile(env.proposalWay)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	// Unknown field → strict decode rejects (exit 4).
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	m["extra_field"] = "sneaky"
	withExtra, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatalf("marshal map: %v", err)
	}
	evil := filepath.Join(t.TempDir(), "evil.json")
	if err := os.WriteFile(evil, append(withExtra, '\n'), 0o644); err != nil {
		t.Fatalf("write evil: %v", err)
	}
	if code, _, errOut := runApply(t, "--plan", evil, "--approve", "--confirm-hash", env.proposal.RequestHash); code != ExitValidation || !strings.Contains(errOut, "解析失败") {
		t.Fatalf("unknown field: code=%d stderr=%s", code, errOut)
	}
	// Trailing JSON → exit 4.
	trailing := filepath.Join(t.TempDir(), "trailing.json")
	if err := os.WriteFile(trailing, append(raw, []byte(" {}\n")...), 0o644); err != nil {
		t.Fatalf("write trailing: %v", err)
	}
	if code, _, errOut := runApply(t, "--plan", trailing, "--approve", "--confirm-hash", env.proposal.RequestHash); code != ExitValidation || !strings.Contains(errOut, "多余内容") {
		t.Fatalf("trailing: code=%d stderr=%s", code, errOut)
	}
	// Reject/cancel succeed (zero-write) even on a tampered-but-parseable proposal.
	tampered := filepath.Join(t.TempDir(), "tampered.json")
	if err := os.WriteFile(tampered, bytes.Replace(raw, []byte("01 - 第一首.m4a"), []byte("01 - 被篡改.m4a"), 1), 0o644); err != nil {
		t.Fatalf("write tampered: %v", err)
	}
	before := snapshotDir(t, filepath.Dir(tampered))
	if code, out, _ := runApply(t, "--plan", tampered, "--reject"); code != ExitOK || !strings.Contains(out, "已拒绝") || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("reject tampered: code=%d out=%s", code, out)
	}
	if code, out, _ := runApply(t, "--plan", tampered, "--cancel"); code != ExitOK || !strings.Contains(out, "已取消") || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("cancel tampered: code=%d out=%s", code, out)
	}
	if !equalSnapshots(before, snapshotDir(t, filepath.Dir(tampered))) {
		t.Fatal("reject/cancel modified proposal directory")
	}
	// --confirm-hash alone is a usage error; -h exits 0.
	if code, _, _ := runApply(t, "--plan", env.proposalWay, "--confirm-hash", env.proposal.RequestHash); code != ExitUsage {
		t.Fatalf("--confirm-hash alone exit = %d, want 2", code)
	}
	if code, _, _ := runApply(t, "-h"); code != ExitOK {
		t.Fatalf("apply -h exit = %d, want 0", code)
	}
}

func TestPlanOutSymlinkAndSpecialPathProtection(t *testing.T) {
	withStubProber(t)
	album := syntheticAlbumDir(t)
	albumBefore := snapshotDir(t, album)

	// Normal output through a symlinked parent directory works and writes the
	// file at the real destination (never inside the source album).
	safeDir := t.TempDir()
	symParent := filepath.Join(t.TempDir(), "alias-parent")
	if err := os.Symlink(safeDir, symParent); err != nil {
		t.Fatalf("symlink parent: %v", err)
	}
	specialName := "提案 'special' $ (x) & y.json"
	outAlias := filepath.Join(symParent, specialName)
	rootDir := filepath.Join(t.TempDir(), "archive-out")
	if err := os.Mkdir(rootDir, 0o755); err != nil {
		t.Fatalf("mkdir archive root: %v", err)
	}
	code, out, errOut := runPlan(t, "--dir", album, "--archive-root", rootDir, "--out", outAlias)
	if code != ExitOK {
		t.Fatalf("special path plan exit=%d stderr=%s", code, errOut)
	}
	realOut := filepath.Join(safeDir, specialName)
	raw, err := os.ReadFile(realOut)
	if err != nil {
		t.Fatalf("proposal not written at resolved real path %q: %v", realOut, err)
	}
	var p archive.Proposal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := archive.VerifyProposalHash(p); err != nil {
		t.Fatalf("hash: %v", err)
	}
	quotedOut := ShellQuote(outAlias)
	wantCmd := "musiclib apply --plan " + quotedOut + " --approve --confirm-hash " + p.RequestHash
	if !strings.Contains(out, wantCmd) {
		t.Fatalf("summary next-step command not shell-quoted as expected:\nwant substring: %s\n%s", wantCmd, out)
	}
	// Dry-run and missing-confirm-hash prompts use the same safe quoting.
	code, dryOut, dryErr := runApply(t, "--plan", outAlias)
	if code != ExitOK {
		t.Fatalf("dry-run special path exit=%d stderr=%s", code, dryErr)
	}
	if !strings.Contains(dryOut, "确认请运行: musiclib apply --plan "+quotedOut+" --approve --confirm-hash "+p.RequestHash) {
		t.Fatalf("dry-run command not quoted:\n%s", dryOut)
	}
	code, _, errOut = runApply(t, "--plan", outAlias, "--approve")
	if code != ExitNeedsReview || !strings.Contains(errOut, "--plan "+quotedOut+" ") {
		t.Fatalf("missing confirm-hash prompt quoting: code=%d stderr=%s", code, errOut)
	}
	if code, _, _ := runApply(t, "--plan", outAlias, "--approve", "--confirm-hash", p.RequestHash); code != ExitOK {
		t.Fatalf("approve special path exit=%d", code)
	}

	// --out via a symlink pointing into the source album dir is refused before
	// any file is created there.
	evilParent := filepath.Join(t.TempDir(), "evil-parent")
	if err := os.Symlink(album, evilParent); err != nil {
		t.Fatalf("symlink evil parent: %v", err)
	}
	code, _, errOut = runPlan(t, "--dir", album, "--out", filepath.Join(evilParent, "escape.json"))
	if code != ExitUsage || !strings.Contains(errOut, "不得写入源专辑目录") {
		t.Fatalf("symlink-to-album --out: code=%d stderr=%s", code, errOut)
	}
	// Source album given through a symlink, --out at its real path: refused too.
	albumAlias := filepath.Join(t.TempDir(), "album-alias")
	if err := os.Symlink(album, albumAlias); err != nil {
		t.Fatalf("symlink album: %v", err)
	}
	code, _, errOut = runPlan(t, "--dir", albumAlias, "--out", filepath.Join(album, "escape2.json"))
	if code != ExitUsage || !strings.Contains(errOut, "不得写入源专辑目录") {
		t.Fatalf("album via symlink --out real path: code=%d stderr=%s", code, errOut)
	}
	if !equalSnapshots(albumBefore, snapshotDir(t, album)) {
		t.Fatal("refused symlink --out modified source album directory")
	}

	// Existing symlink at --out is treated as exists (never overwritten).
	linkTarget := filepath.Join(album, "01.m4a")
	existingLink := filepath.Join(safeDir, "existing-link.json")
	if err := os.Symlink(linkTarget, existingLink); err != nil {
		t.Fatalf("symlink existing out: %v", err)
	}
	code, _, errOut = runPlan(t, "--dir", album, "--out", existingLink)
	if code != ExitUsage || !strings.Contains(errOut, "输出文件已存在") {
		t.Fatalf("existing symlink --out: code=%d stderr=%s", code, errOut)
	}
	if !equalSnapshots(albumBefore, snapshotDir(t, album)) {
		t.Fatal("existing symlink --out modified album")
	}

	// --out resolving to the real catalog DB WAL path through symlinks is refused.
	realDBDir := t.TempDir()
	realDBTarget := filepath.Join(realDBDir, "catalog.db")
	if err := os.WriteFile(realDBTarget, []byte("dummy"), 0o644); err != nil {
		t.Fatalf("write dummy db: %v", err)
	}
	dbAliasDir := t.TempDir()
	dbAlias := filepath.Join(dbAliasDir, "catalog.db")
	if err := os.Symlink(realDBTarget, dbAlias); err != nil {
		t.Fatalf("symlink db: %v", err)
	}
	outAliasDir := filepath.Join(t.TempDir(), "out-alias-dir")
	if err := os.Symlink(realDBDir, outAliasDir); err != nil {
		t.Fatalf("symlink out dir: %v", err)
	}
	code, _, errOut = runPlan(t, "--dir", album, "--db", dbAlias, "--out", filepath.Join(outAliasDir, "catalog.db-wal"))
	if code != ExitUsage || !strings.Contains(errOut, "不得指向目录数据库") {
		t.Fatalf("resolved DB WAL --out: code=%d stderr=%s", code, errOut)
	}

	// Missing output directory is a usage error (resolved before any scan/write).
	missingParentOut := filepath.Join(t.TempDir(), "no-such-dir", "out.json")
	code, _, errOut = runPlan(t, "--dir", album, "--out", missingParentOut)
	if code != ExitUsage || !strings.Contains(errOut, "输出目录不存在或无法解析") {
		t.Fatalf("missing --out parent: code=%d stderr=%s", code, errOut)
	}
	if !equalSnapshots(albumBefore, snapshotDir(t, album)) {
		t.Fatal("refused --out operations modified source album directory")
	}
}

func TestApplyEmptyProposalRefusedExit3(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	p := archive.Proposal{
		SchemaVersion: archive.ProposalSchemaVersion,
		Status:        archive.ProposalReady,
		AlbumDir:      dir,
		ArchiveRoot:   root,
	}
	h, err := archive.ComputeRequestHash(p)
	if err != nil {
		t.Fatalf("ComputeRequestHash: %v", err)
	}
	p.RequestHash = h
	p.ProposalID = "prp_" + h[:16]
	env := writeProposal(t, p, dir, root)
	rootBefore := snapshotDir(t, root)
	code, _, errOut := runApply(t, "--plan", env.proposalWay, "--approve", "--confirm-hash", h)
	if code != ExitNeedsReview {
		t.Fatalf("empty proposal exit = %d, want %d; stderr=%s", code, ExitNeedsReview, errOut)
	}
	if !strings.Contains(errOut, "没有任何曲目") || !strings.Contains(errOut, "没有任何源文件") {
		t.Fatalf("empty proposal stderr = %s", errOut)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("empty proposal apply modified archive root")
	}
}
