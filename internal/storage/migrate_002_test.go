package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func embedded002Bytes(t *testing.T) []byte {
	t.Helper()
	b, err := fs.ReadFile(EmbeddedMigrations(), "002_collection_claim_decisions.sql")
	if err != nil {
		t.Fatalf("read embedded 002: %v", err)
	}
	return b
}

// T-C23 / backup / restore / fault injection drill on a synthetic 001 DB.
func TestMigration002ApplyFrom001AndChecksumBackupRestoreDrill(t *testing.T) {
	ctx := context.Background()
	db, _ := openV1FixtureWithData(t)
	beforeTables := tableNames(t, db)
	if !reflect.DeepEqual(beforeTables, expectedV1Tables) {
		t.Fatalf("v1 fixture tables = %v", beforeTables)
	}
	if v := queryInt(t, db, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`); v != 1 {
		t.Fatalf("v1 fixture version = %d", v)
	}

	// Pre-migration consistency backup + restore rehearsal.
	preBackup := filepath.Join(t.TempDir(), "pre-002-backup.db")
	preInfo, err := Backup(ctx, db, preBackup)
	if err != nil {
		t.Fatalf("pre-migration Backup: %v", err)
	}
	if preInfo.SchemaVersion != 1 {
		t.Fatalf("pre-migration backup version = %d, want 1", preInfo.SchemaVersion)
	}
	restorePath := filepath.Join(t.TempDir(), "restored-v1.db")
	rInfo, err := Restore(ctx, preBackup, restorePath, SchemaVersionRange{Min: 1, Max: 2})
	if err != nil {
		t.Fatalf("Restore(pre-migration backup): %v", err)
	}
	if rInfo.SchemaVersion != 1 {
		t.Fatalf("restored version = %d, want 1", rInfo.SchemaVersion)
	}
	restored := openSnapshotForTest(t, restorePath)
	if got := tableNames(t, restored); !reflect.DeepEqual(got, expectedV1Tables) {
		t.Fatalf("restored v1 tables = %v", got)
	}

	// Apply 001->002 through the forward-only runner with a verified backup.
	migBackup := filepath.Join(t.TempDir(), "pre-002-migrate.db")
	if err := MigrateWithBackup(ctx, db, EmbeddedMigrations(), migBackup); err != nil {
		t.Fatalf("MigrateWithBackup 001->002: %v", err)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != 2 {
		t.Fatalf("schema_migrations rows = %d, want 2", got)
	}
	if got := queryString(t, db, `SELECT name FROM schema_migrations WHERE version = 2`); got != "collection_claim_decisions" {
		t.Fatalf("version 2 name = %q", got)
	}
	if got := queryString(t, db, `SELECT checksum FROM schema_migrations WHERE version = 2`); got != claimHexBytes(embedded002Bytes(t)) {
		t.Fatalf("version 2 checksum = %q", got)
	}
	if got := tableNames(t, db); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("v2 tables = %v", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger'`); got != 19 {
		t.Fatalf("triggers = %d, want 19", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name NOT LIKE 'sqlite_%'`); got != 14 {
		t.Fatalf("indexes = %d, want 14", got)
	}
	if got := queryString(t, db, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("existing artist changed by 002: %q", got)
	}
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity_check = %q", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 2`); got != 1 {
		t.Fatal("002 row count mismatch")
	}
	appliedAt := queryString(t, db, `SELECT applied_at FROM schema_migrations WHERE version = 2`)

	// Re-running is a no-op and does not change applied_at.
	if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
		t.Fatalf("repeat Migrate: %v", err)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != 2 {
		t.Fatalf("rows after repeat = %d", got)
	}
	if got := queryString(t, db, `SELECT applied_at FROM schema_migrations WHERE version = 2`); got != appliedAt {
		t.Fatalf("applied_at changed on repeat")
	}
	// MigrateWithBackup no-op creates no backup.
	noopBackup := filepath.Join(t.TempDir(), "noop.db")
	if err := MigrateWithBackup(ctx, db, EmbeddedMigrations(), noopBackup); err != nil {
		t.Fatalf("no-op MigrateWithBackup: %v", err)
	}
	if _, err := os.Stat(noopBackup); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no-op created backup: %v", err)
	}

	// Restore of the pre-migration v1 backup after 002 + claim data
	// documents the rollback cost (claim rows are not in the v1 backup).
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'David Tao')`,
		fixtureRelease1ID, fixtureArtistID)
	req := existingClaimRequest(t, db, fixtureRelease1ID, "digital", 0)
	if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
		t.Fatalf("write claim on v2: %v", err)
	}
	if got := countRows(t, db, "collection_claim_decisions"); got != 1 {
		t.Fatalf("claim audit = %d", got)
	}
	restore2 := filepath.Join(t.TempDir(), "restored-pre-002-after-claim.db")
	if _, err := Restore(ctx, migBackup, restore2, SchemaVersionRange{Min: 1, Max: 2}); err != nil {
		t.Fatalf("Restore(migBackup): %v", err)
	}
	rs := openSnapshotForTest(t, restore2)
	if got := queryInt(t, rs, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`); got != 1 {
		t.Fatalf("restored pre-002 version = %d", got)
	}
	if got := queryInt(t, rs, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='collection_claim_decisions'`); got != 0 {
		t.Fatal("restored v1 backup contains 002 table")
	}
	if got := countRows(t, rs, "collection_items"); got != 1 {
		t.Fatalf("restored v1 items = %d, want 1 (claim write lost as documented)", got)
	}
}

func claimHexBytes(b []byte) string {
	sum := sha256Sum(b)
	return sum
}

// T-C23 structure/constraints for 002.
func TestMigration002SchemaConstraints(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	seedClaimStorage(t, db, fixtureRelease2ID, "另一张", 2026, "confirmed", 0)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")

	// Tables/indexes/triggers counts and names.
	if got := tableNames(t, db); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables = %v", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name NOT LIKE 'sqlite_%'`); got != 14 {
		t.Fatalf("indexes = %d, want 14", got)
	}
	for _, idx := range []string{"ix_collection_claim_decisions_release", "ix_collection_claim_decisions_decided"} {
		if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, idx); got != 1 {
			t.Fatalf("index %s missing", idx)
		}
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger'`); got != 19 {
		t.Fatalf("triggers = %d, want 19", got)
	}
	for _, trg := range []string{
		"trg_collection_claim_decisions_no_update",
		"trg_collection_claim_decisions_no_delete",
		"trg_collection_claim_decisions_item_consistency",
	} {
		if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name=?`, trg); got != 1 {
			t.Fatalf("trigger %s missing", trg)
		}
	}
	// FK RESTRICT.
	if ref, onDel := foreignKeyAction(t, db, "collection_claim_decisions", "collection_item_id"); ref != "collection_items" || onDel != "RESTRICT" {
		t.Fatalf("collection_item_id FK = %s %s", ref, onDel)
	}
	if ref, onDel := foreignKeyAction(t, db, "collection_claim_decisions", "release_id"); ref != "releases" || onDel != "RESTRICT" {
		t.Fatalf("release_id FK = %s %s", ref, onDel)
	}

	req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
	ev := validEvidenceForTest(t, req)
	type auditRow struct {
		id, itemID, releaseID, claimID, proposalID, hash, kind, intent, resolution, level, decidedBy, decidedAt, evidence, createdAt string
		existing, ordinal, overridden                                                                                                int
		reason                                                                                                                       any
	}
	base := auditRow{
		id: "aud-base", itemID: fixtureItem1ID, releaseID: fixtureRelease1ID,
		claimID: req.Claim.ClaimID, proposalID: req.ProposalID, hash: req.RequestHash,
		kind: "physical", intent: "initial", resolution: "existing_confirmed", level: "local_evidence_consistent",
		existing: 0, ordinal: 1, overridden: 0, reason: nil,
		decidedBy: "owner-cli", decidedAt: fixtureTimestamp, evidence: ev, createdAt: fixtureTimestamp,
	}
	insert := func(a auditRow) error {
		_, err := db.Exec(`INSERT INTO collection_claim_decisions
			(id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent, existing_count, claim_ordinal,
			 release_resolution, edition_evidence_level, year_mismatch_overridden, mismatch_reason, decided_by, decided_at, evidence_json, notes, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?)`,
			a.id, a.itemID, a.releaseID, a.claimID, a.proposalID, a.hash, a.kind, a.intent, a.existing, a.ordinal,
			a.resolution, a.level, a.overridden, a.reason, a.decidedBy, a.decidedAt, a.evidence, a.createdAt)
		return err
	}
	// Baseline valid insert must pass.
	if err := insert(base); err != nil {
		t.Fatalf("valid baseline audit insert: %v", err)
	}
	// CHECK negatives (unique ids/claims each time).
	nextID := 0
	negCases := map[string]func(*auditRow){
		"short hash":            func(a *auditRow) { a.hash = "abc" },
		"bad kind":              func(a *auditRow) { a.kind = "vinyl" },
		"bad intent":            func(a *auditRow) { a.intent = "second" },
		"negative existing":     func(a *auditRow) { a.existing = -1 },
		"ordinal zero":          func(a *auditRow) { a.ordinal = 0 },
		"ordinal ne count+1":    func(a *auditRow) { a.intent = "additional"; a.existing = 1; a.ordinal = 3 },
		"initial nonzero":       func(a *auditRow) { a.existing = 1; a.ordinal = 2 },
		"additional zero":       func(a *auditRow) { a.intent = "additional"; a.existing = 0; a.ordinal = 1 },
		"bad resolution":        func(a *auditRow) { a.resolution = "auto" },
		"bad evidence level":    func(a *auditRow) { a.level = "bad" },
		"override no reason":    func(a *auditRow) { a.overridden = 1; a.reason = nil },
		"override empty reason": func(a *auditRow) { a.overridden = 1; a.reason = "" },
		"override blank reason": func(a *auditRow) { a.overridden = 1; a.reason = "   " },
		"no override reason":    func(a *auditRow) { a.overridden = 0; a.reason = "x" },
		"override not 0/1":      func(a *auditRow) { a.overridden = 2; a.reason = "x" },
		"blank decided_by":      func(a *auditRow) { a.decidedBy = "   " },
		"blank decided_at":      func(a *auditRow) { a.decidedAt = "" },
		"blank created_at":      func(a *auditRow) { a.createdAt = "  " },
		"invalid evidence json": func(a *auditRow) { a.evidence = `{bad` },
		"evidence array":        func(a *auditRow) { a.evidence = `[]` },
		"evidence string":       func(a *auditRow) { a.evidence = `"s"` },
		"evidence null":         func(a *auditRow) { a.evidence = `null` },
		"evidence empty":        func(a *auditRow) { a.evidence = `` },
	}
	for name, mut := range negCases {
		nextID++
		a := base
		a.id = "aud-neg-" + strings.ReplaceAll(name, " ", "-")
		a.claimID = fmtClaimID(2000 + nextID)
		a.proposalID = "prp_neg_" + fmtClaimID(2000+nextID)
		a.itemID = fmt.Sprintf("neg-item-%d", nextID)
		mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, 'physical', 1, ?, ?)`,
			a.itemID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		mut(&a)
		err := insert(a)
		if err == nil {
			t.Fatalf("negative case %q accepted", name)
		}
		if !strings.Contains(err.Error(), "CHECK constraint failed") && !strings.Contains(err.Error(), "constraint failed") {
			t.Fatalf("negative case %q err = %v, want CHECK failure", name, err)
		}
	}
	// UNIQUE negatives: duplicate item, claim_id, proposal_id.
	dupCases := map[string]func(*auditRow){
		"duplicate item":        func(a *auditRow) { a.itemID = fixtureItem1ID },
		"duplicate claim_id":    func(a *auditRow) { a.claimID = base.claimID },
		"duplicate proposal_id": func(a *auditRow) { a.proposalID = base.proposalID },
	}
	for name, mut := range dupCases {
		nextID++
		a := base
		a.id = "aud-dup-" + strings.ReplaceAll(name, " ", "-")
		a.claimID = fmtClaimID(3000 + nextID)
		a.proposalID = "prp_dup_" + fmtClaimID(3000+nextID)
		a.itemID = fmt.Sprintf("dup-item-%d", nextID)
		mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, 'physical', 1, ?, ?)`,
			a.itemID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		mut(&a)
		if err := insert(a); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			t.Fatalf("unique case %q err = %v, want UNIQUE failure", name, err)
		}
	}
	// Legal positive combinations.
	nextID++
	pos := []auditRow{
		func() auditRow {
			a := base
			a.id = "aud-pos-add1"
			a.itemID = "pos-item-1"
			a.claimID = fmtClaimID(4001)
			a.proposalID = "prp_pos_4001"
			a.intent = "additional"
			a.existing = 1
			a.ordinal = 2
			return a
		}(),
		func() auditRow {
			a := base
			a.id = "aud-pos-add2"
			a.itemID = "pos-item-2"
			a.claimID = fmtClaimID(4002)
			a.proposalID = "prp_pos_4002"
			a.intent = "additional"
			a.existing = 2
			a.ordinal = 3
			return a
		}(),
		func() auditRow {
			a := base
			a.id = "aud-pos-override"
			a.itemID = "pos-item-3"
			a.claimID = fmtClaimID(4003)
			a.proposalID = "prp_pos_4003"
			a.overridden = 1
			a.reason = "年份不一致理由"
			return a
		}(),
	}
	for _, a := range pos {
		mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, 'physical', 1, ?, ?)`,
			a.itemID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		if err := insert(a); err != nil {
			t.Fatalf("positive audit %s rejected: %v", a.id, err)
		}
	}
	// Append-only on any inserted row.
	mustFailExec(t, db, "collection_claim_decisions is append-only",
		`UPDATE collection_claim_decisions SET notes='x' WHERE id = 'aud-base'`)
	mustFailExec(t, db, "collection_claim_decisions is append-only",
		`DELETE FROM collection_claim_decisions WHERE id = 'aud-base'`)
	if got := queryInt(t, db, `SELECT COUNT(*) FROM collection_claim_decisions WHERE id = 'aud-base'`); got != 1 {
		t.Fatalf("baseline row lost: %d", got)
	}
	// FK RESTRICT behavior for audit item/release.
	itemForFK := "fk-item"
	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, 'physical', 1, ?, ?)`,
		itemForFK, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	fkRow := base
	fkRow.id = "aud-fk"
	fkRow.itemID = itemForFK
	fkRow.claimID = fmtClaimID(5001)
	fkRow.proposalID = "prp_fk_5001"
	if err := insert(fkRow); err != nil {
		t.Fatalf("fk audit insert: %v", err)
	}
	mustFailExec(t, db, "FOREIGN KEY constraint failed", `DELETE FROM collection_items WHERE id = ?`, itemForFK)
	mustFailExec(t, db, "FOREIGN KEY constraint failed", `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
	// Nonexistent item/release fails (trigger or FK), zero rows.
	missing := base
	missing.id = "aud-missing-item"
	missing.itemID = "does-not-exist"
	missing.claimID = fmtClaimID(5002)
	missing.proposalID = "prp_missing_5002"
	if err := insert(missing); err == nil {
		t.Fatal("audit with nonexistent item accepted")
	}
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity_check = %q", got)
	}
	_ = ctx
}

