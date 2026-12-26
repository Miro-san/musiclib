package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/musiclib/internal/core"
	"example.com/musiclib/internal/storage"
)

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

type claimReleaseSpec struct {
	ID     string
	Title  string
	Year   int
	Status string
	// Existing items to seed for this release: each entry is a kind.
	Items []string
}

type claimFixture struct {
	dbPath string
	specs  []claimReleaseSpec
}

// seedClaimCatalog creates a migrated v2 catalog under t.TempDir(). If
// artistID is empty, no artist row is created (new-artist path). Releases
// listed in specs are inserted with their seed items.
func seedClaimCatalog(t *testing.T, artistID, artistName string, specs ...claimReleaseSpec) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "catalog.db")
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	ts := "2026-12-26T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	if artistID != "" {
		exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`, artistID, artistName, ts, ts)
	}
	for _, spec := range specs {
		status := spec.Status
		if status == "" {
			status = "confirmed"
		}
		exec(`INSERT INTO releases (id, title, release_year, year_precision, status, version, created_at, updated_at) VALUES (?, ?, ?, 'exact', ?, 1, ?, ?)`,
			spec.ID, spec.Title, spec.Year, status, ts, ts)
		if artistID != "" {
			exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', ?)`,
				spec.ID, artistID, artistName)
		}
		for i, kind := range spec.Items {
			exec(`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, ?, 1, ?, ?)`,
				fmt.Sprintf("seed-%s-%s-%d", spec.ID, kind, i), spec.ID, kind, ts, ts)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	return dbPath
}

func openClaimDB(t *testing.T, dbPath string) *storage.Catalog {
	t.Helper()
	db, err := storage.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return storage.NewCatalog(db)
}

func openReadOnlyRetry(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		db, err := storage.OpenReadOnly(context.Background(), dbPath)
		if err == nil {
			return db
		}
		// Concurrently closed writer pools may leave a -wal companion that
		// SQLite removes asynchronously; wait briefly before failing.
		if time.Now().Before(deadline) && strings.Contains(err.Error(), "WAL companion") {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		t.Fatalf("OpenReadOnly: %v", err)
	}
}

func countClaimRows(t *testing.T, dbPath string, query string, args ...any) int {
	t.Helper()
	// Use the normal open path: concurrent writer pools can transiently leave
	// a -wal companion that strict read-only mode refuses.
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

func queryClaimString(t *testing.T, dbPath, query string, args ...any) string {
	t.Helper()
	db, err := storage.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	defer db.Close()
	var s string
	if err := db.QueryRow(query, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return s
}

func claimForeignKeyCheckRows(t *testing.T, dbPath string) int {
	t.Helper()
	db, err := storage.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("foreign_key_check rows: %v", err)
	}
	return n
}

func queryClaimNullString(t *testing.T, dbPath, query string, args ...any) *string {
	t.Helper()
	db, err := storage.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	defer db.Close()
	var s *string
	if err := db.QueryRow(query, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return s
}

func claimPlan(t *testing.T, args ...string) (int, string, string, core.Proposal, string) {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "proposal.json")
	all := append([]string{}, args...)
	all = append(all, "--out", outPath)
	code, out, errOut := runPlan(t, all...)
	if code != ExitOK {
		return code, out, errOut, core.Proposal{}, outPath
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read proposal %s: %v", outPath, err)
	}
	var p core.Proposal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal proposal: %v", err)
	}
	return code, out, errOut, p, outPath
}

func readDBBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read db bytes: %v", err)
	}
	return b
}

func approveClaim(t *testing.T, planPath, hash string) (int, string, string) {
	t.Helper()
	return runApply(t, "--plan", planPath, "--approve", "--confirm-hash", hash)
}

// ---------------------------------------------------------------------------
// T-CX-01 CLI usage / help / flag matrix
// ---------------------------------------------------------------------------

func TestClaimCLIUsageAndHelpMatrix(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	root := filepath.Join(t.TempDir(), "archive")
	_ = os.Mkdir(root, 0o755)

	for _, args := range [][]string{{"plan", "-h"}, {"apply", "-h"}} {
		var out, errBuf bytes.Buffer
		code := runWithIOForTest(args, &out, &errBuf)
		if code != ExitOK {
			t.Fatalf("%v exit = %d, want 0", args, code)
		}
	}

	badCases := [][]string{
		{"--dir", dir, "--collect", "", "--out", filepath.Join(t.TempDir(), "x.json")},
		{"--dir", dir, "--collect", "vinyl"},
		{"--dir", dir, "--collect", "PHYSICAL"},
		{"--dir", dir, "--collect", "physical", "--new-release", "--choose-release", "r1"},
		{"--dir", dir, "--collect", "physical", "--new-release", "--another-copy"},
		{"--dir", dir, "--collect", "physical", "--confirm-year-mismatch", "--mismatch-reason", "x"},
		{"--dir", dir, "--collect", "physical", "--mismatch-reason", "x"},
		{"--dir", dir, "--collect", "physical", "--choose-release", "r1", "--confirm-year-mismatch"},
		{"--dir", dir, "--collect", "physical", "--choose-release", "r1", "--confirm-year-mismatch", "--mismatch-reason", "   "},
		{"--dir", dir, "--collect", "physical", "--acquired-on", "2026-2-3"},
		{"--dir", dir, "--collect", "physical", "--acquired-on", "2026-13-01"},
		{"--dir", dir, "--collect", "physical", "--acquired-on", "2026-02-30"},
		{"--dir", dir, "--collect", "physical", "--acquired-on", "2026-12-20T00:00:00Z"},
		{"--dir", dir, "--collect", "physical", "--acquired-on", " 2026-12-20"},
		{"--dir", dir, "--collect", "physical", "--acquired-on", "２０２６-１２-２０"},
		{"--dir", dir, "--acquired-on", "2026-12-20"},
		{"--dir", dir, "--another-copy"},
		{"--dir", dir, "--collect", "physical", "--bogus"},
		{"--dir", dir, "--collect", "physical", "extra"},
	}
	for _, args := range badCases {
		outPath := ""
		for i, a := range args {
			if a == "--out" && i+1 < len(args) {
				outPath = args[i+1]
			}
		}
		code, _, errOut := runPlan(t, args...)
		if code != ExitUsage {
			t.Fatalf("plan %v exit = %d, want 2 (stderr=%s)", args, code, errOut)
		}
		if outPath != "" {
			if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("usage error wrote --out file %s", outPath)
			}
		}
	}

	// Valid leap-day acquired-on and --json output with claim fields.
	outPath := filepath.Join(t.TempDir(), "p.json")
	code, out, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical",
		"--choose-release", "r1", "--acquired-on", "2024-02-29", "--json", "--out", outPath)
	if code != ExitOK {
		t.Fatalf("valid plan exit = %d stderr=%s", code, errOut)
	}
	var p core.Proposal
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("--json output not parseable: %v\n%s", err, out)
	}
	if p.SchemaVersion != core.ProposalSchemaVersionV2 || p.CollectionClaim == nil {
		t.Fatalf("json proposal missing v2 claim: %s", out)
	}
	if p.CollectionClaim.AcquiredOn != "2024-02-29" {
		t.Fatalf("acquired_on = %q", p.CollectionClaim.AcquiredOn)
	}
}

// runWithIOForTest mirrors cmd/musiclib dispatch for -h checks.
func runWithIOForTest(args []string, stdout, stderr *bytes.Buffer) int {
	switch args[0] {
	case "plan":
		return RunPlan(args[1:], stdout, stderr)
	case "apply":
		return RunApply(args[1:], stdout, stderr)
	}
	return 2
}

// ---------------------------------------------------------------------------
// T-C01 / T-C24 / T-CX-04 / T-CX-22 / T-CX-27: first physical claim
// ---------------------------------------------------------------------------

