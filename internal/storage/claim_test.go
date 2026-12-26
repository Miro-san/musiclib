package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"example.com/musiclib/internal/core"
)

// ---------------------------------------------------------------------------
// Claim fixtures/helpers
// ---------------------------------------------------------------------------

func claimHex(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

var claimSeq int64

func nextClaimID() string {
	n := atomic.AddInt64(&claimSeq, 1)
	return fmt.Sprintf("clm_%016x", n)
}

func seedClaimStorage(t *testing.T, db *sql.DB, releaseID, title string, year int, status string, existingItems int) {
	t.Helper()
	mustExec(t, db, `INSERT OR IGNORE INTO artists (id, canonical_name, version, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`,
		fixtureArtistID, "宋冬野", fixtureTimestamp, fixtureTimestamp)
	statusDB := status
	if statusDB == "" {
		statusDB = "confirmed"
	}
	mustExec(t, db, `INSERT INTO releases (id, title, release_year, year_precision, status, version, created_at, updated_at)
		VALUES (?, ?, ?, 'unknown', ?, 1, ?, ?)`, releaseID, title, year, statusDB, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', '宋冬野')`,
		releaseID, fixtureArtistID)
	for i := 0; i < existingItems; i++ {
		id := fmt.Sprintf("seed-item-%s-%d", releaseID, i)
		mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, 'physical', 1, ?, ?)`,
			id, releaseID, fixtureTimestamp, fixtureTimestamp)
	}
}

func ptrStr(s string) *string { return &s }

func ptrInt(v int) *int { return &v }

func existingClaimRequest(t *testing.T, db *sql.DB, releaseID, kind string, count int) ClaimWriteRequest {
	t.Helper()
	var title, status string
	var year int
	var artistID string
	if err := db.QueryRow(`SELECT title, COALESCE(release_year,0), status FROM releases WHERE id = ?`, releaseID).Scan(&title, &year, &status); err != nil {
		t.Fatalf("read release snapshot: %v", err)
	}
	if err := db.QueryRow(`SELECT artist_id FROM release_artists WHERE release_id = ? ORDER BY position LIMIT 1`, releaseID).Scan(&artistID); err != nil {
		t.Fatalf("read release artist: %v", err)
	}
	claimID := nextClaimID()
	resolution := core.ClaimResolutionExistingConfirmed
	human := false
	if status == "pending_confirmation" {
		resolution = core.ClaimResolutionExistingPending
		human = true
	}
	intent := core.ClaimIntentInitial
	ordinal := 1
	dup := false
	if count > 0 {
		intent = core.ClaimIntentAdditional
		ordinal = count + 1
		dup = true
	}
	claim := core.CollectionClaim{
		ClaimID:               claimID,
		Kind:                  kind,
		Intent:                intent,
		ExistingCountAtPlan:   count,
		ClaimOrdinal:          ordinal,
		ReleaseResolution:     resolution,
		DuplicateConfirmation: dup,
	}
	hash := claimHex("proposal-" + claimID)
	proposalID := "prp_" + hash[:16]
	var localYear *int
	if year > 0 {
		localYear = ptrInt(year)
	}
	return ClaimWriteRequest{
		ProposalID:            proposalID,
		RequestHash:           hash,
		Claim:                 claim,
		ExistingReleaseID:     releaseID,
		ExpectedReleaseTitle:  title,
		ExpectedReleaseYear:   year,
		ExpectedReleaseStatus: status,
		ExistingArtistID:      artistID,
		HumanSelected:         human,
		LocalYear:             localYear,
		AlbumBasename:         "album-dir",
		Sources: []ClaimSourceFile{
			{FileName: "01.m4a", SHA256: claimHex("audio-1")},
			{FileName: "cover.jpg", SHA256: claimHex("cover-1")},
		},
		LocalTags: ClaimLocalTags{
			Title: ptrStr("第一首"), Artist: ptrStr("宋冬野"), Album: ptrStr(title), Date: ptrStr("2026-01-02"), Track: ptrStr("1/2"),
		},
	}
}

func newPendingClaimRequest(artistMatchedID string, seed string) ClaimWriteRequest {
	claimID := nextClaimID()
	hash := claimHex("proposal-" + claimID + seed)
	proposalID := "prp_" + hash[:16]
	return ClaimWriteRequest{
		ProposalID:  proposalID,
		RequestHash: hash,
		Claim: core.CollectionClaim{
			ClaimID:            claimID,
			Kind:               core.ClaimKindPhysical,
			Intent:             core.ClaimIntentInitial,
			ClaimOrdinal:       1,
			ReleaseResolution:  core.ClaimResolutionNewPending,
			AcquisitionChannel: "shop",
		},
		AlbumTitle:      "再想想",
		ArtistTag:       "宋冬野",
		ArtistMatchedID: artistMatchedID,
		LocalYear:       ptrInt(2026),
		AlbumBasename:   "再想想-dir",
		Sources:         []ClaimSourceFile{{FileName: "01.m4a", SHA256: claimHex("audio-new")}},
		LocalTags:       ClaimLocalTags{Title: ptrStr("雨"), Artist: ptrStr("宋冬野"), Album: ptrStr("再想想"), Date: ptrStr("2026-06-29"), Track: ptrStr("1")},
		IgnoredCandidates: []ClaimIgnoredCandidate{
			{ID: "r-old", Title: "再想想", ReleaseYear: ptrInt(2020), Status: "confirmed"},
		},
	}
}

func resetClaimSeams(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		claimFaultHook = nil
		claimTraceHook = nil
		claimItemValuesHook = nil
		claimAuditValuesHook = nil
		claimCountOverrideHook = nil
		idempotencyCommitHook = nil
		idempotencyRollbackHook = nil
		idempotencyBeforeInsertHook = nil
		idempotencyVerifyQueryHook = nil
	})
}

// ---------------------------------------------------------------------------
// Basic write / replay / conflict / stale count / optional fields / timestamp
// ---------------------------------------------------------------------------

func TestClaimWriteReplayConflictAndCountStale(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)

	res, err := WriteCollectionClaim(ctx, db, req)
	if err != nil {
		t.Fatalf("WriteCollectionClaim: %v", err)
	}
	if res.Replayed || res.CollectionItemID == "" || res.AuditID == "" || res.ReleaseID != fixtureRelease1ID || res.ReleaseStatus != "confirmed" {
		t.Fatalf("result = %+v", res)
	}
	if n := countRows(t, db, "collection_items"); n != 1 {
		t.Fatalf("items = %d", n)
	}
	if n := countRows(t, db, "collection_claim_decisions"); n != 1 {
		t.Fatalf("audit = %d", n)
	}
	if n := countRows(t, db, "idempotency_keys"); n != 1 {
		t.Fatalf("idem = %d", n)
	}
	if got := queryString(t, db, `SELECT scope || '|' || key || '|' || request_hash || '|' || entity_id FROM idempotency_keys`); got != "r003b.claim|"+req.Claim.ClaimID+"|"+req.RequestHash+"|"+res.CollectionItemID {
		t.Fatalf("idempotency row = %q", got)
	}

	// Replay returns original IDs and adds nothing.
	replay, err := WriteCollectionClaim(ctx, db, req)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !replay.Replayed || replay.CollectionItemID != res.CollectionItemID || replay.AuditID != res.AuditID {
		t.Fatalf("replay result = %+v", replay)
	}
	if n := countRows(t, db, "collection_items"); n != 1 {
		t.Fatalf("items after replay = %d", n)
	}
	if n := countRows(t, db, "collection_claim_decisions"); n != 1 {
		t.Fatalf("audit after replay = %d", n)
	}
	if n := countRows(t, db, "idempotency_keys"); n != 1 {
		t.Fatalf("idem after replay = %d", n)
	}

	// Same key, different request hash -> ErrIdempotencyConflict, zero writes.
	conflict := req
	conflict.RequestHash = claimHex("different-hash")
	if _, err := WriteCollectionClaim(ctx, db, conflict); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflict err = %v", err)
	}
	if n := countRows(t, db, "collection_items"); n != 1 {
		t.Fatalf("items after conflict = %d", n)
	}

	// Stale count (planned initial but current k=1) -> ErrClaimCountStale.
	db2, _ := openFixtureDB(t)
	seedClaimStorage(t, db2, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	staleReq := existingClaimRequest(t, db2, fixtureRelease1ID, "physical", 0)
	mustExec(t, db2, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES ('competing', ?, 'physical', 1, ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	if _, err := WriteCollectionClaim(ctx, db2, staleReq); !errors.Is(err, ErrClaimCountStale) {
		t.Fatalf("stale err = %v", err)
	}
	if n := countRows(t, db2, "collection_items"); n != 1 {
		t.Fatalf("competing items = %d, want 1", n)
	}
	if n := countRows(t, db2, "collection_claim_decisions"); n != 0 {
		t.Fatalf("audit after stale = %d", n)
	}
	if n := countRows(t, db2, "idempotency_keys"); n != 0 {
		t.Fatalf("idem after stale = %d", n)
	}

	// Same claim_id different scope is isolated by the composite PK.
	if _, err := RunIdempotent(ctx, db2, IdempotencyRequest{Scope: "other.scope", Key: req.Claim.ClaimID, RequestHash: req.RequestHash},
		func(ctx context.Context, tx DBTX) (string, *string, error) { return `{}`, nil, nil }); err != nil {
		t.Fatalf("other scope same key: %v", err)
	}
}

// T-C17: catalog state changes between plan and apply fail closed (exit 4).
func TestClaimCatalogStateChangedFailClosed(t *testing.T) {
	ctx := context.Background()
	mutations := map[string]func(*sql.DB){
		"title changed": func(db *sql.DB) {
			mustExec(t, db, `UPDATE releases SET title = '改了' WHERE id = ?`, fixtureRelease1ID)
		},
		"year changed": func(db *sql.DB) {
			mustExec(t, db, `UPDATE releases SET release_year = 2025 WHERE id = ?`, fixtureRelease1ID)
		},
		"status changed": func(db *sql.DB) {
			mustExec(t, db, `UPDATE releases SET status = 'pending_confirmation' WHERE id = ?`, fixtureRelease1ID)
		},
		"release deleted": func(db *sql.DB) {
			mustExec(t, db, `DELETE FROM release_artists WHERE release_id = ?`, fixtureRelease1ID)
			mustExec(t, db, `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
		},
		"release_artists relation removed": func(db *sql.DB) {
			mustExec(t, db, `DELETE FROM release_artists WHERE release_id = ?`, fixtureRelease1ID)
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			db, _ := openFixtureDB(t)
			seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
			req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
			mutate(db)
			_, err := WriteCollectionClaim(ctx, db, req)
			if !errors.Is(err, ErrClaimCatalogConflict) {
				t.Fatalf("err = %v, want ErrClaimCatalogConflict", err)
			}
			for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
				if n := countRows(t, db, tbl); n != 0 {
					t.Fatalf("%s rows after catalog conflict = %d, want 0", tbl, n)
				}
			}
		})
	}
}

