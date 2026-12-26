package storage

import (
	"database/sql"
	"strings"
	"testing"
)

// foreignKeyAction returns the referenced table and ON DELETE action for a
// foreign key column declared on table.
func foreignKeyAction(t *testing.T, db *sql.DB, table, fromColumn string) (refTable, onDelete string) {
	t.Helper()
	rows, err := db.Query(`PRAGMA foreign_key_list(` + table + `)`)
	if err != nil {
		t.Fatalf("PRAGMA foreign_key_list(%s): %v", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, seq int
		var ref, from, to, onUpdate, onDel, match sql.NullString
		if err := rows.Scan(&id, &seq, &ref, &from, &to, &onUpdate, &onDel, &match); err != nil {
			t.Fatalf("scan foreign_key_list(%s): %v", table, err)
		}
		if from.String == fromColumn {
			return ref.String, onDel.String
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate foreign_key_list(%s): %v", table, err)
	}
	t.Fatalf("no foreign key on %s(%s)", table, fromColumn)
	return "", ""
}

// Checklist 3: FK behavior.
func TestFKBehavior(t *testing.T) {
	t.Run("release_artists to artists is RESTRICT", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		refTable, onDelete := foreignKeyAction(t, db, "release_artists", "artist_id")
		if refTable != "artists" || onDelete != "RESTRICT" {
			t.Fatalf("release_artists.artist_id -> %s ON DELETE %s, want artists RESTRICT", refTable, onDelete)
		}
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		mustExec(t, db,
			`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
			 VALUES (?, ?, 1, 'main', 'Artist')`, fixtureRelease1ID, fixtureArtistID)
		mustFailExec(t, db, "FOREIGN KEY constraint failed",
			`DELETE FROM artists WHERE id = ?`, fixtureArtistID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM artists WHERE id = ?`, fixtureArtistID); n != 1 {
			t.Fatalf("artist deleted despite RESTRICT, count = %d", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM release_artists`); n != 1 {
			t.Fatalf("release_artists rows = %d, want 1", n)
		}
	})

	t.Run("release_artists to releases is CASCADE", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		refTable, onDelete := foreignKeyAction(t, db, "release_artists", "release_id")
		if refTable != "releases" || onDelete != "CASCADE" {
			t.Fatalf("release_artists.release_id -> %s ON DELETE %s, want releases CASCADE", refTable, onDelete)
		}
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		mustExec(t, db,
			`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
			 VALUES (?, ?, 1, 'main', 'Artist')`, fixtureRelease1ID, fixtureArtistID)
		mustExec(t, db, `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM release_artists WHERE release_id = ?`, fixtureRelease1ID); n != 0 {
			t.Fatalf("release_artists rows after CASCADE = %d, want 0", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM releases WHERE id = ?`, fixtureRelease1ID); n != 0 {
			t.Fatalf("release rows after delete = %d, want 0", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM artists WHERE id = ?`, fixtureArtistID); n != 1 {
			t.Fatalf("artist should survive release delete, count = %d", n)
		}
	})

	t.Run("collection_items to releases is RESTRICT", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		refTable, onDelete := foreignKeyAction(t, db, "collection_items", "release_id")
		if refTable != "releases" || onDelete != "RESTRICT" {
			t.Fatalf("collection_items.release_id -> %s ON DELETE %s, want releases RESTRICT", refTable, onDelete)
		}
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
		mustFailExec(t, db, "FOREIGN KEY constraint failed",
			`DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM releases WHERE id = ?`, fixtureRelease1ID); n != 1 {
			t.Fatalf("release deleted despite RESTRICT, count = %d", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM collection_items WHERE id = ?`, fixtureItem1ID); n != 1 {
			t.Fatalf("collection_item rows = %d, want 1", n)
		}
	})

	t.Run("artist_aliases to artists is CASCADE", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		refTable, onDelete := foreignKeyAction(t, db, "artist_aliases", "artist_id")
		if refTable != "artists" || onDelete != "CASCADE" {
			t.Fatalf("artist_aliases.artist_id -> %s ON DELETE %s, want artists CASCADE", refTable, onDelete)
		}
		insertArtist(t, db, fixtureArtistID, "Artist")
		mustExec(t, db,
			`INSERT INTO artist_aliases (id, artist_id, alias, kind, created_at)
			 VALUES (?, ?, 'Alias', 'alternate', ?)`, fixtureAliasID, fixtureArtistID, fixtureTimestamp)
		mustExec(t, db, `DELETE FROM artists WHERE id = ?`, fixtureArtistID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM artist_aliases WHERE artist_id = ?`, fixtureArtistID); n != 0 {
			t.Fatalf("artist_aliases rows after CASCADE = %d, want 0", n)
		}
	})

	t.Run("artist_aliases to source_metadata is RESTRICT", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		refTable, onDelete := foreignKeyAction(t, db, "artist_aliases", "source_metadata_id")
		if refTable != "source_metadata" || onDelete != "RESTRICT" {
			t.Fatalf("artist_aliases.source_metadata_id -> %s ON DELETE %s, want source_metadata RESTRICT", refTable, onDelete)
		}
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertSourceMetadata(t, db, fixtureSourceID, "artist", fixtureArtistID)
		mustExec(t, db,
			`INSERT INTO artist_aliases (id, artist_id, alias, kind, source_metadata_id, created_at)
			 VALUES (?, ?, 'Alias', 'alternate', ?, ?)`,
			fixtureAliasID, fixtureArtistID, fixtureSourceID, fixtureTimestamp)

		// The append-only trigger blocks DELETE first, so drop it inside a
		// transaction to observe the underlying FK RESTRICT directly, then
		// roll back to restore the trigger.
		tx, err := db.Begin()
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		if _, err := tx.Exec(`DROP TRIGGER trg_source_metadata_no_delete`); err != nil {
			tx.Rollback()
			t.Fatalf("drop trigger: %v", err)
		}
		_, delErr := tx.Exec(`DELETE FROM source_metadata WHERE id = ?`, fixtureSourceID)
		if delErr == nil || !strings.Contains(delErr.Error(), "FOREIGN KEY constraint failed") {
			tx.Rollback()
			t.Fatalf("delete source_metadata err = %v, want FOREIGN KEY constraint failed", delErr)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM source_metadata WHERE id = ?`, fixtureSourceID); n != 1 {
			t.Fatalf("source_metadata row lost, count = %d", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'trg_source_metadata_no_delete'`); n != 1 {
			t.Fatalf("trigger not restored after rollback, count = %d", n)
		}
	})

	t.Run("display_preference_history to display_preferences is RESTRICT", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		refTable, onDelete := foreignKeyAction(t, db, "display_preference_history", "preference_id")
		if refTable != "display_preferences" || onDelete != "RESTRICT" {
			t.Fatalf("display_preference_history.preference_id -> %s ON DELETE %s, want display_preferences RESTRICT", refTable, onDelete)
		}
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertDisplayPreference(t, db, fixturePrefID, "artist", fixtureArtistID)
		mustExec(t, db,
			`INSERT INTO display_preference_history (id, preference_id, old_value, new_value, reason, decided_at)
			 VALUES (?, ?, NULL, 'Display Name', 'initial', ?)`,
			fixturePrefHistID, fixturePrefID, fixtureTimestamp)

		// Drop the preference delete-blocking trigger inside a transaction to
		// observe FK RESTRICT directly, then roll back.
		tx, err := db.Begin()
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		if _, err := tx.Exec(`DROP TRIGGER trg_pref_no_delete`); err != nil {
			tx.Rollback()
			t.Fatalf("drop trigger: %v", err)
		}
		_, delErr := tx.Exec(`DELETE FROM display_preferences WHERE id = ?`, fixturePrefID)
		if delErr == nil || !strings.Contains(delErr.Error(), "FOREIGN KEY constraint failed") {
			tx.Rollback()
			t.Fatalf("delete display_preferences err = %v, want FOREIGN KEY constraint failed", delErr)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM display_preferences WHERE id = ?`, fixturePrefID); n != 1 {
			t.Fatalf("display_preferences row lost, count = %d", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'trg_pref_no_delete'`); n != 1 {
			t.Fatalf("trigger not restored after rollback, count = %d", n)
		}
	})
}

