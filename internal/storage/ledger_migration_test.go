package storage

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"testing"
)

func TestMigration002UpgradeFromV1WithBackup(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openV1FixtureWithData(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 fixture: %v", err)
	}
	backupDir := makeBackupDir(t, dbPath)

	upgraded, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup upgrade v1->v2: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })

	v, err := SchemaVersion(ctx, upgraded)
	if err != nil || v != LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want %d", v, err, LatestSchemaVersion)
	}
	if got := queryString(t, upgraded, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("existing artist lost during upgrade: %q", got)
	}
	if got := queryInt(t, upgraded, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("existing collection_items = %d, want 1", got)
	}

	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v1-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("expected one pre-migration v1 backup, got %v", entries)
	}
	snap := openSnapshotForTest(t, filepath.Join(backupDir, entries[0]))
	if sv, _ := SchemaVersion(ctx, snap); sv != 1 {
		t.Fatalf("backup schema version = %d, want 1", sv)
	}
}

func TestLedgerDecisionsConstraintsAndTriggers(t *testing.T) {
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Artist")
	insertRelease(t, db, fixtureRelease1ID, "Release 1", 2020)
	insertRelease(t, db, fixtureRelease2ID, "Release 2", 2021)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")

	// Valid claim_collection decision.
	mustExec(t, db,
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-1', 'claim_collection', 'collection_item', ?, ?, 'bought CD', '{"intent":"initial"}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Valid confirm_release decision.
	mustExec(t, db,
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-2', 'confirm_release', 'release', ?, ?, 'checked obi', '{"barcode":"123"}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Duplicate claim_collection for the same item fails unique partial index.
	mustFailExec(t, db, "UNIQUE constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-dup', 'claim_collection', 'collection_item', ?, ?, 'dup', '{}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Action / entity_type mismatch fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-chk1', 'claim_collection', 'release', ?, ?, 'bad', '{}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// confirm_release with entity_id != release_id fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-chk2', 'confirm_release', 'release', ?, ?, 'bad', '{}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Non-object evidence_json fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-ev', 'confirm_release', 'release', ?, ?, 'bad', '[]', 'owner', ?, ?)`,
		fixtureRelease2ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Blank reason fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-rsn', 'confirm_release', 'release', ?, ?, '   ', '{}', 'owner', ?, ?)`,
		fixtureRelease2ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Mismatched release_id on claim_collection fails ref trigger.
	mustFailExec(t, db, "not found or release_id mismatch",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-mismatch', 'claim_collection', 'collection_item', ?, ?, 'bad rel', '{}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Missing collection_item fails ref trigger.
	mustFailExec(t, db, "not found or release_id mismatch",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-missing', 'claim_collection', 'collection_item', 'no-such-item', ?, 'missing', '{}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Append-only triggers forbid UPDATE and DELETE.
	mustFailExec(t, db, "ledger_decisions is append-only",
		`UPDATE ledger_decisions SET reason = 'edited' WHERE id = 'd-1'`)
	mustFailExec(t, db, "ledger_decisions is append-only",
		`DELETE FROM ledger_decisions WHERE id = 'd-1'`)

	// Delete protection trigger prevents removing a referenced collection_item.
	mustFailExec(t, db, "collection_item referenced by ledger_decisions",
		`DELETE FROM collection_items WHERE id = ?`, fixtureItem1ID)

	// Immutability trigger blocks changing kind or release_id on collection_items.
	mustFailExec(t, db, "collection_items.kind and release_id are immutable",
		`UPDATE collection_items SET kind = 'digital' WHERE id = ?`, fixtureItem1ID)
	mustFailExec(t, db, "collection_items.kind and release_id are immutable",
		`UPDATE collection_items SET release_id = ? WHERE id = ?`, fixtureRelease2ID, fixtureItem1ID)
	// Updating non-identity fields still succeeds.
	mustExec(t, db, `UPDATE collection_items SET notes = 'edited' WHERE id = ?`, fixtureItem1ID)
}

func TestOpenNoMigrateRejectsV1WithoutModifying(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openV1FixtureWithData(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 fixture: %v", err)
	}

	if opened, err := OpenNoMigrate(ctx, dbPath); err == nil {
		_ = opened.Close()
		t.Fatal("OpenNoMigrate succeeded on v1 DB, want ErrSchemaUpgradeRequired")
	} else if !errors.Is(err, ErrSchemaUpgradeRequired) {
		t.Fatalf("OpenNoMigrate err = %v, want ErrSchemaUpgradeRequired", err)
	}

	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	if sv, err := SchemaVersion(ctx, raw); err != nil || sv != 1 {
		t.Fatalf("schema version after OpenNoMigrate refusal = (%d, %v), want 1", sv, err)
	}
	if n := queryInt(t, raw, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'ledger_decisions'`); n != 0 {
		t.Fatalf("ledger_decisions table unexpectedly created (count=%d)", n)
	}
}