func TestClaimAuditDecidedByAndTimestampsUTC(t *testing.T) {
	ctx := context.Background()
	// Change OS identity env vars; decided_by must stay the fixed literal.
	t.Setenv("USER", "some-os-user")
	t.Setenv("LOGNAME", "some-os-user")
	t.Setenv("HOSTNAME", "some-host")
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
	before := time.Now().UTC().Add(-2 * time.Second)
	res, err := WriteCollectionClaim(ctx, db, req)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	after := time.Now().UTC().Add(2 * time.Second)

	if got := queryString(t, db, `SELECT decided_by FROM collection_claim_decisions`); got != "owner-cli" {
		t.Fatalf("decided_by = %q, want owner-cli", got)
	}
	re := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)
	for _, q := range []string{
		`SELECT decided_at FROM collection_claim_decisions`,
		`SELECT created_at FROM collection_claim_decisions`,
		`SELECT created_at FROM idempotency_keys`,
		`SELECT created_at FROM collection_items WHERE id = '` + res.CollectionItemID + `'`,
	} {
		v := queryString(t, db, q)
		if !re.MatchString(v) {
			t.Fatalf("%s = %q, want UTC RFC3339 seconds", q, v)
		}
		parsed, err := time.Parse(time.RFC3339, v)
		if err != nil {
			t.Fatalf("parse %q: %v", v, err)
		}
		if parsed.Before(before) || parsed.After(after) {
			t.Fatalf("timestamp %v outside test window [%v, %v]", parsed, before, after)
		}
	}
	decidedBefore := queryString(t, db, `SELECT decided_at FROM collection_claim_decisions`)
	if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if got := queryString(t, db, `SELECT decided_at FROM collection_claim_decisions`); got != decidedBefore {
		t.Fatalf("replay changed decided_at: %q", got)
	}
}

// ---------------------------------------------------------------------------
// T-CX-20: audit consistency mismatch and transaction rollback + immutability
// ---------------------------------------------------------------------------