// Checklist 4: CHECK constraints (negative + positive pairs).
func TestCheckConstraints(t *testing.T) {
	t.Run("collection_items.kind", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at)
			 VALUES (?, ?, 'vinyl', 1, ?, ?)`, fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
		insertCollectionItem(t, db, fixtureItem2ID, fixtureRelease1ID, "digital")
		if n := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); n != 2 {
			t.Fatalf("collection_items = %d, want 2", n)
		}
	})

	t.Run("collection_items.price_cents >= 0", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO collection_items (id, release_id, kind, price_cents, version, created_at, updated_at)
			 VALUES (?, ?, 'physical', -1, 1, ?, ?)`, fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		mustExec(t, db,
			`INSERT INTO collection_items (id, release_id, kind, price_cents, version, created_at, updated_at)
			 VALUES (?, ?, 'physical', 0, 1, ?, ?)`, fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM collection_items WHERE price_cents = 0`); n != 1 {
			t.Fatalf("zero price row count = %d, want 1", n)
		}
	})

	t.Run("releases.release_year between 1000 and 2100", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO releases (id, title, release_year, version, created_at, updated_at)
			 VALUES (?, 'Too Old', 999, 1, ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO releases (id, title, release_year, version, created_at, updated_at)
			 VALUES (?, 'Too New', 2101, 1, ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		insertRelease(t, db, fixtureRelease1ID, "Lower Bound", 1000)
		insertRelease(t, db, fixtureRelease2ID, "Upper Bound", 2100)
		mustExec(t, db,
			`INSERT INTO releases (id, title, release_year, version, created_at, updated_at)
			 VALUES (?, 'Unknown Year', NULL, 1, ?, ?)`,
			"44444444-4444-4444-8444-444444444445", fixtureTimestamp, fixtureTimestamp)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM releases`); n != 3 {
			t.Fatalf("releases = %d, want 3", n)
		}
	})

	t.Run("releases.year_precision", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO releases (id, title, year_precision, version, created_at, updated_at)
			 VALUES (?, 'Bad Precision', 'century', 1, ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		mustExec(t, db,
			`INSERT INTO releases (id, title, year_precision, version, created_at, updated_at)
			 VALUES (?, 'Exact', 'exact', 1, ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	})

	t.Run("releases.status", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO releases (id, title, status, version, created_at, updated_at)
			 VALUES (?, 'Bad Status', 'archived', 1, ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		mustExec(t, db,
			`INSERT INTO releases (id, title, status, version, created_at, updated_at)
			 VALUES (?, 'Pending', 'pending_confirmation', 1, ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	})

	t.Run("external_identities.status", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO external_identities
			 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
			 VALUES (?, 'musicbrainz', 'artist', ?, 'ext-1', 'deleted', ?, ?, ?)`,
			fixtureExtID, fixtureArtistID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
		insertExternalIdentity(t, db, fixtureExtID, "artist", fixtureArtistID)
	})

	t.Run("release_artists.role", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
			 VALUES (?, ?, 1, 'guest', 'Artist')`, fixtureRelease1ID, fixtureArtistID)
		mustExec(t, db,
			`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
			 VALUES (?, ?, 1, 'featured', 'Artist')`, fixtureRelease1ID, fixtureArtistID)
	})

	t.Run("release_artists.position >= 1", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
			 VALUES (?, ?, 0, 'main', 'Artist')`, fixtureRelease1ID, fixtureArtistID)
		mustExec(t, db,
			`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
			 VALUES (?, ?, 1, 'main', 'Artist')`, fixtureRelease1ID, fixtureArtistID)
	})

	t.Run("external_identities.provider <> barcode", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO external_identities
			 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
			 VALUES (?, 'barcode', 'artist', ?, '1234567890123', 'active', ?, ?, ?)`,
			fixtureExtID, fixtureArtistID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
		insertExternalIdentity(t, db, fixtureExtID, "artist", fixtureArtistID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM external_identities WHERE provider = 'barcode'`); n != 0 {
			t.Fatalf("barcode rows = %d, want 0", n)
		}
	})

	t.Run("version >= 1 on aggregate roots", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO artists (id, canonical_name, version, created_at, updated_at)
			 VALUES (?, 'Bad Version', 0, ?, ?)`, fixtureArtistID, fixtureTimestamp, fixtureTimestamp)
		insertArtist(t, db, fixtureArtistID, "Good Version")

		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO releases (id, title, version, created_at, updated_at)
			 VALUES (?, 'Bad Version', 0, ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		insertRelease(t, db, fixtureRelease1ID, "Good Version", 1997)

		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at)
			 VALUES (?, ?, 'physical', 0, ?, ?)`, fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
	})
}

// Checklist 5: append-only triggers.
func TestAppendOnlyTriggers(t *testing.T) {
	t.Run("source_metadata UPDATE and DELETE abort", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertSourceMetadata(t, db, fixtureSourceID, "artist", fixtureArtistID)

		mustFailExec(t, db, "source_metadata is append-only",
			`UPDATE source_metadata SET payload_json = '{"tampered":true}' WHERE id = ?`, fixtureSourceID)
		mustFailExec(t, db, "source_metadata is append-only",
			`DELETE FROM source_metadata WHERE id = ?`, fixtureSourceID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM source_metadata WHERE id = ?`, fixtureSourceID); n != 1 {
			t.Fatalf("source_metadata rows = %d, want 1", n)
		}
		if got := queryString(t, db, `SELECT payload_json FROM source_metadata WHERE id = ?`, fixtureSourceID); got != fixturePayloadJSON {
			t.Fatalf("payload changed to %q, want %q", got, fixturePayloadJSON)
		}
	})

	t.Run("display_preference_history UPDATE and DELETE abort", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertDisplayPreference(t, db, fixturePrefID, "artist", fixtureArtistID)
		mustExec(t, db,
			`INSERT INTO display_preference_history (id, preference_id, old_value, new_value, reason, decided_at)
			 VALUES (?, ?, NULL, 'Display Name', 'initial', ?)`,
			fixturePrefHistID, fixturePrefID, fixtureTimestamp)

		mustFailExec(t, db, "display_preference_history is append-only",
			`UPDATE display_preference_history SET new_value = 'Tampered' WHERE id = ?`, fixturePrefHistID)
		mustFailExec(t, db, "display_preference_history is append-only",
			`DELETE FROM display_preference_history WHERE id = ?`, fixturePrefHistID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM display_preference_history WHERE id = ?`, fixturePrefHistID); n != 1 {
			t.Fatalf("display_preference_history rows = %d, want 1", n)
		}
	})

	t.Run("identity_decisions UPDATE and DELETE abort", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertExternalIdentity(t, db, fixtureExtID, "artist", fixtureArtistID)
		mustExec(t, db,
			`INSERT INTO identity_decisions
			 (id, external_identity_id, action, provider, entity_type, external_id, internal_id, reason, decided_by, decided_at, created_at)
			 VALUES (?, ?, 'link', 'musicbrainz', 'artist', 'ext-1', ?, 'verified', 'owner', ?, ?)`,
			fixtureDecisionID, fixtureExtID, fixtureArtistID, fixtureTimestamp, fixtureTimestamp)

		mustFailExec(t, db, "identity_decisions is append-only",
			`UPDATE identity_decisions SET reason = 'Tampered' WHERE id = ?`, fixtureDecisionID)
		mustFailExec(t, db, "identity_decisions is append-only",
			`DELETE FROM identity_decisions WHERE id = ?`, fixtureDecisionID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM identity_decisions WHERE id = ?`, fixtureDecisionID); n != 1 {
			t.Fatalf("identity_decisions rows = %d, want 1", n)
		}
	})
}