func TestClaimFirstPhysicalExistingConfirmedWritesOneItemAuditIdempotency(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	root := filepath.Join(t.TempDir(), "archive")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	albumBefore := snapshotDir(t, dir)
	rootBefore := snapshotDir(t, root)
	dbBefore := readDBBytes(t, dbPath)

	code, out, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", root,
		"--collect", "physical", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("plan exit=%d stderr=%s", code, errOut)
	}
	if p.SchemaVersion != core.ProposalSchemaVersionV2 || p.CollectionClaim == nil {
		t.Fatalf("proposal schema/claim = %s / %+v", p.SchemaVersion, p.CollectionClaim)
	}
	c := p.CollectionClaim
	if c.Kind != "physical" || c.Intent != "initial" || c.ExistingCountAtPlan != 0 || c.ClaimOrdinal != 1 ||
		c.ReleaseResolution != "existing_confirmed" || c.DuplicateConfirmation || c.YearMismatchOverridden {
		t.Fatalf("unexpected claim: %+v", c)
	}
	if !regexp.MustCompile(`^clm_[0-9a-f]{16}$`).MatchString(c.ClaimID) {
		t.Fatalf("claim_id = %q", c.ClaimID)
	}
	if p.DBPath != dbPath {
		t.Fatalf("db_path = %q, want %q", p.DBPath, dbPath)
	}
	for _, want := range []string{
		"将写入收藏账本（R-003b，非零写入）",
		"将写入：collection_items 1 行；collection_claim_decisions 1 行；必要 artists/releases/release_artists；idempotency_keys 1 行；不复制文件、不改标签、不改源文件",
		"本次提案 claim_id=" + c.ClaimID,
		"该 Release 现有同类收藏 0 件；本次为首次（将新增第 1 件）",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan summary missing %q:\n%s", want, out)
		}
	}
	if !bytes.Equal(dbBefore, readDBBytes(t, dbPath)) {
		t.Fatal("plan --collect changed catalog database bytes")
	}
	if !equalSnapshots(albumBefore, snapshotDir(t, dir)) || !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("plan changed source or archive directory")
	}

	// dry-run: zero writes.
	code, out, errOut = runApply(t, "--plan", planPath)
	if code != ExitOK {
		t.Fatalf("dry-run exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("dry-run output missing zero-write notice:\n%s", out)
	}
	if !bytes.Equal(dbBefore, readDBBytes(t, dbPath)) {
		t.Fatal("dry-run wrote database")
	}

	// approve writes exactly 1 item / 1 audit / 1 idempotency.
	code, out, errOut = approveClaim(t, planPath, p.RequestHash)
	if code != ExitOK {
		t.Fatalf("approve exit=%d stderr=%s", code, errOut)
	}
	for _, want := range []string{"审批通过（R-003b）", "CollectionItem", "审计记录", "未复制文件、未改标签"} {
		if !strings.Contains(out, want) {
			t.Fatalf("approve output missing %q:\n%s", want, out)
		}
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("collection_items = %d, want 1", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 1 {
		t.Fatalf("audit rows = %d, want 1", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency rows = %d, want 1", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE release_id='r1' AND kind='physical' AND version=1 AND acquisition_channel IS NULL AND acquired_on IS NULL AND notes IS NULL AND price_cents IS NULL AND currency IS NULL AND condition IS NULL AND shelf_location IS NULL`); got != 1 {
		t.Fatalf("item fields mismatch: %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM releases WHERE id='r1' AND status='confirmed'`); got != 1 {
		t.Fatal("existing release status changed")
	}
	if got := queryClaimString(t, dbPath, `SELECT scope || '|' || key || '|' || request_hash FROM idempotency_keys`); got != "r003b.claim|"+c.ClaimID+"|"+p.RequestHash {
		t.Fatalf("idempotency key = %q", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT decided_by || '|' || claim_kind || '|' || claim_intent || '|' || release_resolution || '|' || edition_evidence_level || '|' || collection_item_id || '|' || release_id FROM collection_claim_decisions`); !strings.HasPrefix(got, "owner-cli|physical|initial|existing_confirmed|human_selected_candidate|") {
		t.Fatalf("audit columns = %q", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT CASE WHEN year_mismatch_overridden=0 AND mismatch_reason IS NULL THEN 'ok' ELSE 'bad' END FROM collection_claim_decisions`); got != "ok" {
		t.Fatalf("year override columns = %q", got)
	}
	ev := queryClaimString(t, dbPath, `SELECT evidence_json FROM collection_claim_decisions`)
	var evObj map[string]any
	if err := json.Unmarshal([]byte(ev), &evObj); err != nil {
		t.Fatalf("evidence_json invalid: %v", err)
	}
	if evObj["schema"] != "evidence/v1" || evObj["selection_mode"] != "human_selected_confirmed" || evObj["edition_evidence_level"] != "human_selected_candidate" {
		t.Fatalf("evidence mapping mismatch: %s", ev)
	}
	if strings.Contains(ev, "/home") || strings.Contains(ev, dir) || strings.Contains(ev, root) {
		t.Fatalf("evidence contains raw path: %s", ev)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('digital_copies','file_sets','storage_locations','files')`); got != 0 {
		t.Fatalf("unexpected file/copy tables: %d", got)
	}
	// Exact DB row delta: only item/audit/idempotency +1; directory rows untouched.
	for _, tbl := range []string{"schema_migrations", "artists", "artist_aliases", "releases", "release_artists", "external_identities", "display_preferences", "display_preference_history", "identity_decisions", "source_metadata"} {
		want := 0
		if tbl == "schema_migrations" {
			want = 2
		}
		if tbl == "artists" || tbl == "releases" || tbl == "release_artists" {
			want = 1
		}
		if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM `+tbl); got != want {
			t.Fatalf("%s rows = %d, want %d", tbl, got, want)
		}
	}
	if !equalSnapshots(albumBefore, snapshotDir(t, dir)) || !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("claim apply changed source or archive directory")
	}
	if got := claimForeignKeyCheckRows(t, dbPath); got != 0 {
		t.Fatalf("foreign_key_check rows = %d", got)
	}
	if got := queryClaimString(t, dbPath, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity_check = %q", got)
	}
}

// ---------------------------------------------------------------------------
// T-C02 / T-C26: digital coexistence and independent kind counters
// ---------------------------------------------------------------------------

func TestClaimFirstDigitalCoexistsWithPhysical(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, out, errOut, p1, plan1 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	if errOut != "" && !strings.Contains(out, "MusicLib 提案") {
		t.Fatalf("plan1: %s", errOut)
	}
	if code, _, errOut := approveClaim(t, plan1, p1.RequestHash); code != ExitOK {
		t.Fatalf("approve physical exit=%d %s", code, errOut)
	}

	code, out, errOut, p2, plan2 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("digital plan exit=%d stderr=%s", code, errOut)
	}
	if p2.CollectionClaim.Kind != "digital" || p2.CollectionClaim.ExistingCountAtPlan != 0 || p2.CollectionClaim.Intent != "initial" {
		t.Fatalf("digital claim = %+v", p2.CollectionClaim)
	}
	for _, want := range []string{"仅登记独立拥有事实（kind=digital），不等于数字副本或备份；不复制文件、不建 DigitalCopy/FileSet", "kind=digital", "collection_items 1 行；collection_claim_decisions 1 行"} {
		if !strings.Contains(out, want) {
			t.Fatalf("digital summary missing %q:\n%s", want, out)
		}
	}
	if code, _, errOut := approveClaim(t, plan2, p2.RequestHash); code != ExitOK {
		t.Fatalf("approve digital exit=%d %s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE kind='physical'`); got != 1 {
		t.Fatalf("physical %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE kind='digital'`); got != 1 {
		t.Fatalf("digital %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(DISTINCT release_id) FROM collection_items`); got != 1 {
		t.Fatalf("distinct releases %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE release_id='r1'`); got != 2 {
		t.Fatalf("r1 items %d", got)
	}
}

func TestClaimPhysicalDigitalCountersIndependentAndAnotherCopyScopeKind(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})

	// physical k=0 succeeds; --another-copy at k=0 fails.
	if code, _, _, p, plan := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1"); code != ExitOK {
		t.Fatalf("physical first plan failed")
	} else if code, _, errOut := approveClaim(t, plan, p.RequestHash); code != ExitOK {
		t.Fatalf("physical approve failed: %s", errOut)
	}
	if code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1", "--out", filepath.Join(t.TempDir(), "x.json")); code != ExitUsage {
		t.Fatalf("physical without another-copy when k=1 exit=%d, want 2 (%s)", code, errOut)
	}
	// digital k=0 still succeeds without --another-copy despite physical=1.
	code, _, _, pD1, planD1 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("digital first plan exit=%d", code)
	}
	if pD1.CollectionClaim.ExistingCountAtPlan != 0 || pD1.CollectionClaim.Kind != "digital" {
		t.Fatalf("digital claim = %+v", pD1.CollectionClaim)
	}
	if code, _, errOut := approveClaim(t, planD1, pD1.RequestHash); code != ExitOK {
		t.Fatalf("digital approve: %s", errOut)
	}
	// digital k=1 with --another-copy succeeds (ordinal 2); physical still blocked without flag.
	code, out, _, pD2, planD2 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--another-copy", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("digital second plan exit=%d stderr=%s", code, out)
	}
	if pD2.CollectionClaim.Intent != "additional" || pD2.CollectionClaim.ExistingCountAtPlan != 1 || pD2.CollectionClaim.ClaimOrdinal != 2 {
		t.Fatalf("digital second claim = %+v", pD2.CollectionClaim)
	}
	if code, _, errOut := approveClaim(t, planD2, pD2.RequestHash); code != ExitOK {
		t.Fatalf("digital second approve: %s", errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE kind='digital'`); got != 2 {
		t.Fatalf("digital items = %d, want 2", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE kind='physical'`); got != 1 {
		t.Fatalf("physical items = %d, want 1", got)
	}
	if code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1"); code != ExitUsage || !strings.Contains(errOut, "已有 1 件") {
		t.Fatalf("physical without another-copy exit=%d stderr=%s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions WHERE claim_kind='digital' AND existing_count=1 AND claim_ordinal=2`); got != 1 {
		t.Fatalf("digital ordinal2 audit = %d", got)
	}
}

// ---------------------------------------------------------------------------
// T-C03 / T-CX-10: replay returns original IDs, even after catalog drift
// ---------------------------------------------------------------------------

func TestClaimReplaySameProposalReturnsOriginalIDsNoNewRows(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	code, out1, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitOK {
		t.Fatalf("first approve exit=%d %s", code, errOut)
	}
	itemID := queryClaimString(t, dbPath, `SELECT id FROM collection_items`)
	auditID := queryClaimString(t, dbPath, `SELECT id FROM collection_claim_decisions`)
	auditBefore := queryClaimString(t, dbPath, `SELECT decided_at || '|' || created_at || '|' || evidence_json FROM collection_claim_decisions`)
	if !strings.Contains(out1, itemID) || !strings.Contains(out1, auditID) {
		t.Fatalf("first output missing ids:\n%s", out1)
	}

	// Plan a NEW proposal before the drift: after the drift it must fail
	// closed (no idempotency hit, catalog snapshot mismatch), while replay of
	// the successful proposal still returns the original result.
	withStubProber(t)
	code, _, _, pNew, planNew := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("new plan exit=%d", code)
	}

	// Simulate restart + catalog drift: mutate the release title.
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open for drift: %v", err)
	}
	if _, err := db.Exec(`UPDATE releases SET title = '标题已变' WHERE id = 'r1'`); err != nil {
		t.Fatalf("drift release: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close drift db: %v", err)
	}

	code, out2, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitOK {
		t.Fatalf("replay exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out2, "Replayed") || !strings.Contains(out2, itemID) || !strings.Contains(out2, auditID) {
		t.Fatalf("replay output missing original ids:\n%s", out2)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("items after replay = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 1 {
		t.Fatalf("audit after replay = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency after replay = %d", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT id FROM collection_claim_decisions`); got != auditID {
		t.Fatalf("audit id changed: %s", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT decided_at || '|' || created_at || '|' || evidence_json FROM collection_claim_decisions`); got != auditBefore {
		t.Fatal("replay changed existing audit row")
	}

	// A NEW proposal (new claim_id) under the drifted catalog must fail closed.
	code, _, errOut = approveClaim(t, planNew, pNew.RequestHash)
	if code != ExitValidation || !strings.Contains(errOut, "重新 plan") {
		t.Fatalf("drifted new apply exit=%d stderr=%s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("drifted apply wrote item, count=%d", got)
	}
}

// ---------------------------------------------------------------------------
// T-C04: same claim key, different request hash -> conflict, zero writes
// ---------------------------------------------------------------------------

func TestClaimIdempotencyConflictSameKeyDifferentHashZeroWrites(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	if code, _, errOut := approveClaim(t, planPath, p.RequestHash); code != ExitOK {
		t.Fatalf("first approve: %d %s", code, errOut)
	}
	// Craft proposal B with the same claim_id but different notes and a
	// self-consistent recomputed hash.
	p2 := p
	claim2 := *p.CollectionClaim
	claim2.Notes = "different request"
	p2.CollectionClaim = &claim2
	h2, err := core.ComputeRequestHash(p2)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	p2.RequestHash = h2
	p2.ProposalID = "prp_" + h2[:16]
	if err := core.VerifyProposalHash(p2); err != nil {
		t.Fatalf("crafted proposal invalid: %v", err)
	}
	data, _ := json.MarshalIndent(p2, "", "  ")
	planB := filepath.Join(t.TempDir(), "proposal-b.json")
	if err := os.WriteFile(planB, append(data, '\n'), 0o644); err != nil {
		t.Fatalf("write B: %v", err)
	}
	code, _, errOut := approveClaim(t, planB, p2.RequestHash)
	if code != ExitValidation || !strings.Contains(errOut, "幂等键冲突") {
		t.Fatalf("conflict apply exit=%d stderr=%s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("items after conflict = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 1 {
		t.Fatalf("audit after conflict = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency after conflict = %d", got)
	}
}

// ---------------------------------------------------------------------------
// T-C05: reject / cancel / dry-run zero writes
// ---------------------------------------------------------------------------

func TestClaimRejectCancelDryRunZeroWrites(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	before := readDBBytes(t, dbPath)

	if code, out, errOut := runApply(t, "--plan", planPath); code != ExitOK || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("dry-run exit=%d out=%s err=%s", code, out, errOut)
	}
	if code, out, _ := runApply(t, "--plan", planPath, "--reject"); code != ExitOK || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("reject exit=%d out=%s", code, out)
	}
	if code, out, _ := runApply(t, "--plan", planPath, "--cancel"); code != ExitOK || !strings.Contains(out, "未写入任何内容") {
		t.Fatalf("cancel exit=%d out=%s", code, out)
	}
	if code, _, errOut := runApply(t, "--plan", planPath, "--approve"); code != ExitNeedsReview {
		t.Fatalf("approve without hash exit=%d stderr=%s", code, errOut)
	}
	if got := readDBBytes(t, dbPath); !bytes.Equal(before, got) {
		t.Fatal("reject/cancel/dry-run changed database bytes")
	}
	_ = p
}

// ---------------------------------------------------------------------------
// T-C06: tampered claim proposal -> exit 4, zero writes
// ---------------------------------------------------------------------------

func TestClaimTamperedProposalClaimFieldsExit4ZeroWrites(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	before := readDBBytes(t, dbPath)
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	mutators := map[string]func(map[string]any){
		"claim_id": func(m map[string]any) { m["collection_claim"].(map[string]any)["claim_id"] = "clm_0000000000000000" },
		"kind":     func(m map[string]any) { m["collection_claim"].(map[string]any)["kind"] = "digital" },
		"intent":   func(m map[string]any) { m["collection_claim"].(map[string]any)["intent"] = "additional" },
		"count":    func(m map[string]any) { m["collection_claim"].(map[string]any)["existing_count_at_plan"] = float64(1) },
		"ordinal":  func(m map[string]any) { m["collection_claim"].(map[string]any)["claim_ordinal"] = float64(2) },
		"resolution": func(m map[string]any) {
			m["collection_claim"].(map[string]any)["release_resolution"] = "existing_pending"
		},
		"duplicate":              func(m map[string]any) { m["collection_claim"].(map[string]any)["duplicate_confirmation"] = true },
		"override":               func(m map[string]any) { m["collection_claim"].(map[string]any)["year_mismatch_overridden"] = true },
		"reason":                 func(m map[string]any) { m["collection_claim"].(map[string]any)["mismatch_reason"] = "x" },
		"channel":                func(m map[string]any) { m["collection_claim"].(map[string]any)["acquisition_channel"] = "web" },
		"acquired_on":            func(m map[string]any) { m["collection_claim"].(map[string]any)["acquired_on"] = "2026-01-01" },
		"notes":                  func(m map[string]any) { m["collection_claim"].(map[string]any)["notes"] = "tamper" },
		"request_hash":           func(m map[string]any) { m["request_hash"] = strings.Repeat("0", 64) },
		"proposal_id":            func(m map[string]any) { m["proposal_id"] = "prp_0000000000000000" },
		"top-level archive_root": func(m map[string]any) { m["archive_root"] = "/tmp/other" },
	}
	for i := 0; i < 60; i++ {
		key := fmt.Sprintf("mut_%d", i)
		if _, ok := mutators[key]; !ok {
			break
		}
		mutators[key] = func(m map[string]any) {}
	}
	for name, mutate := range mutators {
		t.Run(name, func(t *testing.T) {
			if name == "mut_0" {
				return
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			mutate(m)
			data, _ := json.MarshalIndent(m, "", "  ")
			pth := filepath.Join(t.TempDir(), "tampered.json")
			if err := os.WriteFile(pth, append(data, '\n'), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			code, _, errOut := approveClaim(t, pth, p.RequestHash)
			if code != ExitValidation {
				t.Fatalf("tampered %s exit=%d stderr=%s", name, code, errOut)
			}
			if !bytes.Equal(before, readDBBytes(t, dbPath)) {
				t.Fatalf("tampered %s wrote database", name)
			}
		})
	}

	// Unknown field inside collection_claim and trailing JSON are rejected.
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	m["collection_claim"].(map[string]any)["sneaky"] = "x"
	data, _ := json.MarshalIndent(m, "", "  ")
	pth := filepath.Join(t.TempDir(), "unknown.json")
	_ = os.WriteFile(pth, append(data, '\n'), 0o644)
	if code, _, _ := approveClaim(t, pth, p.RequestHash); code != ExitValidation {
		t.Fatalf("unknown claim field exit=%d", code)
	}
	pth2 := filepath.Join(t.TempDir(), "trailing.json")
	_ = os.WriteFile(pth2, append(append([]byte{}, raw...), "\n{}\n"...), 0o644)
	if code, _, _ := approveClaim(t, pth2, p.RequestHash); code != ExitValidation {
		t.Fatalf("trailing JSON exit=%d", code)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("invalid proposals wrote database")
	}
}

// ---------------------------------------------------------------------------
// T-C09 / T-C10: another-copy plan rules
// ---------------------------------------------------------------------------

func TestClaimPlanExistingCountWithoutAnotherCopyExit2(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026, Items: []string{"physical", "physical"}})
	outPath := filepath.Join(t.TempDir(), "should-not-exist.json")
	code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1", "--out", outPath)
	if code != ExitUsage {
		t.Fatalf("exit=%d want 2 stderr=%s", code, errOut)
	}
	for _, want := range []string{"已有 2 件", "--another-copy"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr missing %q: %s", want, errOut)
		}
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed plan wrote --out")
	}
	// Different kind is not blocked by physical k=2.
	code, _, _, p, _ := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--choose-release", "r1")
	if code != ExitOK || p.CollectionClaim.ExistingCountAtPlan != 0 {
		t.Fatalf("digital plan exit=%d claim=%+v", code, p.CollectionClaim)
	}
}

func TestClaimPlanAnotherCopyWhenCountZeroExit2(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	outPath := filepath.Join(t.TempDir(), "should-not-exist.json")
	code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--another-copy", "--choose-release", "r1", "--out", outPath)
	if code != ExitUsage || !strings.Contains(errOut, "不需要 --another-copy") {
		t.Fatalf("exit=%d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed plan wrote --out")
	}
}

// ---------------------------------------------------------------------------
// T-C08 / T-C14: second and third copies
// ---------------------------------------------------------------------------

func TestClaimAnotherCopySecondAndThirdAuditOrdinals(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})

	_, _, _, p1, plan1 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	if code, _, errOut := approveClaim(t, plan1, p1.RequestHash); code != ExitOK {
		t.Fatalf("first approve: %d %s", code, errOut)
	}
	code, out2, errOut, p2, plan2 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--another-copy", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("second plan exit=%d stderr=%s", code, errOut)
	}
	if p2.CollectionClaim.ClaimID == p1.CollectionClaim.ClaimID || p2.RequestHash == p1.RequestHash {
		t.Fatal("second copy reused claim_id/request_hash")
	}
	if p2.CollectionClaim.Intent != "additional" || p2.CollectionClaim.ExistingCountAtPlan != 1 || p2.CollectionClaim.ClaimOrdinal != 2 || !p2.CollectionClaim.DuplicateConfirmation {
		t.Fatalf("second claim = %+v", p2.CollectionClaim)
	}
	for _, want := range []string{"已有 1 件同类收藏", "有意再次取得（将新增第 2 件）", "需要重新人工批准"} {
		if !strings.Contains(out2, want) {
			t.Fatalf("second summary missing %q:\n%s", want, out2)
		}
	}
	if code, _, errOut := approveClaim(t, plan2, p2.RequestHash); code != ExitOK {
		t.Fatalf("second approve: %d %s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE release_id='r1' AND kind='physical'`); got != 2 {
		t.Fatalf("physical items = %d, want 2", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions WHERE claim_intent='additional' AND existing_count=1 AND claim_ordinal=2`); got != 1 {
		t.Fatalf("ordinal 2 audit = %d", got)
	}

	// Third copy: k=2 -> ordinal 3; second proposal replay still returns its own result.
	code, out3, errOut, p3, plan3 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--another-copy", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("third plan exit=%d stderr=%s", code, errOut)
	}
	if p3.CollectionClaim.ExistingCountAtPlan != 2 || p3.CollectionClaim.ClaimOrdinal != 3 {
		t.Fatalf("third claim = %+v", p3.CollectionClaim)
	}
	if !strings.Contains(out3, "将新增第 3 件") {
		t.Fatalf("third summary:\n%s", out3)
	}
	if code, _, errOut := approveClaim(t, plan3, p3.RequestHash); code != ExitOK {
		t.Fatalf("third approve: %d %s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions WHERE claim_ordinal=3 AND existing_count=2`); got != 1 {
		t.Fatalf("ordinal 3 audit = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(DISTINCT collection_item_id) FROM collection_claim_decisions`); got != 3 {
		t.Fatalf("distinct audit items = %d, want 3", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(DISTINCT claim_id) FROM collection_claim_decisions`); got != 3 {
		t.Fatalf("distinct claim ids = %d, want 3", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(DISTINCT proposal_id) FROM collection_claim_decisions`); got != 3 {
		t.Fatalf("distinct proposal ids = %d, want 3", got)
	}
	item2 := queryClaimString(t, dbPath, `SELECT collection_item_id FROM collection_claim_decisions WHERE claim_ordinal=2`)
	code, outReplay, errOut := approveClaim(t, plan2, p2.RequestHash)
	if code != ExitOK || !strings.Contains(outReplay, "Replayed") || !strings.Contains(outReplay, item2) {
		t.Fatalf("second replay: exit=%d out=%s err=%s", code, outReplay, errOut)
	}
}

// ---------------------------------------------------------------------------
// T-C07 / T-C11: stale count fail closed
// ---------------------------------------------------------------------------

func TestClaimStaleInitialCountApplyExit4ZeroWrites(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")

	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES ('other', 'r1', 'physical', 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert competing item: %v", err)
	}
	db.Close()

	code, _, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitValidation {
		t.Fatalf("stale initial exit=%d stderr=%s", code, errOut)
	}
	for _, want := range []string{"目录状态已变化", "重新 plan", "--another-copy"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stale stderr missing %q: %s", want, errOut)
		}
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("items = %d, want 1 (only competing row)", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 0 {
		t.Fatalf("audit = %d, want 0", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 0 {
		t.Fatalf("idempotency = %d, want 0", got)
	}
}

func TestClaimStaleSecondCopyApplyExit4ZeroWrites(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026, Items: []string{"physical"}})
	_, _, _, p2, plan2 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--another-copy", "--choose-release", "r1")
	// Another proposal based on k=1 succeeds first (k becomes 2).
	_, _, _, pB, planB := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--another-copy", "--choose-release", "r1")
	if code, _, errOut := approveClaim(t, planB, pB.RequestHash); code != ExitOK {
		t.Fatalf("competing approve failed: %s", errOut)
	}
	code, _, errOut := approveClaim(t, plan2, p2.RequestHash)
	if code != ExitValidation {
		t.Fatalf("stale second exit=%d stderr=%s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 2 {
		t.Fatalf("items = %d, want 2", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 1 {
		t.Fatalf("audit = %d, want 1", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys WHERE key = ?`, p2.CollectionClaim.ClaimID); got != 0 {
		t.Fatalf("stale proposal left idempotency row")
	}
}

// ---------------------------------------------------------------------------
// T-C18 / T-C19: pending selection only with --collect
// ---------------------------------------------------------------------------

func TestClaimChooseExistingPendingKeepsPendingAuditEvidence(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "rP", Title: "测试专辑", Year: 2026, Status: "pending_confirmation"})

	// Without --collect: R-003a keeps rejecting pending candidates (exit 2).
	code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--choose-release", "rP", "--out", filepath.Join(t.TempDir(), "no.json"))
	if code != ExitUsage || !strings.Contains(errOut, "pending_confirmation") {
		t.Fatalf("v1 pending choose exit=%d stderr=%s", code, errOut)
	}

	code, out, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "rP")
	if code != ExitOK {
		t.Fatalf("pending claim plan exit=%d stderr=%s", code, errOut)
	}
	if p.CollectionClaim.ReleaseResolution != "existing_pending" {
		t.Fatalf("resolution = %q", p.CollectionClaim.ReleaseResolution)
	}
	for _, want := range []string{"待确认版次，仅登记拥有事实，不视为已确认版次", "待确认（pending_confirmation）", "来源：existing_pending"} {
		if !strings.Contains(out, want) {
			t.Fatalf("pending summary missing %q:\n%s", want, out)
		}
	}
	if code, _, errOut := approveClaim(t, planPath, p.RequestHash); code != ExitOK {
		t.Fatalf("pending approve exit=%d stderr=%s", code, errOut)
	}
	if got := queryClaimString(t, dbPath, `SELECT status FROM releases WHERE id='rP'`); got != "pending_confirmation" {
		t.Fatalf("release status changed to %q", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE release_id='rP' AND kind='physical'`); got != 1 {
		t.Fatalf("pending item count = %d", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT release_resolution || '|' || edition_evidence_level FROM collection_claim_decisions`); got != "existing_pending|human_selected_pending" {
		t.Fatalf("audit pending evidence = %q", got)
	}
	ev := queryClaimString(t, dbPath, `SELECT evidence_json FROM collection_claim_decisions`)
	if !strings.Contains(ev, `"selection_mode":"human_selected_pending"`) || !strings.Contains(ev, `"status":"pending_confirmation"`) {
		t.Fatalf("evidence missing pending markers: %s", ev)
	}
}

// ---------------------------------------------------------------------------
// T-C21 / T-CX-26: year mismatch flags and evidence conflicts
// ---------------------------------------------------------------------------

func TestClaimYearMismatchRequiresFlagAndReasonThenAuditsOverride(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r2020", Title: "测试专辑", Year: 2020})

	// Missing both flags -> exit 2.
	code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r2020", "--out", filepath.Join(t.TempDir(), "x.json"))
	if code != ExitUsage {
		t.Fatalf("mismatch without flags exit=%d stderr=%s", code, errOut)
	}
	// confirm without reason / blank reason / reason without confirm -> exit 2.
	bad := [][]string{
		{"--collect", "physical", "--choose-release", "r2020", "--confirm-year-mismatch"},
		{"--collect", "physical", "--choose-release", "r2020", "--confirm-year-mismatch", "--mismatch-reason", "  "},
		{"--collect", "physical", "--choose-release", "r2020", "--mismatch-reason", "x"},
	}
	for _, extra := range bad {
		args := append([]string{"--dir", dir, "--db", dbPath}, extra...)
		if code, _, errOut := runPlan(t, args...); code != ExitUsage {
			t.Fatalf("bad year flags %v exit=%d stderr=%s", extra, code, errOut)
		}
	}

	code, out, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r2020",
		"--confirm-year-mismatch", "--mismatch-reason", "本地重发行年与首版不同")
	if code != ExitOK {
		t.Fatalf("valid override plan exit=%d stderr=%s", code, errOut)
	}
	if !p.CollectionClaim.YearMismatchOverridden || p.CollectionClaim.MismatchReason != "本地重发行年与首版不同" {
		t.Fatalf("claim override = %+v", p.CollectionClaim)
	}
	for _, want := range []string{"年份不一致", "本地重发行年与首版不同"} {
		if !strings.Contains(out, want) {
			t.Fatalf("summary missing %q:\n%s", want, out)
		}
	}
	if code, _, errOut := approveClaim(t, planPath, p.RequestHash); code != ExitOK {
		t.Fatalf("override approve exit=%d stderr=%s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions WHERE year_mismatch_overridden=1 AND mismatch_reason='本地重发行年与首版不同'`); got != 1 {
		t.Fatalf("override audit = %d", got)
	}
	ev := queryClaimString(t, dbPath, `SELECT evidence_json FROM collection_claim_decisions`)
	for _, want := range []string{`"overridden":true`, `"local_year":2026`, `"release_year":2020`, `"reason":"本地重发行年与首版不同"`} {
		if !strings.Contains(ev, want) {
			t.Fatalf("evidence missing %q: %s", want, ev)
		}
	}
}

func TestClaimYearMismatchExitCodeMatrixAndApplyEvidenceConflict(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲",
		claimReleaseSpec{ID: "r2020", Title: "测试专辑", Year: 2020},
		claimReleaseSpec{ID: "r2026", Title: "测试专辑", Year: 2026})

	// Year-consistent candidate with confirm-year-mismatch flags -> exit 2.
	code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r2026",
		"--confirm-year-mismatch", "--mismatch-reason", "x", "--out", filepath.Join(t.TempDir(), "x.json"))
	if code != ExitUsage {
		t.Fatalf("consistent + override flags exit=%d stderr=%s", code, errOut)
	}

	// Apply-stage conflict: take a valid mismatch proposal and flip the
	// override marker with a self-consistent recomputed hash.
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r2020",
		"--confirm-year-mismatch", "--mismatch-reason", "理由")
	pBad := p
	cBad := *p.CollectionClaim
	cBad.YearMismatchOverridden = false
	cBad.MismatchReason = ""
	pBad.CollectionClaim = &cBad
	h, _ := core.ComputeRequestHash(pBad)
	pBad.RequestHash = h
	pBad.ProposalID = "prp_" + h[:16]
	data, _ := json.MarshalIndent(pBad, "", "  ")
	badPath := filepath.Join(t.TempDir(), "bad-override.json")
	_ = os.WriteFile(badPath, append(data, '\n'), 0o644)
	before := readDBBytes(t, dbPath)
	code, _, errOut = approveClaim(t, badPath, pBad.RequestHash)
	if code != ExitValidation {
		t.Fatalf("override inconsistency exit=%d stderr=%s", code, errOut)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("override conflict wrote database")
	}
	_ = planPath
}

// ---------------------------------------------------------------------------
// T-C20 / T-CX-28: new pending release never merges
// ---------------------------------------------------------------------------

func TestClaimNewReleaseCreatesPendingNeverMergesAndShowsIgnoredCandidates(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲",
		claimReleaseSpec{ID: "rC", Title: "测试专辑", Year: 2026, Status: "confirmed"},
		claimReleaseSpec{ID: "rP", Title: "测试专辑", Year: 2026, Status: "pending_confirmation"})
	beforeConfirmed := queryClaimString(t, dbPath, `SELECT title || '|' || release_year || '|' || status FROM releases WHERE id='rC'`)
	beforePending := queryClaimString(t, dbPath, `SELECT title || '|' || release_year || '|' || status FROM releases WHERE id='rP'`)

	code, out, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--new-release")
	if code != ExitOK {
		t.Fatalf("new-release plan exit=%d stderr=%s", code, errOut)
	}
	if p.CollectionClaim.ReleaseResolution != "new_pending" || p.CollectionClaim.ExistingCountAtPlan != 0 ||
		p.CollectionClaim.Intent != "initial" || p.CollectionClaim.ClaimOrdinal != 1 {
		t.Fatalf("new_pending claim = %+v", p.CollectionClaim)
	}
	for _, want := range []string{
		"将新建 pending_confirmation Release，不合并到既有候选",
		"可能存在同名待确认记录（不自动去重）",
		"待确认版次，仅登记拥有事实，不视为已确认版次",
		"rC", "rP",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("new-release summary missing %q:\n%s", want, out)
		}
	}
	if code, _, errOut := approveClaim(t, planPath, p.RequestHash); code != ExitOK {
		t.Fatalf("new-release approve exit=%d stderr=%s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM releases`); got != 3 {
		t.Fatalf("releases = %d, want 3", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE release_id NOT IN ('rC','rP')`); got != 1 {
		t.Fatalf("item not linked to new release: %d", got)
	}
	newRelID := queryClaimString(t, dbPath, `SELECT release_id FROM collection_items`)
	if newRelID == "rC" || newRelID == "rP" {
		t.Fatalf("item merged into existing release %s", newRelID)
	}
	if got := queryClaimString(t, dbPath, `SELECT status || '|' || year_precision || '|' || COALESCE(label,'NULL') || '|' || COALESCE(catalog_number,'NULL') || '|' || COALESCE(barcode,'NULL') || '|' || COALESCE(country,'NULL') || '|' || COALESCE(format,'NULL') FROM releases WHERE id=?`, newRelID); got != "pending_confirmation|unknown|NULL|NULL|NULL|NULL|NULL" {
		t.Fatalf("new release fields = %q", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT title FROM releases WHERE id=?`, newRelID); got != "测试专辑" {
		t.Fatalf("new release title = %q", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT notes FROM releases WHERE id=?`, newRelID); !strings.Contains(got, "new_pending") {
		t.Fatalf("new release notes = %q", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT title || '|' || release_year || '|' || status FROM releases WHERE id='rC'`); got != beforeConfirmed {
		t.Fatal("existing confirmed release changed")
	}
	if got := queryClaimString(t, dbPath, `SELECT title || '|' || release_year || '|' || status FROM releases WHERE id='rP'`); got != beforePending {
		t.Fatal("existing pending release changed")
	}
	ev := queryClaimString(t, dbPath, `SELECT evidence_json FROM collection_claim_decisions`)
	for _, want := range []string{`"selection_mode":"new_local"`, `"edition_evidence_level":"new_local_pending"`, `"id":"rC"`, `"id":"rP"`} {
		if !strings.Contains(ev, want) {
			t.Fatalf("new_pending evidence missing %q: %s", want, ev)
		}
	}
	// Replay does not create a second release.
	code, outReplay, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitOK || !strings.Contains(outReplay, "Replayed") {
		t.Fatalf("new_pending replay exit=%d out=%s err=%s", code, outReplay, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM releases`); got != 3 {
		t.Fatalf("releases after replay = %d, want 3", got)
	}
}

func TestClaimNewReleaseDefaultWhenNoCandidatesAndNewArtist(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	// Empty catalog (no artists/releases): local artist is a new candidate and
	// collect defaults to new_pending when no candidate exists.
	dbPath := seedClaimCatalog(t, "", "")
	code, out, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical")
	if code != ExitOK {
		t.Fatalf("default new plan exit=%d stderr=%s", code, errOut)
	}
	if p.CollectionClaim.ReleaseResolution != "new_pending" {
		t.Fatalf("default resolution = %q", p.CollectionClaim.ReleaseResolution)
	}
	if !strings.Contains(out, "将新建 pending_confirmation Release") {
		t.Fatalf("summary missing new pending note:\n%s", out)
	}
	if code, _, errOut := approveClaim(t, planPath, p.RequestHash); code != ExitOK {
		t.Fatalf("default new approve exit=%d stderr=%s", code, errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM artists`); got != 1 {
		t.Fatalf("artists = %d, want 1", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM releases WHERE status='pending_confirmation' AND year_precision='unknown'`); got != 1 {
		t.Fatalf("pending releases = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM release_artists WHERE credited_name='歌手甲'`); got != 1 {
		t.Fatalf("release_artists = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("items = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions WHERE release_resolution='new_pending' AND edition_evidence_level='new_local_pending'`); got != 1 {
		t.Fatalf("audit = %d", got)
	}
	if got := strings.Contains(queryClaimString(t, dbPath, `SELECT evidence_json FROM collection_claim_decisions`), `"ignored_candidates":[]`); !got {
		t.Fatalf("ignored_candidates should be []: %s", queryClaimString(t, dbPath, `SELECT evidence_json FROM collection_claim_decisions`))
	}
}

// ---------------------------------------------------------------------------
// T-C25 / T-CX-12: optional acquisition fields and sanitization
// ---------------------------------------------------------------------------

func TestClaimOptionalAcquisitionFieldsAndInvalidAcquiredOn(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})

	// Unset fields -> NULL, summary says 未填写.
	code, out, errOut, p1, plan1 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("plan unset exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "acquisition_channel=未填写") || !strings.Contains(out, "acquired_on=未填写") || !strings.Contains(out, "notes=未填写") {
		t.Fatalf("unset optional summary:\n%s", out)
	}
	if code, _, errOut := approveClaim(t, plan1, p1.RequestHash); code != ExitOK {
		t.Fatalf("approve unset: %s", errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE acquisition_channel IS NULL AND acquired_on IS NULL AND notes IS NULL AND price_cents IS NULL AND currency IS NULL AND condition IS NULL AND shelf_location IS NULL`); got != 1 {
		t.Fatalf("unset columns not NULL: %d", got)
	}

	// Provide fields (including newline/control chars in notes): stored raw,
	// cleaned in summary; extra columns remain NULL.
	code, out, errOut, p2, plan2 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--choose-release", "r1",
		"--acquisition-channel", "  bandcamp  ", "--acquired-on", "2026-12-20", "--notes", "Bandcamp\nFLAC\t'$(x)'\x1b")
	if code != ExitOK {
		t.Fatalf("plan optional exit=%d stderr=%s", code, errOut)
	}
	if p2.CollectionClaim.AcquisitionChannel != "bandcamp" || p2.CollectionClaim.AcquiredOn != "2026-12-20" {
		t.Fatalf("normalized claim = %+v", p2.CollectionClaim)
	}
	if !strings.Contains(p2.CollectionClaim.Notes, "\n") {
		t.Fatalf("notes raw newline lost: %q", p2.CollectionClaim.Notes)
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "Bandcamp\nFLAC") {
		t.Fatalf("summary not sanitized:\n%q", out)
	}
	if code, _, errOut := approveClaim(t, plan2, p2.RequestHash); code != ExitOK {
		t.Fatalf("approve optional: %s", errOut)
	}
	if got := queryClaimString(t, dbPath, `SELECT acquisition_channel || '|' || acquired_on FROM collection_items WHERE kind='digital'`); got != "bandcamp|2026-12-20" {
		t.Fatalf("digital optional cols = %q", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE kind='digital' AND notes LIKE 'Bandcamp'||char(10)||'FLAC'||char(9)||'%' AND price_cents IS NULL AND currency IS NULL AND condition IS NULL AND shelf_location IS NULL`); got != 1 {
		t.Fatalf("notes raw/extra cols check = %d", got)
	}
	if got := queryClaimString(t, dbPath, `SELECT notes FROM collection_claim_decisions WHERE claim_kind='digital'`); !strings.Contains(got, "\n") {
		t.Fatalf("audit notes not raw: %q", got)
	}

	// Whitespace-only optional fields become NULL.
	code, _, errOut, p3, plan3 := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--another-copy", "--choose-release", "r1",
		"--acquisition-channel", "   ", "--acquired-on", "  ", "--notes", "\t ")
	if code != ExitOK {
		t.Fatalf("plan blank optional exit=%d stderr=%s", code, errOut)
	}
	if p3.CollectionClaim.AcquisitionChannel != "" || p3.CollectionClaim.AcquiredOn != "" || p3.CollectionClaim.Notes != "" {
		t.Fatalf("blank optional not normalized: %+v", p3.CollectionClaim)
	}
	if code, _, errOut := approveClaim(t, plan3, p3.RequestHash); code != ExitOK {
		t.Fatalf("approve blank: %s", errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE kind='digital' AND id NOT IN (SELECT id FROM collection_items WHERE acquisition_channel='bandcamp') AND acquisition_channel IS NULL AND acquired_on IS NULL AND notes IS NULL`); got != 1 {
		t.Fatalf("blank optional not NULL: %d", got)
	}
}

// ---------------------------------------------------------------------------
// T-CX-24 / T-CX-25 / T-C30: archive-root decoupling + v1 regression
// ---------------------------------------------------------------------------

func TestClaimPlanCollectOptionalArchiveRoot(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	before := readDBBytes(t, dbPath)

	// Omitted --archive-root succeeds and does not compute archive preview.
	code, out, errOut, p, _ := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("omitted root exit=%d stderr=%s", code, errOut)
	}
	if p.ArchiveRoot != "" || !strings.Contains(out, "归档根目录: （未设置）") {
		t.Fatalf("unexpected archive root state: %q\n%s", p.ArchiveRoot, out)
	}
	if !strings.Contains(out, "未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）") {
		t.Fatalf("summary missing fixed archive-root note:\n%s", out)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("plan --collect without archive root wrote DB")
	}

	// Existing archive root: previews via ListArchiveEntries (no write).
	root := filepath.Join(t.TempDir(), "archive")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	rootBefore := snapshotDir(t, root)
	code, out, errOut, pRoot, _ := claimPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", root, "--collect", "physical", "--choose-release", "r1")
	if code != ExitOK || pRoot.ArchiveRoot != root {
		t.Fatalf("existing root plan exit=%d stderr=%s", code, errOut)
	}
	if !equalSnapshots(rootBefore, snapshotDir(t, root)) {
		t.Fatal("plan modified archive root")
	}

	// Missing archive root: warning only, not created, plan still succeeds.
	missingRoot := filepath.Join(t.TempDir(), "missing-archive")
	code, _, errOut, pMissing, _ := claimPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", missingRoot, "--collect", "physical", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("missing root plan exit=%d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(missingRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing archive root was created")
	}
	if !strings.Contains(errOut, "归档根目录不存在或不是目录") {
		t.Fatalf("missing root warning absent: %s", errOut)
	}
	if pMissing.ArchiveRoot != missingRoot {
		t.Fatalf("archive_root not retained: %q", pMissing.ArchiveRoot)
	}
}

func TestClaimApplyArchiveRootConditionalCheckAndV1Regression(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})

	// Claim with empty archive_root: applies without any archive root.
	code, out, errOut, _, _ := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("plan failed: %d %s", code, errOut)
	}
	if !strings.Contains(out, "未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）") {
		t.Fatalf("fixed notice absent:\n%s", out)
	}
	code, out, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("plan: %d %s", code, errOut)
	}
	code, approveOut, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitOK {
		t.Fatalf("empty-root approve exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(approveOut, "未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）") {
		t.Fatalf("apply summary missing fixed notice:\n%s", approveOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items WHERE kind='digital'`); got != 1 {
		t.Fatalf("digital item = %d", got)
	}

	// Empty archive_root but source SHA-256 changed -> exit 4 zero writes.
	_, _, _, pSrc, planSrc := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "digital", "--another-copy", "--choose-release", "r1")
	orig01, _ := os.ReadFile(filepath.Join(dir, "01.m4a"))
	if err := os.WriteFile(filepath.Join(dir, "01.m4a"), []byte("tampered-audio"), 0o644); err != nil {
		t.Fatalf("tamper source: %v", err)
	}
	before := readDBBytes(t, dbPath)
	code, _, errOut = approveClaim(t, planSrc, pSrc.RequestHash)
	if code != ExitValidation || !strings.Contains(errOut, "SHA-256 与提案不一致") {
		t.Fatalf("source changed exit=%d stderr=%s", code, errOut)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("source change apply wrote database")
	}
	_ = os.WriteFile(filepath.Join(dir, "01.m4a"), orig01, 0o644)

	// Non-empty archive_root missing -> exit 4 zero writes.
	missingRoot := filepath.Join(t.TempDir(), "missing-root")
	_, _, _, pMissing, planMissing := claimPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", missingRoot,
		"--collect", "digital", "--another-copy", "--choose-release", "r1")
	code, _, errOut = approveClaim(t, planMissing, pMissing.RequestHash)
	if code != ExitValidation || (!strings.Contains(errOut, "archive root") && !strings.Contains(errOut, "归档根")) {
		t.Fatalf("missing root apply exit=%d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(missingRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing archive root created during apply")
	}

	// Non-empty archive_root with an existing conflicting target -> exit 4.
	root := filepath.Join(t.TempDir(), "archive")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	_, _, _, pRoot, planRoot := claimPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", root,
		"--collect", "digital", "--another-copy", "--choose-release", "r1")
	// Create the first track's target path under the archive root.
	relTarget := pRoot.Tracks[0].TargetPath
	targetAbs := filepath.Join(root, filepath.FromSlash(relTarget))
	if err := os.MkdirAll(filepath.Dir(targetAbs), 0o755); err != nil {
		t.Fatalf("mkdir target dir: %v", err)
	}
	if err := os.WriteFile(targetAbs, []byte("occupied"), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}
	code, _, errOut = approveClaim(t, planRoot, pRoot.RequestHash)
	if code != ExitValidation || !strings.Contains(errOut, "归档目标已存在或路径前缀冲突") {
		t.Fatalf("target conflict apply exit=%d stderr=%s", code, errOut)
	}

	// R-003a v1 regression: same plan without --collect keeps v1 shape,
	// byte-for-byte R-003a summary, zero DB writes, and still requires
	// archive_root on apply.
	code, v1out, errOut, pV1, planV1 := claimPlan(t, "--dir", dir, "--db", dbPath)
	if code != ExitOK {
		t.Fatalf("v1 plan exit=%d stderr=%s", code, errOut)
	}
	if pV1.SchemaVersion != core.ProposalSchemaVersion || pV1.CollectionClaim != nil || pV1.DBPath != "" {
		t.Fatalf("v1 proposal shape changed: %s claim=%v db=%q", pV1.SchemaVersion, pV1.CollectionClaim, pV1.DBPath)
	}
	if strings.Contains(v1out, "R-003b") || strings.Contains(v1out, "collection_claim") || strings.Contains(v1out, "将写入收藏账本") {
		t.Fatalf("v1 summary leaked R-003b text:\n%s", v1out)
	}
	before = readDBBytes(t, dbPath)
	code, v1apply, errOut := runApply(t, "--plan", planV1)
	if code != ExitValidation {
		t.Fatalf("v1 empty archive_root apply exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(errOut, "提案未设置归档根目录（archive_root）") {
		t.Fatalf("v1 empty archive_root should still fail closed:\nOUT:\n%s\nERR:\n%s", v1apply, errOut)
	}
	if strings.Contains(v1apply, "R-003b") || strings.Contains(errOut, "R-003b") {
		t.Fatalf("v1 apply leaked R-003b text:\nOUT:\n%s\nERR:\n%s", v1apply, errOut)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("v1 apply wrote database")
	}
	// With archive root, v1 approve remains zero-write R-003a.
	_ = os.Remove(targetAbs)
	code, _, _, pV1Root, planV1Root := claimPlan(t, "--dir", dir, "--db", dbPath, "--archive-root", root)
	if code != ExitOK {
		t.Fatalf("v1 root plan exit=%d", code)
	}
	code, v1out2, errOut := approveClaim(t, planV1Root, pV1Root.RequestHash)
	if code != ExitOK || !strings.Contains(v1out2, "审批验证通过（R-003a）") || !strings.Contains(v1out2, "零写入") {
		t.Fatalf("v1 approve exit=%d out=%s err=%s", code, v1out2, errOut)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("v1 approve wrote database")
	}
}

// ---------------------------------------------------------------------------
// T-CX-18: failure paths, 001-only DB, missing/corrupt proposal
// ---------------------------------------------------------------------------

func TestClaimApplyFailurePathsZeroWrite(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")

	// Simulate a v1-only database (002 pending) by removing 002's objects and
	// schema_migrations row; claim apply must fail closed without migrating.
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, q := range []string{
		`DROP TRIGGER trg_collection_claim_decisions_item_consistency`,
		`DROP TRIGGER trg_collection_claim_decisions_no_update`,
		`DROP TRIGGER trg_collection_claim_decisions_no_delete`,
		`DROP TABLE collection_claim_decisions`,
		`DELETE FROM schema_migrations WHERE version = 2`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("downgrade %q: %v", q, err)
		}
	}
	db.Close()
	// Reset checksum? schema_migrations has version 1 row with valid checksum.
	before := readDBBytes(t, dbPath)
	code, _, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitRuntime || !strings.Contains(errOut, "migration") && !strings.Contains(errOut, "迁移") && !strings.Contains(errOut, "pending") {
		t.Fatalf("v1-only db apply exit=%d stderr=%s", code, errOut)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("v1-only apply modified database")
	}

	// Missing proposal file -> exit 4.
	if code, _, _ := runApply(t, "--plan", filepath.Join(t.TempDir(), "missing.json"), "--approve", "--confirm-hash", p.RequestHash); code != ExitValidation {
		t.Fatalf("missing proposal exit=%d", code)
	}
	// Corrupt proposal JSON -> exit 4.
	corrupt := filepath.Join(t.TempDir(), "corrupt.json")
	_ = os.WriteFile(corrupt, []byte("{not json"), 0o644)
	if code, _, _ := runApply(t, "--plan", corrupt); code != ExitValidation {
		t.Fatalf("corrupt proposal exit=%d", code)
	}
}

// ---------------------------------------------------------------------------
// T-C16 / T-CX-09: CLI outcome-unknown exit 5, no auto retry, fixed text
// ---------------------------------------------------------------------------

func TestClaimOutcomeUnknownExit5NoAutoRetryRetrySafe(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	calls := 0
	old := applyCollectionClaim
	applyCollectionClaim = func(ctx context.Context, dbPath string, req storage.ClaimWriteRequest) (storage.ClaimWriteResult, error) {
		calls++
		return storage.ClaimWriteResult{}, fmt.Errorf("%w: injected commit ambiguity", storage.ErrIdempotencyOutcomeUnknown)
	}
	t.Cleanup(func() { applyCollectionClaim = old })
	before := readDBBytes(t, dbPath)
	code, _, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitRuntime {
		t.Fatalf("unknown outcome exit=%d stderr=%s", code, errOut)
	}
	for _, want := range []string{"提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份", "未自动重试"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr missing %q: %s", want, errOut)
		}
	}
	if calls != 1 {
		t.Fatalf("write calls = %d, want exactly 1 (no automatic retry)", calls)
	}
	if !bytes.Equal(before, readDBBytes(t, dbPath)) {
		t.Fatal("unknown-outcome path modified database")
	}
	if got, err := os.ReadFile(planPath); err != nil || !bytes.Contains(got, []byte(p.CollectionClaim.ClaimID)) {
		t.Fatalf("proposal claim_id changed or unreadable: %v", err)
	}

	// Retrying the same proposal with the seam cleared writes exactly once.
	applyCollectionClaim = old
	code, out, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitOK {
		t.Fatalf("retry exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "审批通过（R-003b）") {
		t.Fatalf("retry output:\n%s", out)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("items after retry = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 1 {
		t.Fatalf("audit after retry = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency after retry = %d", got)
	}
	// Another retry replays the original result.
	code, outReplay, errOut := approveClaim(t, planPath, p.RequestHash)
	if code != ExitOK || !strings.Contains(outReplay, "Replayed") {
		t.Fatalf("post-write replay exit=%d out=%s err=%s", code, outReplay, errOut)
	}
}

// ---------------------------------------------------------------------------
// T-C12 / T-C13 / T-CX-11: concurrency
// ---------------------------------------------------------------------------

func TestClaimConcurrentSameProposalSingleWriteAndReplay(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	_, _, _, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")

	const n = 4
	start := make(chan struct{})
	type res struct {
		code int
		out  string
		err  string
	}
	results := make(chan res, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			var out, errBuf bytes.Buffer
			code := RunApply([]string{"--plan", planPath, "--approve", "--confirm-hash", p.RequestHash}, &out, &errBuf)
			results <- res{code: code, out: out.String(), err: errBuf.String()}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	wrote, replayed := 0, 0
	for r := range results {
		if r.code != ExitOK {
			t.Fatalf("concurrent apply exit=%d stderr=%s", r.code, r.err)
		}
		if strings.Contains(r.out, "Replayed") {
			replayed++
		} else if strings.Contains(r.out, "审批通过（R-003b）") {
			wrote++
		} else {
			t.Fatalf("unexpected concurrent output:\n%s", r.out)
		}
	}
	if wrote != 1 || replayed != n-1 {
		t.Fatalf("wrote=%d replayed=%d, want 1/%d", wrote, replayed, n-1)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("items = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 1 {
		t.Fatalf("audit = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency = %d", got)
	}
}

func TestClaimConcurrentDistinctProposalsSameReleaseAtMostOneWins(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	const n = 4
	type proposal struct {
		path string
		hash string
	}
	props := make([]proposal, 0, n)
	for i := 0; i < n; i++ {
		code, _, errOut, p, path := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
		if code != ExitOK {
			t.Fatalf("plan %d exit=%d %s", i, code, errOut)
		}
		props = append(props, proposal{path: path, hash: p.RequestHash})
	}
	// All claim_ids must be distinct.
	seen := map[string]bool{}
	for _, pr := range props {
		if seen[pr.hash] {
			t.Fatal("duplicate proposal hash in concurrent set")
		}
		seen[pr.hash] = true
	}
	start := make(chan struct{})
	codes := make(chan int, n)
	errs := make(chan string, n)
	var wg sync.WaitGroup
	for _, pr := range props {
		wg.Add(1)
		go func(pr proposal) {
			defer wg.Done()
			<-start
			var out, errBuf bytes.Buffer
			code := RunApply([]string{"--plan", pr.path, "--approve", "--confirm-hash", pr.hash}, &out, &errBuf)
			codes <- code
			errs <- errBuf.String()
		}(pr)
	}
	close(start)
	wg.Wait()
	close(codes)
	close(errs)
	success, stale := 0, 0
	for c := range codes {
		switch c {
		case ExitOK:
			success++
		case ExitValidation:
			stale++
		default:
			t.Fatalf("unexpected concurrent exit=%d", c)
		}
	}
	for e := range errs {
		if e != "" && !strings.Contains(e, "目录状态已变化") && !strings.Contains(e, "重新 plan") {
			t.Fatalf("unexpected stderr: %s", e)
		}
	}
	if success != 1 || stale != n-1 {
		t.Fatalf("success=%d stale=%d, want 1/%d", success, stale, n-1)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("items = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 1 {
		t.Fatalf("audit = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency = %d", got)
	}
}

func TestClaimConcurrentDifferentReleasesBothSucceed(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲",
		claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026},
		claimReleaseSpec{ID: "r2", Title: "测试专辑", Year: 2026})
	type proposal struct {
		path string
		hash string
	}
	var props []proposal
	for _, rid := range []string{"r1", "r2"} {
		code, _, errOut, p, path := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", rid)
		if code != ExitOK {
			t.Fatalf("plan %s exit=%d %s", rid, code, errOut)
		}
		props = append(props, proposal{path: path, hash: p.RequestHash})
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan string, len(props))
	for _, pr := range props {
		wg.Add(1)
		go func(pr proposal) {
			defer wg.Done()
			<-start
			var out, errBuf bytes.Buffer
			code := RunApply([]string{"--plan", pr.path, "--approve", "--confirm-hash", pr.hash}, &out, &errBuf)
			if code != ExitOK {
				errs <- fmt.Sprintf("exit=%d %s", code, errBuf.String())
			}
		}(pr)
	}
	close(start)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("concurrent different release failed: %s", e)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_items`); got != 2 {
		t.Fatalf("items = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM collection_claim_decisions`); got != 2 {
		t.Fatalf("audit = %d", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM idempotency_keys`); got != 2 {
		t.Fatalf("idempotency = %d", got)
	}
}

// ---------------------------------------------------------------------------
// T-CX-03: claim_id uniqueness / key scheme
// ---------------------------------------------------------------------------

func TestClaimClaimIDFormatUniquenessAndKeyScheme(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	seenID := map[string]bool{}
	seenHash := map[string]bool{}
	seenProposal := map[string]bool{}
	for i := 0; i < 20; i++ {
		code, _, _, p, _ := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
		if code != ExitOK {
			t.Fatalf("plan %d exit=%d", i, code)
		}
		id := p.CollectionClaim.ClaimID
		if !regexp.MustCompile(`^clm_[0-9a-f]{16}$`).MatchString(id) {
			t.Fatalf("claim_id = %q", id)
		}
		if seenID[id] || seenHash[p.RequestHash] || seenProposal[p.ProposalID] {
			t.Fatalf("duplicate claim_id/hash/proposal_id on iteration %d", i)
		}
		seenID[id] = true
		seenHash[p.RequestHash] = true
		seenProposal[p.ProposalID] = true
	}
}

// ---------------------------------------------------------------------------
// T-CX-13: special path quoting and --out safety
// ---------------------------------------------------------------------------

func TestClaimSpecialPathShellQuoteAndOutSafety(t *testing.T) {
	withStubProber(t)
	base := t.TempDir()
	dir := filepath.Join(base, "专辑 'quoted' $x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir album: %v", err)
	}
	for name, content := range map[string]string{"01.m4a": "audio-one", "02.m4a": "audio-two", "cover.jpg": "jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	outPath := filepath.Join(base, "proposal 'x'.json")
	code, out, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1", "--out", outPath)
	if code != ExitOK {
		t.Fatalf("special plan exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "musiclib apply --plan '"+strings.ReplaceAll(outPath, "'", `'\''`)+"'") {
		t.Fatalf("next command not shell-quoted:\n%s", out)
	}
	raw, _ := os.ReadFile(outPath)
	var p core.Proposal
	_ = json.Unmarshal(raw, &p)
	// --out must not target the database or its WAL/shm or the album dir.
	for _, bad := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", filepath.Join(dir, "p.json")} {
		if code, _, _ := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1", "--out", bad); code != ExitUsage && code != ExitRuntime {
			t.Fatalf("unsafe --out %s exit=%d, want failure", bad, code)
		}
	}
	if code, _, errOut := runApply(t, "--plan", outPath); code != ExitOK {
		t.Fatalf("special dry-run exit=%d stderr=%s", code, errOut)
	}
}

// T-CX-14: pending release statistics are separated from confirmed releases.
func TestClaimPendingReleaseStatsSeparated(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲",
		claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026, Status: "confirmed"},
		claimReleaseSpec{ID: "r2", Title: "测试专辑", Year: 2026, Status: "confirmed"},
		claimReleaseSpec{ID: "rP", Title: "测试专辑", Year: 2026, Status: "pending_confirmation"})
	code, out, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "rP")
	if code != ExitOK {
		t.Fatalf("plan pending exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "待确认（pending_confirmation）") || !strings.Contains(out, "待确认版次") {
		t.Fatalf("summary does not distinguish pending edition:\n%s", out)
	}
	if code, _, errOut := approveClaim(t, planPath, p.RequestHash); code != ExitOK {
		t.Fatalf("approve pending: %s", errOut)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM releases WHERE status='confirmed'`); got != 2 {
		t.Fatalf("confirmed releases = %d, want 2", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(*) FROM releases WHERE status='pending_confirmation'`); got != 1 {
		t.Fatalf("pending releases = %d, want 1", got)
	}
	if got := countClaimRows(t, dbPath, `SELECT COUNT(DISTINCT release_id) FROM (SELECT id AS release_id FROM releases UNION ALL SELECT release_id FROM collection_items)`); got != 3 {
		t.Fatalf("distinct release count = %d, want 3", got)
	}
}

// ---------------------------------------------------------------------------
// T-CX-15: plan --collect catalog read-only boundaries
// ---------------------------------------------------------------------------

func TestClaimPlanCollectCatalogReadOnly(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	dbPath := seedClaimCatalog(t, "a1", "歌手甲", claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026})
	before := readDBBytes(t, dbPath)
	entriesBefore := dirListingOf(t, filepath.Dir(dbPath))
	code, _, errOut := runPlan(t, "--dir", dir, "--db", dbPath, "--collect", "physical", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("plan exit=%d stderr=%s", code, errOut)
	}
	if got := readDBBytes(t, dbPath); !bytes.Equal(before, got) {
		t.Fatal("plan --collect changed DB bytes")
	}
	if got := dirListingOf(t, filepath.Dir(dbPath)); !equalStringSlices(entriesBefore, got) {
		t.Fatalf("plan --collect left sidecar files: %v -> %v", entriesBefore, got)
	}
	// Missing --db path is not created and fails with exit 5.
	missing := filepath.Join(t.TempDir(), "does-not-exist.db")
	if code, _, _ := runPlan(t, "--dir", dir, "--db", missing, "--collect", "physical", "--new-release"); code != ExitRuntime {
		t.Fatalf("missing db plan exit=%d", code)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("plan created missing catalog db")
	}
}

// ---------------------------------------------------------------------------
// PR #22 closure (Miro 23:10 item 3): db_path / apply --db binding matrix
// ---------------------------------------------------------------------------

func TestClaimDBPathBindingHashMismatchSymlinkAndMigrationBoundary(t *testing.T) {
	withStubProber(t)
	dir := syntheticAlbumDir(t)
	spec := claimReleaseSpec{ID: "r1", Title: "测试专辑", Year: 2026}

	// 1) plan --collect through a symlink stores the canonical real path.
	dbA := seedClaimCatalog(t, "a1", "歌手甲", spec)
	linkDir := t.TempDir()
	linkA := filepath.Join(linkDir, "alias-a.db")
	if err := os.Symlink(dbA, linkA); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	code, _, errOut, p, planPath := claimPlan(t, "--dir", dir, "--db", linkA,
		"--collect", "physical", "--choose-release", "r1")
	if code != ExitOK {
		t.Fatalf("plan via symlink exit=%d stderr=%s", code, errOut)
	}
	if p.DBPath != dbA {
		t.Fatalf("proposal db_path = %q, want canonical real path %q (symlink must not be stored)", p.DBPath, dbA)
	}

	// 2) tampered db_path (hash mismatch) -> exit 4, zero writes to either DB.
	dbB := seedClaimCatalog(t, "a1", "歌手甲", spec)
	beforeA := readDBBytes(t, dbA)
	beforeB := readDBBytes(t, dbB)
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("read proposal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal proposal: %v", err)
	}
	m["db_path"] = dbB
	tamperedRaw, _ := json.MarshalIndent(m, "", "  ")
	tamperedPath := filepath.Join(t.TempDir(), "tampered-dbpath.json")
	if err := os.WriteFile(tamperedPath, tamperedRaw, 0o644); err != nil {
		t.Fatalf("write tampered: %v", err)
	}
	code, _, errOut = runApply(t, "--plan", tamperedPath)
	if code != ExitValidation || !strings.Contains(errOut, "request_hash mismatch") {
		t.Fatalf("tampered db_path exit=%d stderr=%s", code, errOut)
	}
	if !bytes.Equal(beforeA, readDBBytes(t, dbA)) || !bytes.Equal(beforeB, readDBBytes(t, dbB)) {
		t.Fatal("tampered db_path wrote a database")
	}

	// 3) apply --db pointing at another catalog -> exit 4, zero writes.
	beforeA, beforeB = readDBBytes(t, dbA), readDBBytes(t, dbB)
	code, _, errOut = runApply(t, "--plan", planPath, "--approve", "--confirm-hash", p.RequestHash, "--db", dbB)
	if code != ExitValidation || !strings.Contains(errOut, "指向不同的目录库") {
		t.Fatalf("--db mismatch exit=%d stderr=%s", code, errOut)
	}
	if !bytes.Equal(beforeA, readDBBytes(t, dbA)) || !bytes.Equal(beforeB, readDBBytes(t, dbB)) {
		t.Fatal("--db mismatch wrote a database")
	}

	// 4) apply --db via a symlink alias resolving to the same catalog -> OK;
	// only the bound catalog is written, the other one stays byte-identical.
	linkA2 := filepath.Join(linkDir, "alias-a2.db")
	if err := os.Symlink(dbA, linkA2); err != nil {
		t.Fatalf("symlink alias: %v", err)
	}
	beforeB = readDBBytes(t, dbB)
	code, out, errOut := runApply(t, "--plan", planPath, "--approve", "--confirm-hash", p.RequestHash, "--db", linkA2)
	if code != ExitOK {
		t.Fatalf("--db symlink alias exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "审批通过（R-003b）") {
		t.Fatalf("alias apply output:\n%s", out)
	}
	if got := countClaimRows(t, dbA, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("bound db items = %d, want 1", got)
	}
	if !bytes.Equal(beforeB, readDBBytes(t, dbB)) {
		t.Fatal("apply wrote the unbound catalog db")
	}

	// 5) symlink swap after approval (approved real path replaced by a symlink
	// to another DB) -> fail closed, the other DB is untouched.
	dbD := seedClaimCatalog(t, "a1", "歌手甲", spec)
	dbE := seedClaimCatalog(t, "a1", "歌手甲", spec)
	_, _, _, pD, planD := claimPlan(t, "--dir", dir, "--db", dbD,
		"--collect", "physical", "--choose-release", "r1")
	realD := dbD + ".real"
	if err := os.Rename(dbD, realD); err != nil {
		t.Fatalf("rename D: %v", err)
	}
	if err := os.Symlink(dbE, dbD); err != nil {
		t.Fatalf("swap symlink: %v", err)
	}
	beforeE := readDBBytes(t, dbE)
	beforeRealD := readDBBytes(t, realD)
	code, _, errOut = approveClaim(t, planD, pD.RequestHash)
	if code != ExitValidation || !strings.Contains(errOut, "不是规范真实路径") {
		t.Fatalf("symlink swap exit=%d stderr=%s", code, errOut)
	}
	if !bytes.Equal(beforeE, readDBBytes(t, dbE)) || !bytes.Equal(beforeRealD, readDBBytes(t, realD)) {
		t.Fatal("symlink swap wrote a database")
	}

	// 6) path changed (moved away) after approval -> fail closed; missing path
	// is never recreated and the moved DB is untouched.
	dbF := seedClaimCatalog(t, "a1", "歌手甲", spec)
	_, _, _, pF, planF := claimPlan(t, "--dir", dir, "--db", dbF,
		"--collect", "physical", "--choose-release", "r1")
	movedF := dbF + ".moved"
	if err := os.Rename(dbF, movedF); err != nil {
		t.Fatalf("rename F: %v", err)
	}
	beforeMoved := readDBBytes(t, movedF)
	code, _, errOut = approveClaim(t, planF, pF.RequestHash)
	if code != ExitValidation || !strings.Contains(errOut, "无法解析") {
		t.Fatalf("moved db exit=%d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(dbF); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("apply recreated missing db path: err=%v", err)
	}
	if !bytes.Equal(beforeMoved, readDBBytes(t, movedF)) {
		t.Fatal("moved db was modified")
	}

	// 7) no implicit migration: on a v1-only (002 pending) catalog bound to
	// the proposal, apply fails closed without migrating or writing.
	dbG := seedClaimCatalog(t, "a1", "歌手甲", spec)
	_, _, _, pG, planG := claimPlan(t, "--dir", dir, "--db", dbG,
		"--collect", "physical", "--choose-release", "r1")
	db, err := storage.Open(context.Background(), dbG)
	if err != nil {
		t.Fatalf("open G: %v", err)
	}
	for _, q := range []string{
		`DROP TRIGGER trg_collection_claim_decisions_item_consistency`,
		`DROP TRIGGER trg_collection_claim_decisions_no_update`,
		`DROP TRIGGER trg_collection_claim_decisions_no_delete`,
		`DROP TABLE collection_claim_decisions`,
		`DELETE FROM schema_migrations WHERE version = 2`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("downgrade %q: %v", q, err)
		}
	}
	_ = db.Close()
	beforeG := readDBBytes(t, dbG)
	code, _, errOut = approveClaim(t, planG, pG.RequestHash)
	if code != ExitRuntime || !(strings.Contains(errOut, "migration") || strings.Contains(errOut, "pending")) {
		t.Fatalf("v1-only apply exit=%d stderr=%s", code, errOut)
	}
	if !bytes.Equal(beforeG, readDBBytes(t, dbG)) {
		t.Fatal("v1-only apply modified or migrated the database")
	}
}