func TestClaimAuditConsistencyMismatchRollsBackWholeTransaction(t *testing.T) {
	ctx := context.Background()

	t.Run("audit values mismatch is rejected by DB trigger and rolls back", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		seedClaimStorage(t, db, fixtureRelease2ID, "另一张", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		claimAuditValuesHook = func(releaseID, kind string) (string, string) {
			return releaseID, core.ClaimKindDigital // item=physical, audit=digital
		}
		if _, err := WriteCollectionClaim(ctx, db, req); err == nil {
			t.Fatal("mismatched audit accepted")
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 0 {
				t.Fatalf("%s rows after rollback = %d, want 0", tbl, n)
			}
		}
		if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("integrity_check = %q", got)
		}
		claimAuditValuesHook = nil
		res, err := WriteCollectionClaim(ctx, db, req)
		if err != nil || res.Replayed {
			t.Fatalf("retry after mismatch: %+v %v", res, err)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 1 {
				t.Fatalf("%s rows after retry = %d, want 1", tbl, n)
			}
		}
	})

	t.Run("item readback mismatch rolls back", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		seedClaimStorage(t, db, fixtureRelease2ID, "另一张", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		claimItemValuesHook = func(releaseID, kind string) (string, string) {
			return fixtureRelease2ID, kind // item written on another release
		}
		_, err := WriteCollectionClaim(ctx, db, req)
		if !errors.Is(err, ErrClaimAuditConsistency) {
			t.Fatalf("err = %v, want ErrClaimAuditConsistency", err)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 0 {
				t.Fatalf("%s rows after rollback = %d", tbl, n)
			}
		}
	})

	t.Run("SQL order item before audit and no UPDATE collection_items", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		var trace []string
		claimTraceHook = func(query string, args []any) { trace = append(trace, query) }
		if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
			t.Fatalf("write: %v", err)
		}
		itemIdx, auditIdx, readbackIdx := -1, -1, -1
		for i, q := range trace {
			switch {
			case strings.HasPrefix(q, "INSERT INTO collection_items"):
				itemIdx = i
			case strings.HasPrefix(q, "INSERT INTO collection_claim_decisions"):
				auditIdx = i
			case strings.HasPrefix(q, "SELECT release_id, kind FROM collection_items WHERE id = ?"):
				readbackIdx = i
			case strings.Contains(strings.ToUpper(q), "UPDATE COLLECTION_ITEMS"):
				t.Fatalf("claim path executed UPDATE collection_items: %s", q)
			}
		}
		if itemIdx < 0 || auditIdx < 0 || readbackIdx < 0 {
			t.Fatalf("trace missing expected statements: %v", trace)
		}
		if !(itemIdx < readbackIdx && readbackIdx < auditIdx) {
			t.Fatalf("order item=%d readback=%d audit=%d, want item<readback<audit\n%v", itemIdx, readbackIdx, auditIdx, trace)
		}
	})

	t.Run("existing collection_items rows are immutable and source has no UPDATE collection_items", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 1)
		before := queryString(t, db, `SELECT id || '|' || release_id || '|' || kind || '|' || created_at || '|' || updated_at FROM collection_items ORDER BY id`)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 1)
		if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
			t.Fatalf("write: %v", err)
		}
		existingID := "seed-item-" + fixtureRelease1ID + "-0"
		after := queryString(t, db, `SELECT id || '|' || release_id || '|' || kind || '|' || created_at || '|' || updated_at FROM collection_items WHERE id = ?`, existingID)
		if !strings.HasPrefix(before, after) {
			t.Fatalf("existing item changed: before=%q after=%q", before, after)
		}
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatalf("readdir: %v", err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			data, err := os.ReadFile(e.Name())
			if err != nil {
				t.Fatalf("read %s: %v", e.Name(), err)
			}
			if strings.Contains(strings.ToUpper(string(data)), "UPDATE COLLECTION_ITEMS") {
				t.Fatalf("%s contains UPDATE collection_items", e.Name())
			}
		}
	})
}

// ---------------------------------------------------------------------------
// T-C15: fault injection at every write position
// ---------------------------------------------------------------------------

func TestClaimFaultInjectionRollsBackAllPositions(t *testing.T) {
	ctx := context.Background()
	stages := []string{"after_item", "before_audit", "after_audit"}
	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			db, _ := openFixtureDB(t)
			seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
			req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
			resetClaimSeams(t)
			injected := errors.New("injected failure at " + stage)
			claimFaultHook = func(s string) error {
				if s == stage {
					return injected
				}
				return nil
			}
			if _, err := WriteCollectionClaim(ctx, db, req); !errors.Is(err, injected) {
				t.Fatalf("err = %v, want injected", err)
			}
			for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
				if n := countRows(t, db, tbl); n != 0 {
					t.Fatalf("%s rows = %d, want 0", tbl, n)
				}
			}
			claimFaultHook = nil
			if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
				t.Fatalf("retry: %v", err)
			}
			for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
				if n := countRows(t, db, tbl); n != 1 {
					t.Fatalf("%s rows after retry = %d, want 1", tbl, n)
				}
			}
		})
	}
	t.Run("before_idempotency_insert", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		injected := errors.New("injected failure before idempotency insert")
		idempotencyBeforeInsertHook = func() error { return injected }
		if _, err := WriteCollectionClaim(ctx, db, req); !errors.Is(err, injected) {
			t.Fatalf("err = %v, want injected", err)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 0 {
				t.Fatalf("%s rows = %d, want 0", tbl, n)
			}
		}
		idempotencyBeforeInsertHook = nil
		if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
			t.Fatalf("retry: %v", err)
		}
	})
}

// ---------------------------------------------------------------------------
// T-CX-28 / T-C31: new_pending single transaction ordering, rollback, replay
// ---------------------------------------------------------------------------