// Checklist 6: no physical delete for external_identities and display_preferences.
func TestNoPhysicalDelete(t *testing.T) {
	t.Run("external_identities DELETE aborts and soft-delete update works", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertExternalIdentity(t, db, fixtureExtID, "artist", fixtureArtistID)

		mustFailExec(t, db, "external_identities: soft-delete only (status), no physical delete",
			`DELETE FROM external_identities WHERE id = ?`, fixtureExtID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM external_identities WHERE id = ?`, fixtureExtID); n != 1 {
			t.Fatalf("external_identities rows = %d, want 1", n)
		}
		mustExec(t, db, `UPDATE external_identities SET status = 'superseded' WHERE id = ?`, fixtureExtID)
		if got := queryString(t, db, `SELECT status FROM external_identities WHERE id = ?`, fixtureExtID); got != "superseded" {
			t.Fatalf("status = %q, want superseded", got)
		}
	})

	t.Run("display_preferences DELETE aborts and value update works", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist")
		insertDisplayPreference(t, db, fixturePrefID, "artist", fixtureArtistID)

		mustFailExec(t, db, "display_preferences: no physical delete; retire via soft flag, history retained",
			`DELETE FROM display_preferences WHERE id = ?`, fixturePrefID)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM display_preferences WHERE id = ?`, fixturePrefID); n != 1 {
			t.Fatalf("display_preferences rows = %d, want 1", n)
		}
		mustExec(t, db, `UPDATE display_preferences SET value = 'Updated Name' WHERE id = ?`, fixturePrefID)
		if got := queryString(t, db, `SELECT value FROM display_preferences WHERE id = ?`, fixturePrefID); got != "Updated Name" {
			t.Fatalf("value = %q, want Updated Name", got)
		}
	})
}