func fmtClaimID(n int) string {
	return "clm_" + fmt.Sprintf("%016x", n)
}

// T-CX-05: 002 checksum mismatch / schema too new.
func TestMigration002ChecksumMismatchAndSchemaTooNew(t *testing.T) {
	ctx := context.Background()
	t.Run("tampered 002 checksum refuses to open", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tampered002.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("first Open: %v", err)
		}
		mustExec(t, db, `UPDATE schema_migrations SET checksum = '0000000000000000000000000000000000000000000000000000000000000000' WHERE version = 2`)
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		db2, err := Open(ctx, path)
		if err == nil {
			_ = db2.Close()
			t.Fatal("Open accepted tampered 002 checksum")
		}
		if !errors.Is(err, ErrMigrationChecksumMismatch) {
			t.Fatalf("err = %v, want ErrMigrationChecksumMismatch", err)
		}
		if !strings.Contains(err.Error(), "002") && !strings.Contains(err.Error(), "2") {
			t.Fatalf("error %q should mention migration 2", err.Error())
		}
	})
	t.Run("tampered 002 name refuses to open", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tampered-name.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		mustExec(t, db, `UPDATE schema_migrations SET name = 'wrong_name' WHERE version = 2`)
		db.Close()
		if _, err := Open(ctx, path); !errors.Is(err, ErrMigrationChecksumMismatch) {
			t.Fatalf("err = %v, want ErrMigrationChecksumMismatch", err)
		}
	})
	t.Run("schema version 3 is newer than embedded 2", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		mustExec(t, db, `INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (3, 'future', 'deadbeef', ?)`, fixtureTimestamp)
		if err := Migrate(ctx, db, EmbeddedMigrations()); !errors.Is(err, ErrSchemaTooNew) {
			t.Fatalf("err = %v, want ErrSchemaTooNew", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 3`); got != 1 {
			t.Fatal("schema_migrations changed on schema-too-new failure")
		}
	})
}

// T-CX-06: OpenWithBackup default backup directory on 001 -> 002.
func TestOpenWithBackupPending002BacksUpV1(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openV1FixtureWithData(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 fixture: %v", err)
	}
	backupDir := makeBackupDir(t, dbPath)
	opened, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup 001->002: %v", err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	if got := queryInt(t, opened, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`); got != 2 {
		t.Fatalf("schema version = %d, want 2", got)
	}
	if got := queryInt(t, opened, `SELECT COUNT(*) FROM schema_migrations`); got != 2 {
		t.Fatalf("schema_migrations rows = %d, want 2", got)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 1 {
		t.Fatalf("backup entries = %v, want 1", entries)
	}
	if !regexp.MustCompile(`^musiclib-v1-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("backup name = %q, want musiclib-v1-<UTC>.db", entries[0])
	}
	snapshot := openSnapshotForTest(t, filepath.Join(backupDir, entries[0]))
	if got := queryInt(t, snapshot, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`); got != 1 {
		t.Fatalf("backup version = %d, want 1", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='collection_claim_decisions'`); got != 0 {
		t.Fatal("v1 backup contains collection_claim_decisions")
	}
	// Missing backups dir fails closed and leaves DB at v1.
	db2, dbPath2 := openV1FixtureWithData(t)
	db2.Close()
	if _, err := OpenWithBackup(ctx, dbPath2); err == nil || !strings.Contains(err.Error(), "default backup directory") {
		t.Fatalf("missing backups dir err = %v", err)
	}
	raw, err := openRaw(ctx, dbPath2)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	defer raw.Close()
	if got := queryInt(t, raw, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`); got != 1 {
		t.Fatalf("db migrated without backup dir: version=%d", got)
	}
}

// T-C23 section 6.2: actual 002 failure injection + rollback/commit outcomes.
func TestMigration002FailureInjectionAndCommitOutcomes(t *testing.T) {
	ctx := context.Background()
	initial002 := embedded002Bytes(t)
	fixtureWith003 := func(sql003 string) fstest.MapFS {
		initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
		if err != nil {
			t.Fatalf("read 001: %v", err)
		}
		return fstest.MapFS{
			"001_initial.sql":                    &fstest.MapFile{Data: initial},
			"002_collection_claim_decisions.sql": &fstest.MapFile{Data: initial002},
			"003_broken.sql":                     &fstest.MapFile{Data: []byte(sql003)},
		}
	}
	t.Run("003 failure rolls back real 002 and keeps v1", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		bad003 := `CREATE TABLE third_step (id TEXT PRIMARY KEY); INSERT INTO missing_table (id) VALUES ('x');`
		err := Migrate(ctx, db, fixtureWith003(bad003))
		if err == nil {
			t.Fatal("Migrate succeeded despite failing 003")
		}
		if got := tableNames(t, db); !reflect.DeepEqual(got, expectedV1Tables) {
			t.Fatalf("tables after batch rollback = %v", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != 1 {
			t.Fatalf("schema_migrations rows = %d, want 1", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='collection_claim_decisions'`); got != 0 {
			t.Fatal("002 table survived rollback")
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger'`); got != 16 {
			t.Fatalf("triggers after rollback = %d, want 16", got)
		}
		if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("integrity_check = %q", got)
		}
	})
	t.Run("rollback hook failure discards connection and keeps v1", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		bad003 := `CREATE TABLE third_step (id TEXT PRIMARY KEY); INSERT INTO missing_table (id) VALUES ('x');`
		migrationRollbackHook = func(*sql.Conn) error { return errors.New("injected rollback failure") }
		t.Cleanup(func() { migrationRollbackHook = nil })
		err := Migrate(ctx, db, fixtureWith003(bad003))
		if err == nil || !strings.Contains(err.Error(), "connection discarded") {
			t.Fatalf("err = %v, want connection discarded", err)
		}
		migrationRollbackHook = nil
		if got := queryInt(t, db, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`); got != 1 {
			t.Fatalf("version after discarded connection = %d, want 1", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='collection_claim_decisions'`); got != 0 {
			t.Fatal("002 table survived discarded-connection rollback")
		}
	})
	t.Run("commit error verified pre-state keeps v1 then retry applies 002", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		commitErr := errors.New("injected commit failure")
		migrationCommitHook = func(*sql.Conn) error { return commitErr }
		t.Cleanup(func() { migrationCommitHook = nil })
		err := Migrate(ctx, db, EmbeddedMigrations())
		if err == nil || errors.Is(err, ErrMigrationOutcomeUnknown) {
			t.Fatalf("err = %v, want verified pre-state error", err)
		}
		if !errors.Is(err, commitErr) || !strings.Contains(err.Error(), "verified database remains at its pre-migration state") {
			t.Fatalf("err = %v", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != 1 {
			t.Fatalf("schema_migrations rows = %d, want 1", got)
		}
		migrationCommitHook = nil
		if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
			t.Fatalf("retry after commit failure: %v", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != 2 {
			t.Fatalf("schema_migrations rows after retry = %d, want 2", got)
		}
	})
	t.Run("commit error after durable commit verifies target 002", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		migrationCommitHook = func(conn *sql.Conn) error {
			if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
				return err
			}
			return errors.New("injected post-commit error")
		}
		t.Cleanup(func() { migrationCommitHook = nil })
		if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
			t.Fatalf("Migrate returned %v, want nil after verified target", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != 2 {
			t.Fatalf("schema_migrations rows = %d, want 2", got)
		}
		if got := tableNames(t, db); !reflect.DeepEqual(got, expectedTables) {
			t.Fatalf("tables = %v", got)
		}
		migrationCommitHook = nil
		if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
			t.Fatalf("no-op Migrate: %v", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != 2 {
			t.Fatalf("rows after no-op = %d, want 2", got)
		}
	})
	t.Run("outcome unknown fails closed and reopen shows v1", func(t *testing.T) {
		db, path := openV1FixtureWithData(t)
		migrationCommitHook = func(*sql.Conn) error {
			_ = db.Close()
			return errors.New("injected commit failure with closed db")
		}
		t.Cleanup(func() { migrationCommitHook = nil })
		err := Migrate(ctx, db, EmbeddedMigrations())
		if !errors.Is(err, ErrMigrationOutcomeUnknown) {
			t.Fatalf("err = %v, want ErrMigrationOutcomeUnknown", err)
		}
		migrationCommitHook = nil
		// Manual check after unknown: reopen and inspect (v1 expected here).
		reopened, err := openRaw(ctx, path)
		if err != nil {
			t.Fatalf("reopen after unknown: %v", err)
		}
		defer reopened.Close()
		if got := queryInt(t, reopened, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`); got != 1 {
			t.Fatalf("reopened version = %d, want 1", got)
		}
		if got := queryString(t, reopened, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("integrity_check = %q", got)
		}
		if err := Migrate(ctx, reopened, EmbeddedMigrations()); err != nil {
			t.Fatalf("retry after manual check: %v", err)
		}
		if got := queryInt(t, reopened, `SELECT COUNT(*) FROM schema_migrations`); got != 2 {
			t.Fatalf("rows after retry = %d, want 2", got)
		}
	})
}

// T-CX-16 boundary: compensating migration 003 is NOT authorized/present.
func TestMigration003NotPresentBoundary(t *testing.T) {
	entries, err := fs.ReadDir(EmbeddedMigrations(), ".")
	if err != nil {
		t.Fatalf("read embedded migrations: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{"001_initial.sql", "002_collection_claim_decisions.sql"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("embedded migrations = %v, want exactly %v (003 is not authorized)", names, want)
	}
	for _, n := range names {
		if strings.HasPrefix(n, "003") {
			t.Fatalf("compensating migration %s must not exist", n)
		}
	}
}

// helper to run sha256 over bytes without importing crypto in every helper file.
func sha256Sum(b []byte) string {
	return claimHex(string(b))
}