func TestClaimNewPendingSingleTransactionOrderingRollbackAndReplay(t *testing.T) {
	ctx := context.Background()
	t.Run("ordering and success", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "旧候选", 2020, "confirmed", 0)
		// Remove the artist so a new artist row is created in the same tx.
		mustExec(t, db, `DELETE FROM release_artists WHERE release_id = ?`, fixtureRelease1ID)
		mustExec(t, db, `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
		mustExec(t, db, `DELETE FROM artists WHERE id = ?`, fixtureArtistID)
		req := newPendingClaimRequest("", "ordering")
		resetClaimSeams(t)
		var trace []string
		claimTraceHook = func(query string, args []any) { trace = append(trace, query) }
		res, err := WriteCollectionClaim(ctx, db, req)
		if err != nil {
			t.Fatalf("new pending write: %v", err)
		}
		if res.ReleaseID == "" || res.CollectionItemID == "" || res.AuditID == "" || res.ReleaseStatus != "pending_confirmation" {
			t.Fatalf("result = %+v", res)
		}
		idx := func(prefix string) int {
			for i, q := range trace {
				if strings.HasPrefix(q, prefix) {
					return i
				}
			}
			return -1
		}
		artistI := idx("INSERT INTO artists")
		releaseI := idx("INSERT INTO releases")
		linkI := idx("INSERT INTO release_artists")
		countI := idx("SELECT COUNT(*) FROM collection_items WHERE release_id = ? AND kind = ?")
		itemI := idx("INSERT INTO collection_items")
		readbackI := idx("SELECT release_id, kind FROM collection_items WHERE id = ?")
		auditI := idx("INSERT INTO collection_claim_decisions")
		idemI := idx("INSERT INTO idempotency_keys")
		if artistI < 0 || releaseI < 0 || linkI < 0 || countI < 0 || itemI < 0 || readbackI < 0 || auditI < 0 || idemI < 0 {
			t.Fatalf("missing expected SQL in trace:\n%s", strings.Join(trace, "\n"))
		}
		if !(artistI < releaseI && releaseI < linkI && linkI < countI && countI < itemI && itemI < readbackI && readbackI < auditI && auditI < idemI) {
			t.Fatalf("unexpected transaction order:\nartist=%d release=%d link=%d count=%d item=%d readback=%d audit=%d idem=%d\n%s",
				artistI, releaseI, linkI, countI, itemI, readbackI, auditI, idemI, strings.Join(trace, "\n"))
		}
		for _, tbl := range []string{"artists", "releases", "release_artists", "collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 1 {
				t.Fatalf("%s rows = %d, want 1", tbl, n)
			}
		}
		// Replay does not create a second release/artist/item/audit.
		replay, err := WriteCollectionClaim(ctx, db, req)
		if err != nil || !replay.Replayed || replay.CollectionItemID != res.CollectionItemID {
			t.Fatalf("replay = %+v err=%v", replay, err)
		}
		for _, tbl := range []string{"artists", "releases", "release_artists", "collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 1 {
				t.Fatalf("%s rows after replay = %d, want 1", tbl, n)
			}
		}
	})

	failureStages := []string{"after_artist", "after_release", "after_release_artists", "after_item", "before_audit", "after_audit"}
	for _, stage := range failureStages {
		t.Run("rollback_"+stage, func(t *testing.T) {
			db, _ := openFixtureDB(t)
			req := newPendingClaimRequest("", "rollback-"+stage)
			resetClaimSeams(t)
			injected := errors.New("injected " + stage)
			claimFaultHook = func(s string) error {
				if s == stage {
					return injected
				}
				return nil
			}
			if _, err := WriteCollectionClaim(ctx, db, req); !errors.Is(err, injected) {
				t.Fatalf("err = %v, want injected", err)
			}
			for _, tbl := range []string{"artists", "releases", "release_artists", "collection_items", "collection_claim_decisions", "idempotency_keys"} {
				if n := countRows(t, db, tbl); n != 0 {
					t.Fatalf("%s rows after rollback = %d, want 0 (orphan directory row?)", tbl, n)
				}
			}
			if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
				t.Fatalf("integrity_check = %q", got)
			}
			claimFaultHook = nil
			if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
				t.Fatalf("retry: %v", err)
			}
			for _, tbl := range []string{"artists", "releases", "release_artists", "collection_items", "collection_claim_decisions", "idempotency_keys"} {
				if n := countRows(t, db, tbl); n != 1 {
					t.Fatalf("%s after retry = %d", tbl, n)
				}
			}
		})
	}

	t.Run("count_check_mismatch_rolls_back_new_directory_rows", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		req := newPendingClaimRequest("", "count-mismatch")
		resetClaimSeams(t)
		claimCountOverrideHook = func(int) int { return 1 }
		if _, err := WriteCollectionClaim(ctx, db, req); !errors.Is(err, ErrClaimCountStale) {
			t.Fatalf("err = %v, want ErrClaimCountStale", err)
		}
		for _, tbl := range []string{"artists", "releases", "release_artists", "collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 0 {
				t.Fatalf("%s rows after count failure = %d", tbl, n)
			}
		}
	})

	t.Run("replay_after_restart_does_not_create_second_release", func(t *testing.T) {
		db, path := openFixtureDB(t)
		// Existing artist matched: no new artist is created.
		seedClaimStorage(t, db, fixtureRelease1ID, "旧候选", 2020, "confirmed", 0)
		mustExec(t, db, `DELETE FROM release_artists WHERE release_id = ?`, fixtureRelease1ID)
		mustExec(t, db, `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
		req := newPendingClaimRequest(fixtureArtistID, "restart")
		res, err := WriteCollectionClaim(ctx, db, req)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		db2, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
		defer db2.Close()
		replay, err := WriteCollectionClaim(ctx, db2, req)
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if !replay.Replayed || replay.CollectionItemID != res.CollectionItemID {
			t.Fatalf("replay = %+v", replay)
		}
		if n := countRows(t, db2, "releases"); n != 1 {
			t.Fatalf("releases = %d, want 1", n)
		}
		if n := countRows(t, db2, "collection_items"); n != 1 {
			t.Fatalf("items = %d", n)
		}
	})
}

// ---------------------------------------------------------------------------
// T-CX-21 / T-C28: strict COMMIT-outcome classification
// ---------------------------------------------------------------------------