// Checklist 7: polymorphic reference triggers (Q6 core).
func TestPolymorphicReferenceTriggers(t *testing.T) {
	entityTypes := []struct {
		entityType string
		label      string
	}{
		{"artist", "artist"},
		{"release", "release"},
		{"collection_item", "collection_item"},
	}

	t.Run("INSERT evidence/mapping/preference with nonexistent entity_id aborts", func(t *testing.T) {
		db, _ := openFixtureDB(t)

		for _, tc := range entityTypes {
			t.Run("source_metadata "+tc.label, func(t *testing.T) {
				mustFailExec(t, db,
					"source_metadata: "+tc.label+" entity_id not found",
					`INSERT INTO source_metadata
					 (id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at)
					 VALUES (?, ?, 'does-not-exist', 'musicbrainz', '{}', 'hash', ?, ?)`,
					fixtureSourceID, tc.entityType, fixtureTimestamp, fixtureTimestamp)
			})
			t.Run("external_identities "+tc.label, func(t *testing.T) {
				mustFailExec(t, db,
					"external_identities: "+tc.label+" entity_id not found",
					`INSERT INTO external_identities
					 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
					 VALUES (?, 'musicbrainz', ?, 'does-not-exist', 'ext-x', 'active', ?, ?, ?)`,
					fixtureExtID, tc.entityType, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
			})
			t.Run("display_preferences "+tc.label, func(t *testing.T) {
				mustFailExec(t, db,
					"display_preferences: "+tc.label+" entity_id not found",
					`INSERT INTO display_preferences
					 (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at)
					 VALUES (?, ?, 'does-not-exist', 'display_name', 'X', ?, ?, ?)`,
					fixturePrefID, tc.entityType, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
			})
		}
	})

	t.Run("recording/work entity types abort in P0", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		for _, entityType := range []string{"recording", "work"} {
			t.Run("source_metadata "+entityType, func(t *testing.T) {
				mustFailExec(t, db, "source_metadata: recording/work tables not built in P0",
					`INSERT INTO source_metadata
					 (id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at)
					 VALUES (?, ?, 'any-id', 'musicbrainz', '{}', ?, ?, ?)`,
					fixtureSourceID, entityType, fixtureContentHash, fixtureTimestamp, fixtureTimestamp)
			})
			t.Run("external_identities "+entityType, func(t *testing.T) {
				mustFailExec(t, db, "external_identities: recording/work tables not built in P0",
					`INSERT INTO external_identities
					 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
					 VALUES (?, 'musicbrainz', ?, 'any-id', 'ext-y', 'active', ?, ?, ?)`,
					fixtureExtID, entityType, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
			})
		}
		// display_preferences restricts entity_type by CHECK to artists/releases/items.
		mustFailExec(t, db, "CHECK constraint failed",
			`INSERT INTO display_preferences
			 (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at)
			 VALUES (?, 'recording', 'any-id', 'display_name', 'X', ?, ?, ?)`,
			fixturePrefID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
	})

	t.Run("UPDATE entity_id to nonexistent aborts; valid update passes", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist One")
		insertArtist(t, db, fixtureArtist2ID, "Artist Two")
		insertExternalIdentity(t, db, fixtureExtID, "artist", fixtureArtistID)
		insertDisplayPreference(t, db, fixturePrefID, "artist", fixtureArtistID)

		mustFailExec(t, db, "external_identities: artist entity_id not found",
			`UPDATE external_identities SET entity_id = 'does-not-exist' WHERE id = ?`, fixtureExtID)
		if got := queryString(t, db, `SELECT entity_id FROM external_identities WHERE id = ?`, fixtureExtID); got != fixtureArtistID {
			t.Fatalf("external_identities.entity_id changed to %q after failed update", got)
		}
		mustExec(t, db, `UPDATE external_identities SET entity_id = ? WHERE id = ?`, fixtureArtist2ID, fixtureExtID)
		if got := queryString(t, db, `SELECT entity_id FROM external_identities WHERE id = ?`, fixtureExtID); got != fixtureArtist2ID {
			t.Fatalf("external_identities.entity_id = %q, want %q", got, fixtureArtist2ID)
		}
		mustFailExec(t, db, "external_identities: recording/work tables not built in P0",
			`UPDATE external_identities SET entity_type = 'recording' WHERE id = ?`, fixtureExtID)

		mustFailExec(t, db, "display_preferences: artist entity_id not found",
			`UPDATE display_preferences SET entity_id = 'does-not-exist' WHERE id = ?`, fixturePrefID)
		mustExec(t, db, `UPDATE display_preferences SET entity_id = ? WHERE id = ?`, fixtureArtist2ID, fixturePrefID)
		if got := queryString(t, db, `SELECT entity_id FROM display_preferences WHERE id = ?`, fixturePrefID); got != fixtureArtist2ID {
			t.Fatalf("display_preferences.entity_id = %q, want %q", got, fixtureArtist2ID)
		}
	})

	refs := []struct {
		refType   string
		tableName string
		insert    func(t *testing.T, db *sql.DB, entityType, entityID string)
	}{
		{"source_metadata", "source_metadata", func(t *testing.T, db *sql.DB, entityType, entityID string) {
			insertSourceMetadata(t, db, fixtureSourceID, entityType, entityID)
		}},
		{"external_identities", "external_identities", func(t *testing.T, db *sql.DB, entityType, entityID string) {
			insertExternalIdentity(t, db, fixtureExtID, entityType, entityID)
		}},
		{"display_preferences", "display_preferences", func(t *testing.T, db *sql.DB, entityType, entityID string) {
			insertDisplayPreference(t, db, fixturePrefID, entityType, entityID)
		}},
	}

	// 3 parent entity types x 3 reference types = 9 cases.
	for _, parent := range entityTypes {
		for _, ref := range refs {
			t.Run("DELETE "+parent.label+" referenced by "+ref.refType+" aborts", func(t *testing.T) {
				db, _ := openFixtureDB(t)
				var parentID, parentTable string
				switch parent.entityType {
				case "artist":
					parentID = fixtureArtistID
					parentTable = "artists"
					insertArtist(t, db, parentID, "Artist")
				case "release":
					parentID = fixtureRelease1ID
					parentTable = "releases"
					insertRelease(t, db, parentID, "Release", 1997)
				case "collection_item":
					parentID = fixtureItem1ID
					parentTable = "collection_items"
					insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
					insertCollectionItem(t, db, parentID, fixtureRelease1ID, "physical")
				}
				ref.insert(t, db, parent.entityType, parentID)

				mustFailExec(t, db,
					parent.label+" referenced by "+ref.tableName,
					`DELETE FROM `+parentTable+` WHERE id = ?`, parentID)
				if n := queryInt(t, db, `SELECT COUNT(*) FROM `+parentTable+` WHERE id = ?`, parentID); n != 1 {
					t.Fatalf("%s row deleted despite reference protection, count = %d", parentTable, n)
				}
				if got := countRows(t, db, ref.tableName); got != 1 {
					t.Fatalf("%s rows = %d, want 1", ref.tableName, got)
				}
			})
		}
	}

	t.Run("legal inserts updates deletes pass and audit query returns zero rows", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist One")
		insertArtist(t, db, fixtureArtist2ID, "Artist Two")
		insertRelease(t, db, fixtureRelease1ID, "Release", 1997)
		insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")

		// Legal inserts for every entity type and every reference table.
		insertSourceMetadata(t, db, fixtureSourceID, "artist", fixtureArtistID)
		insertSourceMetadata(t, db, fixtureSource2ID, "release", fixtureRelease1ID)
		mustExec(t, db,
			`INSERT INTO source_metadata
			 (id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at)
			 VALUES ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3', 'collection_item', ?, 'musicbrainz', '{}', 'hash-3', ?, ?)`,
			fixtureItem1ID, fixtureTimestamp, fixtureTimestamp)

		insertExternalIdentity(t, db, fixtureExtID, "collection_item", fixtureItem1ID)
		mustExec(t, db,
			`INSERT INTO external_identities
			 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
			 VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2', 'musicbrainz', 'artist', ?, 'ext-legal-2', 'active', ?, ?, ?)`,
			fixtureArtistID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)

		insertDisplayPreference(t, db, fixturePrefID, "artist", fixtureArtistID)
		insertDisplayPreference(t, db, "33333333-3333-4333-8333-333333333334", "release", fixtureRelease1ID)
		insertDisplayPreference(t, db, "33333333-3333-4333-8333-333333333335", "collection_item", fixtureItem1ID)

		// Legal update: relink external identity from the collection item to an
		// existing artist (entity_type and entity_id change together).
		mustExec(t, db,
			`UPDATE external_identities SET entity_type = 'artist', entity_id = ? WHERE id = ?`,
			fixtureArtist2ID, fixtureExtID)

		// Legal deletes of unreferenced parent rows.
		unrefArtist := "11111111-1111-4111-8111-111111111119"
		unrefRelease := "44444444-4444-4444-8444-444444444449"
		unrefItem := "66666666-6666-4666-8666-666666666669"
		insertArtist(t, db, unrefArtist, "Unreferenced Artist")
		mustExec(t, db, `DELETE FROM artists WHERE id = ?`, unrefArtist)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM artists WHERE id = ?`, unrefArtist); n != 0 {
			t.Fatalf("unreferenced artist not deleted, count = %d", n)
		}
		insertRelease(t, db, unrefRelease, "Unreferenced Release", 2020)
		mustExec(t, db, `DELETE FROM releases WHERE id = ?`, unrefRelease)
		insertCollectionItem(t, db, unrefItem, fixtureRelease1ID, "digital")
		mustExec(t, db, `DELETE FROM collection_items WHERE id = ?`, unrefItem)

		if rows := orphanAuditRows(t, db); rows != 0 {
			t.Fatalf("audit query returned %d orphan rows, want 0", rows)
		}
	})
}

func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	return queryInt(t, db, `SELECT COUNT(*) FROM `+table)
}

// orphanAuditRows executes the §4.9 fallback audit query across the three
// polymorphic-reference tables. It must always return 0 rows in a healthy DB.
func orphanAuditRows(t *testing.T, db *sql.DB) int {
	t.Helper()
	const auditQuery = `
SELECT 'external_identities' AS tbl, e.id FROM external_identities e
LEFT JOIN artists a ON e.entity_type='artist' AND a.id=e.entity_id
LEFT JOIN releases r ON e.entity_type='release' AND r.id=e.entity_id
LEFT JOIN collection_items c ON e.entity_type='collection_item' AND c.id=e.entity_id
WHERE (e.entity_type='artist' AND a.id IS NULL)
   OR (e.entity_type='release' AND r.id IS NULL)
   OR (e.entity_type='collection_item' AND c.id IS NULL)
UNION ALL
SELECT 'source_metadata' AS tbl, s.id FROM source_metadata s
LEFT JOIN artists a ON s.entity_type='artist' AND a.id=s.entity_id
LEFT JOIN releases r ON s.entity_type='release' AND r.id=s.entity_id
LEFT JOIN collection_items c ON s.entity_type='collection_item' AND c.id=s.entity_id
WHERE (s.entity_type='artist' AND a.id IS NULL)
   OR (s.entity_type='release' AND r.id IS NULL)
   OR (s.entity_type='collection_item' AND c.id IS NULL)
UNION ALL
SELECT 'display_preferences' AS tbl, p.id FROM display_preferences p
LEFT JOIN artists a ON p.entity_type='artist' AND a.id=p.entity_id
LEFT JOIN releases r ON p.entity_type='release' AND r.id=p.entity_id
LEFT JOIN collection_items c ON p.entity_type='collection_item' AND c.id=p.entity_id
WHERE (p.entity_type='artist' AND a.id IS NULL)
   OR (p.entity_type='release' AND r.id IS NULL)
   OR (p.entity_type='collection_item' AND c.id IS NULL)
`
	rows, err := db.Query(auditQuery)
	if err != nil {
		t.Fatalf("audit query: %v", err)
	}
	defer rows.Close()
	count := 0
	var found []string
	for rows.Next() {
		var tbl, id string
		if err := rows.Scan(&tbl, &id); err != nil {
			t.Fatalf("scan audit row: %v", err)
		}
		found = append(found, tbl+":"+id)
		count++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate audit rows: %v", err)
	}
	if count > 0 {
		t.Logf("orphan rows: %s", strings.Join(found, ", "))
	}
	return count
}

// Checklist 8: unique constraints.
func TestUniqueConstraints(t *testing.T) {
	t.Run("ux_extid_active partial unique index", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist One")
		insertArtist(t, db, fixtureArtist2ID, "Artist Two")
		insertExternalIdentity(t, db, fixtureExtID, "artist", fixtureArtistID)
		// Same provider+entity_type+external_id, second active row -> conflict.
		mustFailExec(t, db, "UNIQUE constraint failed",
			`INSERT INTO external_identities
			 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
			 VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2', 'musicbrainz', 'artist', ?, ?, 'active', ?, ?, ?)`,
			fixtureArtist2ID, "ext-"+fixtureExtID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)

		// Superseded row with the same key may coexist with an active row.
		mustExec(t, db,
			`INSERT INTO external_identities
			 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
			 VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb3', 'musicbrainz', 'artist', ?, ?, 'superseded', ?, ?, ?)`,
			fixtureArtist2ID, "ext-"+fixtureExtID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
		// Conflict row also coexists; only active is uniquely constrained.
		mustExec(t, db,
			`INSERT INTO external_identities
			 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
			 VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb4', 'musicbrainz', 'artist', ?, ?, 'conflict', ?, ?, ?)`,
			fixtureArtist2ID, "ext-"+fixtureExtID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
		if n := queryInt(t, db,
			`SELECT COUNT(*) FROM external_identities WHERE provider = 'musicbrainz' AND entity_type = 'artist' AND external_id = ?`,
			"ext-"+fixtureExtID); n != 3 {
			t.Fatalf("coexisting rows = %d, want 3 (1 active + superseded + conflict)", n)
		}
	})

	t.Run("artist_aliases unique (artist_id, alias, kind)", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist One")
		insertArtist(t, db, fixtureArtist2ID, "Artist Two")
		aliasInsert := `INSERT INTO artist_aliases (id, artist_id, alias, kind, created_at) VALUES (?, ?, ?, ?, ?)`
		mustExec(t, db, aliasInsert, fixtureAliasID, fixtureArtistID, "陶喆", "personal", fixtureTimestamp)
		mustFailExec(t, db, "UNIQUE constraint failed", aliasInsert,
			"22222222-2222-4222-8222-222222222223", fixtureArtistID, "陶喆", "personal", fixtureTimestamp)
		// Same alias under another artist is legal.
		mustExec(t, db, aliasInsert, "22222222-2222-4222-8222-222222222224", fixtureArtist2ID, "陶喆", "personal", fixtureTimestamp)
		// Same alias+kind for same artist but different kind is legal.
		mustExec(t, db, aliasInsert, "22222222-2222-4222-8222-222222222225", fixtureArtistID, "陶喆", "alternate", fixtureTimestamp)
	})

	t.Run("display_preferences unique (entity_type, entity_id, field)", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist One")
		insertDisplayPreference(t, db, fixturePrefID, "artist", fixtureArtistID)
		mustFailExec(t, db, "UNIQUE constraint failed",
			`INSERT INTO display_preferences
			 (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at)
			 VALUES (?, 'artist', ?, 'display_name', 'Other', ?, ?, ?)`,
			"33333333-3333-4333-8333-333333333334", fixtureArtistID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
		// A different field for the same entity is legal.
		mustExec(t, db,
			`INSERT INTO display_preferences
			 (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at)
			 VALUES (?, 'artist', ?, 'sort_name', 'Tao', ?, ?, ?)`,
			"33333333-3333-4333-8333-333333333335", fixtureArtistID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
	})

	t.Run("source_metadata unique (entity_type, entity_id, provider, content_hash)", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "Artist One")
		insertSourceMetadata(t, db, fixtureSourceID, "artist", fixtureArtistID)
		mustFailExec(t, db, "UNIQUE constraint failed",
			`INSERT INTO source_metadata
			 (id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at)
			 VALUES (?, 'artist', ?, 'musicbrainz', '{}', ?, ?, ?)`,
			fixtureSource2ID, fixtureArtistID, fixtureContentHash, fixtureTimestamp, fixtureTimestamp)
		// Same entity and hash from a different provider is legal.
		mustExec(t, db,
			`INSERT INTO source_metadata
			 (id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at)
			 VALUES (?, 'artist', ?, 'discogs', '{}', ?, ?, ?)`,
			fixtureSource2ID, fixtureArtistID, fixtureContentHash, fixtureTimestamp, fixtureTimestamp)
	})

	t.Run("same canonical artist name is legal", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertArtist(t, db, fixtureArtistID, "David Tao")
		insertArtist(t, db, fixtureArtist2ID, "David Tao")
		if n := queryInt(t, db, `SELECT COUNT(*) FROM artists WHERE canonical_name = 'David Tao'`); n != 2 {
			t.Fatalf("same-name artist count = %d, want 2", n)
		}
		// Releases deliberately have no unique content constraint either.
		insertRelease(t, db, fixtureRelease1ID, "Same Title", 1997)
		insertRelease(t, db, fixtureRelease2ID, "Same Title", 1997)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM releases WHERE title = 'Same Title'`); n != 2 {
			t.Fatalf("same-title release count = %d, want 2", n)
		}
	})
}

// Checklist 9: statistics fixture from design §3.3.
func TestCollectionStatsFixture(t *testing.T) {
	db, _ := openFixtureDB(t)
	seedDesignStatsFixture(t, db)

	if got := queryInt(t, db, `SELECT COUNT(*) AS physical_items FROM collection_items WHERE kind = 'physical'`); got != 2 {
		t.Fatalf("physical_items = %d, want 2", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(DISTINCT release_id) AS distinct_releases FROM collection_items`); got != 2 {
		t.Fatalf("distinct_releases = %d, want 2", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) AS digital_items FROM collection_items WHERE kind = 'digital'`); got != 1 {
		t.Fatalf("digital_items = %d, want 1", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); got != 3 {
		t.Fatalf("total collection_items = %d, want 3", got)
	}
}