func TestClaimIdempotencyCommitFailureAndCrossRestartRetry(t *testing.T) {
	ctx := context.Background()

	t.Run("committed_but_error_is_verified_as_target_and_replayed_after_restart", func(t *testing.T) {
		db, path := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		commitErr := errors.New("injected post-commit error")
		var verifyCtxOK bool
		var deadlineDelta time.Duration
		idempotencyCommitHook = func(conn *sql.Conn) error {
			if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
				return err
			}
			return commitErr
		}
		idempotencyVerifyQueryHook = func(ctx context.Context, query string) error {
			verifyCtxOK = ctx.Err() == nil
			if dl, ok := ctx.Deadline(); ok {
				deadlineDelta = time.Until(dl)
			}
			return nil
		}
		res, err := WriteCollectionClaim(ctx, db, req)
		if err != nil {
			t.Fatalf("expected target state success, got %v", err)
		}
		if res.Replayed || res.CollectionItemID == "" || res.AuditID == "" {
			t.Fatalf("result = %+v", res)
		}
		if !verifyCtxOK {
			t.Fatal("verification context was not live")
		}
		if deadlineDelta <= 3*time.Second || deadlineDelta > 6*time.Second {
			t.Fatalf("verification deadline delta = %v, want ~5s", deadlineDelta)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 1 {
				t.Fatalf("%s rows = %d, want 1", tbl, n)
			}
		}
		// Cross-restart retry replays original IDs.
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		db2, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
		defer db2.Close()
		idempotencyCommitHook = nil
		idempotencyVerifyQueryHook = nil
		replay, err := WriteCollectionClaim(ctx, db2, req)
		if err != nil || !replay.Replayed || replay.CollectionItemID != res.CollectionItemID {
			t.Fatalf("replay = %+v err=%v", replay, err)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db2, tbl); n != 1 {
				t.Fatalf("%s rows after replay = %d, want 1", tbl, n)
			}
		}
	})

	t.Run("verified_prestate_returns_wrapped_commit_error_and_retry_writes_once", func(t *testing.T) {
		db, path := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		commitErr := errors.New("injected commit failure")
		idempotencyCommitHook = func(*sql.Conn) error { return commitErr }
		_, err := WriteCollectionClaim(ctx, db, req)
		if err == nil {
			t.Fatal("expected error for verified pre-state")
		}
		if errors.Is(err, ErrIdempotencyOutcomeUnknown) || errors.Is(err, ErrIdempotencyConflict) {
			t.Fatalf("pre-state must not be unknown/conflict: %v", err)
		}
		if !errors.Is(err, commitErr) {
			t.Fatalf("error %v does not wrap commit error", err)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db, tbl); n != 0 {
				t.Fatalf("%s rows = %d, want 0", tbl, n)
			}
		}
		idempotencyCommitHook = nil
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		db2, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
		defer db2.Close()
		res, err := WriteCollectionClaim(ctx, db2, req)
		if err != nil || res.Replayed {
			t.Fatalf("retry = %+v err=%v", res, err)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db2, tbl); n != 1 {
				t.Fatalf("%s rows after retry = %d, want 1", tbl, n)
			}
		}
	})

	t.Run("verification_query_error_yields_unknown_and_no_auto_repair", func(t *testing.T) {
		db, path := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		// Commit real state first? Use hook that commits then returns error,
		// while verification query fails (simulating timeout/BUSY).
		idempotencyCommitHook = func(conn *sql.Conn) error {
			if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
				return err
			}
			return errors.New("injected commit failure after commit")
		}
		idempotencyVerifyQueryHook = func(ctx context.Context, query string) error {
			return errors.New("SQLITE_BUSY: injected verification failure")
		}
		_, err := WriteCollectionClaim(ctx, db, req)
		if !errors.Is(err, ErrIdempotencyOutcomeUnknown) {
			t.Fatalf("err = %v, want ErrIdempotencyOutcomeUnknown", err)
		}
		if n := countRows(t, db, "collection_items"); n != 1 {
			t.Fatalf("committed state was repaired/rolled back unexpectedly: items=%d", n)
		}
		if n := countRows(t, db, "collection_claim_decisions"); n != 1 {
			t.Fatalf("audit = %d", n)
		}
		// Retry same proposal after checking is safe and replays exactly once.
		idempotencyCommitHook = nil
		idempotencyVerifyQueryHook = nil
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		db2, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
		defer db2.Close()
		replay, err := WriteCollectionClaim(ctx, db2, req)
		if err != nil || !replay.Replayed {
			t.Fatalf("replay after unknown = %+v err=%v", replay, err)
		}
		for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
			if n := countRows(t, db2, tbl); n != 1 {
				t.Fatalf("%s rows after retry = %d, want 1", tbl, n)
			}
		}
	})

	t.Run("cancelled_caller_context_still_verifies_with_detached_context", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		resetClaimSeams(t)
		callCtx, cancel := context.WithCancel(ctx)
		t.Cleanup(cancel)
		idempotencyCommitHook = func(*sql.Conn) error {
			cancel()
			return context.Canceled
		}
		idempotencyVerifyQueryHook = func(ctx context.Context, query string) error {
			if ctx.Err() != nil {
				return fmt.Errorf("verify context unexpectedly cancelled: %w", ctx.Err())
			}
			if _, ok := ctx.Deadline(); !ok {
				return errors.New("verify context has no deadline")
			}
			return nil
		}
		_, err := WriteCollectionClaim(callCtx, db, req)
		if err == nil {
			t.Fatal("expected pre-state error after cancelled commit")
		}
		if errors.Is(err, ErrIdempotencyOutcomeUnknown) {
			t.Fatalf("verification should succeed despite cancelled caller context: %v", err)
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want wrapped context.Canceled", err)
		}
	})
}

// Direct contradiction-matrix tests for the strict verifier (④–⑧ + errors).
func TestClaimOutcomeContradictionMatrix(t *testing.T) {
	ctx := context.Background()
	seed := func(t *testing.T) (*sql.DB, ClaimWriteRequest, *claimOutcomeCheck) {
		t.Helper()
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
		req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		check := &claimOutcomeCheck{
			req:            req,
			itemID:         "item-1",
			auditID:        "audit-1",
			releaseID:      fixtureRelease1ID,
			artistID:       fixtureArtistID,
			expectedTitle:  "再想想",
			expectedYear:   2026,
			expectedStatus: "confirmed",
		}
		return db, req, check
	}
	idemReq := func(req ClaimWriteRequest) IdempotencyRequest {
		return IdempotencyRequest{Scope: ClaimIdempotencyScope, Key: req.Claim.ClaimID, RequestHash: req.RequestHash}
	}
	checkUnknown := func(t *testing.T, db *sql.DB, req ClaimWriteRequest, check *claimOutcomeCheck, wantDetail string) {
		t.Helper()
		class, _, detail := check.checkIdempotencyOutcome(ctx, db, idemReq(req), idempotencyWritten{})
		if class != outcomeUnknown {
			t.Fatalf("class = %v detail=%q, want outcomeUnknown", class, detail)
		}
		if wantDetail != "" && !strings.Contains(detail, wantDetail) {
			t.Fatalf("detail = %q, want substring %q", detail, wantDetail)
		}
	}
	responseJSON := `{"collection_item_id":"item-1","audit_id":"audit-1","release_id":"` + fixtureRelease1ID + `","release_status":"confirmed","claim_id":"` + "" + `","proposal_id":""}`

	t.Run("idempotency row exists but item missing", func(t *testing.T) {
		db, req, check := seed(t)
		resp := fmt.Sprintf(`{"collection_item_id":"item-1","audit_id":"audit-1","release_id":"%s","release_status":"confirmed","claim_id":"%s","proposal_id":"%s"}`,
			fixtureRelease1ID, req.Claim.ClaimID, req.ProposalID)
		mustExec(t, db, `INSERT INTO idempotency_keys (scope,key,request_hash,response_json,entity_id,created_at) VALUES (?,?,?,?,?,?)`,
			ClaimIdempotencyScope, req.Claim.ClaimID, req.RequestHash, resp, "item-1", fixtureTimestamp)
		checkUnknown(t, db, req, check, "missing")
	})

	t.Run("idempotency row different request hash", func(t *testing.T) {
		db, req, check := seed(t)
		mustExec(t, db, `INSERT INTO idempotency_keys (scope,key,request_hash,response_json,entity_id,created_at) VALUES (?,?,?,?,?,?)`,
			ClaimIdempotencyScope, req.Claim.ClaimID, claimHex("other"), "{}", "item-1", fixtureTimestamp)
		checkUnknown(t, db, req, check, "different request_hash")
	})

	t.Run("idempotency missing but audit row exists", func(t *testing.T) {
		db, req, check := seed(t)
		// Create a valid item+audit without idempotency row.
		mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES ('item-1', ?, 'physical', 1, ?, ?)`,
			fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		ev := validEvidenceForTest(t, req)
		insertClaimAuditRow(t, db, "audit-1", "item-1", fixtureRelease1ID, req, ev, 0, nil)
		checkUnknown(t, db, req, check, "audit row")
	})

	t.Run("new_pending half directory state", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedClaimStorage(t, db, fixtureRelease1ID, "旧候选", 2020, "confirmed", 0)
		mustExec(t, db, `DELETE FROM release_artists WHERE release_id = ?`, fixtureRelease1ID)
		mustExec(t, db, `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
		req := newPendingClaimRequest(fixtureArtistID, "half")
		check := &claimOutcomeCheck{
			req:            req,
			itemID:         "item-new",
			auditID:        "audit-new",
			releaseID:      "release-new",
			artistID:       fixtureArtistID,
			expectedTitle:  req.AlbumTitle,
			expectedYear:   2026,
			expectedStatus: "pending_confirmation",
		}
		// Only a release row exists (no item/audit/idem) -> partial directory.
		mustExec(t, db, `INSERT INTO releases (id, title, release_year, year_precision, status, notes, version, created_at, updated_at)
			VALUES ('release-new', ?, 2026, 'unknown', 'pending_confirmation', 'r003b:new_pending', 1, ?, ?)`,
			req.AlbumTitle, fixtureTimestamp, fixtureTimestamp)
		checkUnknown(t, db, req, check, "partial directory")
	})

	t.Run("item kind disagrees with claim", func(t *testing.T) {
		db, req, check := seed(t)
		resp := fmt.Sprintf(`{"collection_item_id":"item-1","audit_id":"audit-1","release_id":"%s","release_status":"confirmed","claim_id":"%s","proposal_id":"%s"}`,
			fixtureRelease1ID, req.Claim.ClaimID, req.ProposalID)
		mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES ('item-1', ?, 'digital', 1, ?, ?)`,
			fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		mustExec(t, db, `INSERT INTO idempotency_keys (scope,key,request_hash,response_json,entity_id,created_at) VALUES (?,?,?,?,?,?)`,
			ClaimIdempotencyScope, req.Claim.ClaimID, req.RequestHash, resp, "item-1", fixtureTimestamp)
		// Add a matching-digital audit row so the only inconsistency is item vs
		// claim: claim_kind=digital matches item kind digital, but the claim
		// block says physical.
		auditReq := req
		auditClaim := req.Claim
		auditClaim.Kind = core.ClaimKindDigital
		auditReq.Claim = auditClaim
		ev := validEvidenceForTest(t, req)
		insertClaimAuditRow(t, db, "audit-1", "item-1", fixtureRelease1ID, auditReq, ev, 0, nil)
		checkUnknown(t, db, req, check, "mismatch")
	})

	_ = responseJSON
}

func validEvidenceForTest(t *testing.T, req ClaimWriteRequest) string {
	t.Helper()
	ev := map[string]any{
		"schema": "evidence/v1",
		"claim": map[string]any{
			"claim_id": req.Claim.ClaimID, "kind": req.Claim.Kind, "intent": req.Claim.Intent,
			"existing_count": req.Claim.ExistingCountAtPlan, "claim_ordinal": req.Claim.ClaimOrdinal,
			"release_resolution": req.Claim.ReleaseResolution,
		},
		"proposal":       map[string]any{"proposal_id": req.ProposalID, "request_hash": req.RequestHash},
		"selection_mode": "auto_matched", "edition_evidence_level": "local_evidence_consistent",
		"local_tags": map[string]any{"title": "第一首", "artist": "宋冬野", "album": "再想想", "date": "2026-01-02", "track": "1/2"},
		"release_snapshot": map[string]any{
			"id": req.ExistingReleaseID, "title": req.ExpectedReleaseTitle, "release_year": req.ExpectedReleaseYear,
			"status": req.ExpectedReleaseStatus, "label": nil, "catalog_number": nil, "barcode": nil,
			"country": nil, "format": nil, "credited_names": []string{"宋冬野"},
		},
		"ignored_candidates": []any{},
		"year_mismatch":      map[string]any{"overridden": false, "local_year": 2026, "release_year": req.ExpectedReleaseYear, "reason": nil},
		"source": map[string]any{
			"album_basename": "album-dir",
			"files":          []map[string]any{{"file_name": "01.m4a", "sha256": claimHex("audio-1")}},
		},
	}
	data, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal evidence: %v", err)
	}
	if err := ValidateEvidenceV1(data); err != nil {
		t.Fatalf("validEvidenceForTest invalid: %v\n%s", err, data)
	}
	return string(data)
}

func insertClaimAuditRow(t *testing.T, db *sql.DB, auditID, itemID, releaseID string, req ClaimWriteRequest, evidence string, overridden int, reason any) {
	t.Helper()
	mustExec(t, db, `INSERT INTO collection_claim_decisions
		(id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent, existing_count, claim_ordinal,
		 release_resolution, edition_evidence_level, year_mismatch_overridden, mismatch_reason, decided_by, decided_at, evidence_json, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'owner-cli', ?, ?, NULL, ?)`,
		auditID, itemID, releaseID, req.Claim.ClaimID, req.ProposalID, req.RequestHash, req.Claim.Kind, req.Claim.Intent,
		req.Claim.ExistingCountAtPlan, req.Claim.ClaimOrdinal, req.Claim.ReleaseResolution, "local_evidence_consistent",
		overridden, reason, fixtureTimestamp, evidence, fixtureTimestamp)
}

// ---------------------------------------------------------------------------
// T-CX-22 / T-CX-23 / T-CX-04: evidence/v1 validation and path redaction
// ---------------------------------------------------------------------------

func TestClaimAuditEvidenceV1ShapeAndValidation(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
	if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
		t.Fatalf("write: %v", err)
	}
	evidence := queryString(t, db, `SELECT evidence_json FROM collection_claim_decisions`)
	if err := ValidateEvidenceV1([]byte(evidence)); err != nil {
		t.Fatalf("stored evidence invalid: %v", err)
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(evidence), &ev); err != nil {
		t.Fatalf("unmarshal evidence: %v", err)
	}
	for _, key := range evidenceTopKeys {
		if _, ok := ev[key]; !ok {
			t.Fatalf("evidence missing top key %q", key)
		}
	}
	if len(ev) != 10 {
		t.Fatalf("top-level keys = %d, want 10", len(ev))
	}
	if ev["schema"] != "evidence/v1" || ev["selection_mode"] != "auto_matched" || ev["edition_evidence_level"] != "local_evidence_consistent" {
		t.Fatalf("evidence mapping = %s", evidence)
	}

	// Negative matrix: malformed JSON, non-object, missing/unknown keys,
	// invalid enums, null ignored_candidates, path leaks.
	negative := map[string]string{
		"invalid json":    `{not json`,
		"array":           `[]`,
		"string":          `"x"`,
		"number":          `1`,
		"null":            `null`,
		"empty object":    `{}`,
		"unknown top":     `{"schema":"evidence/v1","extra":1}`,
		"null candidates": strings.Replace(evidence, `"ignored_candidates":[]`, `"ignored_candidates":null`, 1),
		"bad selection":   strings.Replace(evidence, `"selection_mode":"auto_matched"`, `"selection_mode":"weird"`, 1),
		"bad level":       strings.Replace(evidence, `"local_evidence_consistent"`, `"weird"`, 1),
		"bad kind":        strings.Replace(evidence, `"kind":"physical"`, `"kind":"vinyl"`, 1),
		"bad intent":      strings.Replace(evidence, `"intent":"initial"`, `"intent":"second"`, 1),
		"bad resolution":  strings.Replace(evidence, `"release_resolution":"existing_confirmed"`, `"release_resolution":"bad"`, 1),
		"file slash":      strings.Replace(evidence, `"file_name":"01.m4a"`, `"file_name":"a/01.m4a"`, 1),
		"file dotdot":     strings.Replace(evidence, `"file_name":"01.m4a"`, `"file_name":"../01.m4a"`, 1),
		"basename home":   strings.Replace(evidence, `"album_basename":"album-dir"`, `"album_basename":"/home/user/album"`, 1),
		"basename slash":  strings.Replace(evidence, `"album_basename":"album-dir"`, `"album_basename":"a/b"`, 1),
		"basename dotdot": strings.Replace(evidence, `"album_basename":"album-dir"`, `"album_basename":".."`, 1),
		"bad sha":         strings.Replace(evidence, `"sha256":"`+claimHex("audio-1")+`"`, `"sha256":"abc"`, 1),
		"extra nested":    strings.Replace(evidence, `"claim":{`, `"claim":{"sneaky":1,`, 1),
		"year range":      strings.Replace(evidence, `"release_year":2026`, `"release_year":99`, 1),
	}
	for name, bad := range negative {
		if err := ValidateEvidenceV1([]byte(bad)); err == nil {
			t.Fatalf("negative evidence %q accepted:\n%s", name, bad)
		}
	}
	// Delete each top-level key once (using raw JSON rewrite).
	for _, key := range evidenceTopKeys {
		var m map[string]json.RawMessage
		_ = json.Unmarshal([]byte(evidence), &m)
		delete(m, key)
		data, _ := json.Marshal(m)
		if err := ValidateEvidenceV1(data); err == nil {
			t.Fatalf("evidence missing top key %q accepted", key)
		}
	}

	// SQL CHECK fallback: direct inserts of invalid/non-object evidence fail.
	badEvidence := []string{`{bad`, `[]`, `"str"`, `123`, `null`, ``}
	for i, evBad := range badEvidence {
		reqB := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
		_ = reqB
		itemID := fmt.Sprintf("ev-item-%d", i)
		mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, 'physical', 1, ?, ?)`,
			itemID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
		auditID := fmt.Sprintf("ev-audit-%d", i)
		claimID := fmt.Sprintf("clm_%016x", 9000+i)
		_, err := db.Exec(`INSERT INTO collection_claim_decisions
			(id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent, existing_count, claim_ordinal,
			 release_resolution, edition_evidence_level, year_mismatch_overridden, mismatch_reason, decided_by, decided_at, evidence_json, notes, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 'physical', 'initial', 0, 1, 'existing_confirmed', 'local_evidence_consistent', 0, NULL, 'owner-cli', ?, ?, NULL, ?)`,
			auditID, itemID, fixtureRelease1ID, claimID, "prp_"+claimID, claimHex("hash-"+claimID), fixtureTimestamp, evBad, fixtureTimestamp)
		if err == nil {
			t.Fatalf("SQL accepted invalid evidence_json %q", evBad)
		}
		if !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Fatalf("error for %q = %v, want CHECK constraint failed", evBad, err)
		}
	}
	if err := ValidateEvidenceV1([]byte(strings.Replace(evidence, `"album_basename":"album-dir"`, `"album_basename":"home-user-album"`, 1))); err != nil {
		t.Fatalf("sanitized evidence rejected: %v", err)
	}
	// Positive path-redaction assertion for all stored evidence rows.
	if strings.Contains(evidence, "/home") || strings.Contains(evidence, "/tmp") || strings.Contains(evidence, req.AlbumBasename+"/") {
		t.Fatalf("stored evidence leaked path: %s", evidence)
	}
	// Build path negatives reject before insert (zero write).
	for _, bad := range []ClaimWriteRequest{
		func() ClaimWriteRequest {
			r := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
			r.AlbumBasename = "/home/user/album"
			return r
		}(),
		func() ClaimWriteRequest {
			r := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
			r.Sources = []ClaimSourceFile{{FileName: "../01.m4a", SHA256: claimHex("x")}}
			return r
		}(),
		func() ClaimWriteRequest {
			r := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
			r.Sources = []ClaimSourceFile{{FileName: "sub/01.m4a", SHA256: claimHex("x")}}
			return r
		}(),
	} {
		if _, err := WriteCollectionClaim(ctx, db, bad); !errors.Is(err, ErrClaimInvalid) {
			t.Fatalf("unsafe evidence request err = %v, want ErrClaimInvalid", err)
		}
	}
}

// ---------------------------------------------------------------------------
// T-CX-17: audit / item / release delete protections + append-only
// ---------------------------------------------------------------------------

func TestClaimAuditAndItemDeleteProtection(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
	if _, err := WriteCollectionClaim(ctx, db, req); err != nil {
		t.Fatalf("write: %v", err)
	}
	mustFailExec(t, db, "collection_claim_decisions is append-only",
		`UPDATE collection_claim_decisions SET notes = 'tampered'`)
	mustFailExec(t, db, "collection_claim_decisions is append-only",
		`DELETE FROM collection_claim_decisions`)
	// FK RESTRICT: deleting the item referenced by the audit row fails.
	itemID := queryString(t, db, `SELECT id FROM collection_items`)
	mustFailExec(t, db, "FOREIGN KEY constraint failed", `DELETE FROM collection_items WHERE id = ?`, itemID)
	// FK RESTRICT: deleting the release referenced by items/audit fails.
	mustFailExec(t, db, "FOREIGN KEY constraint failed", `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity_check = %q", got)
	}
	if n := countRows(t, db, "collection_claim_decisions"); n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
}

// ---------------------------------------------------------------------------
// T-CX-19: 002 consistency trigger direct SQL negatives/positives
// ---------------------------------------------------------------------------

func TestMigration002ClaimDecisionItemConsistencyTrigger(t *testing.T) {
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	seedClaimStorage(t, db, fixtureRelease2ID, "另一张", 2026, "confirmed", 0)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
	if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger'`); n != 19 {
		t.Fatalf("trigger count = %d, want 19", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='trg_collection_claim_decisions_item_consistency'`); n != 1 {
		t.Fatal("consistency trigger missing")
	}
	req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
	ev := validEvidenceForTest(t, req)
	baseClaimID := nextClaimID()
	insertAudit := func(auditID, itemID, releaseID, kind string) error {
		claimReq := req
		claimReq.Claim.ClaimID = baseClaimID
		claimReq.Claim.Kind = kind
		claimReq.ProposalID = "prp_" + claimHex(baseClaimID)[:16]
		_, err := db.Exec(`INSERT INTO collection_claim_decisions
			(id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent, existing_count, claim_ordinal,
			 release_resolution, edition_evidence_level, year_mismatch_overridden, mismatch_reason, decided_by, decided_at, evidence_json, notes, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'initial', 0, 1, 'existing_confirmed', 'local_evidence_consistent', 0, NULL, 'owner-cli', ?, ?, NULL, ?)`,
			auditID, itemID, releaseID, claimReq.Claim.ClaimID, claimReq.ProposalID, claimReq.RequestHash, kind,
			fixtureTimestamp, ev, fixtureTimestamp)
		return err
	}
	if err := insertAudit("audit-wrong-release", fixtureItem1ID, fixtureRelease2ID, "physical"); err == nil || !strings.Contains(err.Error(), "must match its collection_items row") {
		t.Fatalf("wrong release err = %v", err)
	}
	if err := insertAudit("audit-wrong-kind", fixtureItem1ID, fixtureRelease1ID, "digital"); err == nil || !strings.Contains(err.Error(), "must match its collection_items row") {
		t.Fatalf("wrong kind err = %v", err)
	}
	if err := insertAudit("audit-missing-item", "does-not-exist", fixtureRelease1ID, "physical"); err == nil {
		t.Fatal("missing item audit insert succeeded")
	}
	if n := countRows(t, db, "collection_claim_decisions"); n != 0 {
		t.Fatalf("audit rows after negative inserts = %d, want 0", n)
	}
	if err := insertAudit("audit-ok", fixtureItem1ID, fixtureRelease1ID, "physical"); err != nil {
		t.Fatalf("matching audit insert: %v", err)
	}
	if n := countRows(t, db, "collection_claim_decisions"); n != 1 {
		t.Fatalf("audit rows after positive insert = %d, want 1", n)
	}
}

// ---------------------------------------------------------------------------
// Concurrency / idempotency storage tests (-race / -count=100)
// ---------------------------------------------------------------------------

func TestClaimConcurrentSameKeyStorage(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	req := existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0)
	const n = 8
	start := make(chan struct{})
	type out struct {
		res ClaimWriteResult
		err error
	}
	results := make(chan out, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r, err := WriteCollectionClaim(ctx, db, req)
			results <- out{r, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	wrote, replayed := 0, 0
	var first ClaimWriteResult
	for r := range results {
		if r.err != nil {
			t.Fatalf("concurrent claim error: %v", r.err)
		}
		if r.res.Replayed {
			replayed++
		} else {
			wrote++
			first = r.res
		}
	}
	if wrote != 1 || replayed != n-1 {
		t.Fatalf("wrote=%d replayed=%d, want 1/%d", wrote, replayed, n-1)
	}
	for r := range results {
		_ = r
	}
	for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
		if c := countRows(t, db, tbl); c != 1 {
			t.Fatalf("%s rows = %d, want 1", tbl, c)
		}
	}
	if first.CollectionItemID == "" {
		t.Fatal("missing winner result")
	}
}

func TestClaimConcurrentDistinctClaimsStorage(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	const n = 4
	reqs := make([]ClaimWriteRequest, 0, n)
	for i := 0; i < n; i++ {
		reqs = append(reqs, existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0))
	}
	start := make(chan struct{})
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for _, req := range reqs {
		wg.Add(1)
		go func(req ClaimWriteRequest) {
			defer wg.Done()
			<-start
			_, err := WriteCollectionClaim(ctx, db, req)
			errs <- err
		}(req)
	}
	close(start)
	wg.Wait()
	close(errs)
	success, stale := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrClaimCountStale):
			stale++
		default:
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if success != 1 || stale != n-1 {
		t.Fatalf("success=%d stale=%d, want 1/%d", success, stale, n-1)
	}
	for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
		if c := countRows(t, db, tbl); c != 1 {
			t.Fatalf("%s rows = %d, want 1", tbl, c)
		}
	}
}

func TestClaimConcurrentDifferentReleasesStorage(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedClaimStorage(t, db, fixtureRelease1ID, "再想想", 2026, "confirmed", 0)
	seedClaimStorage(t, db, fixtureRelease2ID, "另一张", 2026, "confirmed", 0)
	reqs := []ClaimWriteRequest{
		existingClaimRequest(t, db, fixtureRelease1ID, "physical", 0),
		existingClaimRequest(t, db, fixtureRelease2ID, "physical", 0),
	}
	start := make(chan struct{})
	errs := make(chan error, len(reqs))
	var wg sync.WaitGroup
	for _, req := range reqs {
		wg.Add(1)
		go func(req ClaimWriteRequest) {
			defer wg.Done()
			<-start
			_, err := WriteCollectionClaim(ctx, db, req)
			errs <- err
		}(req)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("different release concurrent error: %v", err)
		}
	}
	for _, tbl := range []string{"collection_items", "collection_claim_decisions", "idempotency_keys"} {
		if c := countRows(t, db, tbl); c != 2 {
			t.Fatalf("%s rows = %d, want 2", tbl, c)
		}
	}
}

// Ensure helper imports used even if individual tests change.
var _ = filepath.Join
