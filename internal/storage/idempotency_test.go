package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func insertArtistCallback(id, name, response string, calls *atomic.Int32, delay time.Duration) IdempotentWriteFunc {
	return func(ctx context.Context, tx DBTX) (string, *string, error) {
		if calls != nil {
			calls.Add(1)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO artists (id, canonical_name, version, created_at, updated_at)
			 VALUES (?, ?, 1, ?, ?)`,
			id, name, fixtureTimestamp, fixtureTimestamp); err != nil {
			return "", nil, err
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		entityID := id
		return response, &entityID, nil
	}
}

// T1: crash after the business INSERT and before COMMIT. The subprocess exits
// without committing; reopening must show neither the business row nor the
// idempotency row, and a retry must create exactly one entity.
func TestT1CrashBeforeCommit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "musiclib.db")

	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close before crash helper: %v", err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestT1CrashHelperProcess$")
	cmd.Env = append(os.Environ(),
		"MUSICLIB_T1_CRASH_HELPER=1",
		"MUSICLIB_T1_DB="+path,
	)
	out, runErr := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != 42 {
		t.Fatalf("crash helper: err=%v exit=%v output=%s", runErr, exitErr, out)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open after simulated crash: %v", err)
	}
	defer reopened.Close()
	if got := queryInt(t, reopened, `SELECT COUNT(*) FROM artists`); got != 0 {
		t.Fatalf("artists after crash = %d, want 0", got)
	}
	if got := queryInt(t, reopened, `SELECT COUNT(*) FROM idempotency_keys`); got != 0 {
		t.Fatalf("idempotency_keys after crash = %d, want 0", got)
	}

	req := IdempotencyRequest{Scope: "CreateArtist", Key: "t1-key", RequestHash: "t1-hash"}
	response := `{"artist_id":"` + fixtureArtistID + `"}`
	var calls atomic.Int32
	res, err := RunIdempotent(ctx, reopened, req, insertArtistCallback(fixtureArtistID, "Crash Artist", response, &calls, 0))
	if err != nil {
		t.Fatalf("retry after crash: %v", err)
	}
	if res.Replayed {
		t.Fatal("retry after crash was replayed; want a fresh write")
	}
	if calls.Load() != 1 {
		t.Fatalf("callback calls = %d, want 1", calls.Load())
	}
	if res.ResponseJSON != response {
		t.Fatalf("response = %q, want %q", res.ResponseJSON, response)
	}
	if res.EntityID == nil || *res.EntityID != fixtureArtistID {
		t.Fatalf("entity id = %v, want %q", res.EntityID, fixtureArtistID)
	}
	if got := queryInt(t, reopened, `SELECT COUNT(*) FROM artists WHERE id = ?`, fixtureArtistID); got != 1 {
		t.Fatalf("artists rows after retry = %d, want 1", got)
	}
	if got := queryInt(t, reopened, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency_keys rows after retry = %d, want 1", got)
	}
	if got := queryString(t, reopened, `SELECT request_hash FROM idempotency_keys WHERE scope = ? AND key = ?`, req.Scope, req.Key); got != req.RequestHash {
		t.Fatalf("stored request_hash = %q, want %q", got, req.RequestHash)
	}
	if got := queryString(t, reopened, `SELECT response_json FROM idempotency_keys WHERE scope = ? AND key = ?`, req.Scope, req.Key); got != response {
		t.Fatalf("stored response_json = %q, want %q", got, response)
	}
	if got := queryString(t, reopened, `SELECT entity_id FROM idempotency_keys WHERE scope = ? AND key = ?`, req.Scope, req.Key); got != fixtureArtistID {
		t.Fatalf("stored entity_id = %q, want %q", got, fixtureArtistID)
	}
	if got := queryString(t, reopened, `SELECT created_at FROM idempotency_keys WHERE scope = ? AND key = ?`, req.Scope, req.Key); got == "" {
		t.Fatal("stored created_at is empty")
	}

	// Replaying the same request must not create a second entity.
	var replayCalls atomic.Int32
	res2, err := RunIdempotent(ctx, reopened, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		replayCalls.Add(1)
		return "", nil, errors.New("callback must not run on replay")
	})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !res2.Replayed || res2.ResponseJSON != response {
		t.Fatalf("replay = %+v, want Replayed=true response=%q", res2, response)
	}
	if res2.EntityID == nil || *res2.EntityID != fixtureArtistID {
		t.Fatalf("replay entity id = %v, want %q", res2.EntityID, fixtureArtistID)
	}
	if replayCalls.Load() != 0 {
		t.Fatalf("replay invoked callback %d times, want 0", replayCalls.Load())
	}
	if got := queryInt(t, reopened, `SELECT COUNT(*) FROM artists`); got != 1 {
		t.Fatalf("artists rows after replay = %d, want 1", got)
	}
	if got := queryInt(t, reopened, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency_keys rows after replay = %d, want 1", got)
	}
}

// TestT1CrashHelperProcess is the subprocess entry point for T1. It only runs
// when MUSICLIB_T1_CRASH_HELPER is set by TestT1CrashBeforeCommit.
func TestT1CrashHelperProcess(t *testing.T) {
	if os.Getenv("MUSICLIB_T1_CRASH_HELPER") != "1" {
		return
	}
	path := os.Getenv("MUSICLIB_T1_DB")
	ctx := context.Background()
	db, err := Open(ctx, path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper Open:", err)
		os.Exit(2)
	}
	req := IdempotencyRequest{Scope: "CreateArtist", Key: "t1-key", RequestHash: "t1-hash"}
	_, err = RunIdempotent(ctx, db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO artists (id, canonical_name, version, created_at, updated_at)
			 VALUES (?, ?, 1, ?, ?)`,
			fixtureArtistID, "Crash Artist", fixtureTimestamp, fixtureTimestamp); err != nil {
			fmt.Fprintln(os.Stderr, "helper insert:", err)
			os.Exit(3)
		}
		// Simulate an abrupt process crash after the business INSERT and
		// before COMMIT: exit without commit, rollback, or Close.
		os.Exit(42)
		return "", nil, nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper RunIdempotent:", err)
		os.Exit(4)
	}
	os.Exit(5)
}

// T2: business constraint failure rolls back everything, leaves no
// idempotency row, and a corrected retry succeeds.
func TestT2ConstraintFailureRollsBack(t *testing.T) {
	ctx := context.Background()

	t.Run("foreign key failure", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertRelease(t, db, fixtureRelease1ID, "Parent Release", 1997)

		req := IdempotencyRequest{Scope: "CreateCollectionItem", Key: "t2-fk", RequestHash: "t2-fk-bad"}
		_, err := RunIdempotent(ctx, db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
			// A valid earlier statement in the same transaction must also be
			// rolled back when a later statement fails.
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO artists (id, canonical_name, version, created_at, updated_at)
				 VALUES (?, ?, 1, ?, ?)`,
				fixtureArtistID, "Partial Artist", fixtureTimestamp, fixtureTimestamp); err != nil {
				return "", nil, err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at)
				 VALUES (?, ?, 'physical', 1, ?, ?)`,
				fixtureItem1ID, "missing-release-id", fixtureTimestamp, fixtureTimestamp); err != nil {
				return "", nil, err
			}
			entityID := fixtureItem1ID
			return `{"item_id":"` + fixtureItem1ID + `"}`, &entityID, nil
		})
		if err == nil {
			t.Fatal("expected FK constraint failure, got nil")
		}
		if !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			t.Fatalf("error = %v, want FOREIGN KEY constraint failure", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM artists`); got != 0 {
			t.Fatalf("artists after rollback = %d, want 0", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); got != 0 {
			t.Fatalf("collection_items after rollback = %d, want 0", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 0 {
			t.Fatalf("idempotency_keys after rollback = %d, want 0", got)
		}

		fixedReq := IdempotencyRequest{Scope: req.Scope, Key: req.Key, RequestHash: "t2-fk-fixed"}
		res, err := RunIdempotent(ctx, db, fixedReq, func(ctx context.Context, tx DBTX) (string, *string, error) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at)
				 VALUES (?, ?, 'physical', 1, ?, ?)`,
				fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp); err != nil {
				return "", nil, err
			}
			entityID := fixtureItem1ID
			return `{"item_id":"` + fixtureItem1ID + `"}`, &entityID, nil
		})
		if err != nil {
			t.Fatalf("corrected retry: %v", err)
		}
		if res.Replayed {
			t.Fatal("corrected retry was replayed, want fresh write")
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); got != 1 {
			t.Fatalf("collection_items after corrected retry = %d, want 1", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
			t.Fatalf("idempotency_keys after corrected retry = %d, want 1", got)
		}
		if got := queryString(t, db, `SELECT request_hash FROM idempotency_keys WHERE scope = ? AND key = ?`, req.Scope, req.Key); got != fixedReq.RequestHash {
			t.Fatalf("stored request_hash = %q, want %q", got, fixedReq.RequestHash)
		}
	})

	t.Run("check constraint failure", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		insertRelease(t, db, fixtureRelease1ID, "Parent Release", 1997)

		req := IdempotencyRequest{Scope: "CreateCollectionItem", Key: "t2-check", RequestHash: "t2-check-bad"}
		_, err := RunIdempotent(ctx, db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at)
				 VALUES (?, ?, 'invalid-kind', 1, ?, ?)`,
				fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp); err != nil {
				return "", nil, err
			}
			entityID := fixtureItem1ID
			return `{"item_id":"` + fixtureItem1ID + `"}`, &entityID, nil
		})
		if err == nil {
			t.Fatal("expected CHECK constraint failure, got nil")
		}
		if !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Fatalf("error = %v, want CHECK constraint failure", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); got != 0 {
			t.Fatalf("collection_items after rollback = %d, want 0", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 0 {
			t.Fatalf("idempotency_keys after rollback = %d, want 0", got)
		}

		fixedReq := IdempotencyRequest{Scope: req.Scope, Key: req.Key, RequestHash: "t2-check-fixed"}
		res, err := RunIdempotent(ctx, db, fixedReq, func(ctx context.Context, tx DBTX) (string, *string, error) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at)
				 VALUES (?, ?, 'digital', 1, ?, ?)`,
				fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp); err != nil {
				return "", nil, err
			}
			entityID := fixtureItem1ID
			return `{"item_id":"` + fixtureItem1ID + `"}`, &entityID, nil
		})
		if err != nil {
			t.Fatalf("corrected retry: %v", err)
		}
		if res.Replayed {
			t.Fatal("corrected retry was replayed, want fresh write")
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); got != 1 {
			t.Fatalf("collection_items after corrected retry = %d, want 1", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
			t.Fatalf("idempotency_keys after corrected retry = %d, want 1", got)
		}
	})
}

// T3: two goroutines with the same key and same hash produce exactly one
// entity and identical responses, with exactly one replayed result.
func TestT3ConcurrentSameKeySameHash(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, _ := openFixtureDB(t)

	req := IdempotencyRequest{Scope: "CreateArtist", Key: "t3-key", RequestHash: "t3-hash"}
	response := `{"artist_id":"` + fixtureArtistID + `"}`
	var calls atomic.Int32
	callback := insertArtistCallback(fixtureArtistID, "Concurrent Artist", response, &calls, 120*time.Millisecond)

	start := make(chan struct{})
	results := make([]IdempotencyResult, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = RunIdempotent(ctx, db, req, callback)
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d: %v", i, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("callback invocations = %d, want 1", calls.Load())
	}
	replayedCount := 0
	for i, res := range results {
		if res.Replayed {
			replayedCount++
		}
		if res.ResponseJSON != response {
			t.Fatalf("goroutine %d response = %q, want %q", i, res.ResponseJSON, response)
		}
		if res.EntityID == nil || *res.EntityID != fixtureArtistID {
			t.Fatalf("goroutine %d entity id = %v, want %q", i, res.EntityID, fixtureArtistID)
		}
	}
	if replayedCount != 1 {
		t.Fatalf("replayed results = %d, want exactly 1", replayedCount)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM artists`); got != 1 {
		t.Fatalf("artists rows = %d, want 1", got)
	}
	if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
		t.Fatalf("idempotency_keys rows = %d, want 1", got)
	}
}

// T4: same key with a different request hash returns ErrIdempotencyConflict
// and does not create new rows.
func TestT4SameKeyDifferentHashConflict(t *testing.T) {
	ctx := context.Background()

	t.Run("sequential", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		req1 := IdempotencyRequest{Scope: "CreateArtist", Key: "t4-key", RequestHash: "t4-hash-1"}
		response := `{"artist_id":"` + fixtureArtistID + `"}`
		var calls atomic.Int32
		res1, err := RunIdempotent(ctx, db, req1, insertArtistCallback(fixtureArtistID, "T4 Artist", response, &calls, 0))
		if err != nil {
			t.Fatalf("first RunIdempotent: %v", err)
		}
		if res1.Replayed {
			t.Fatal("first call was replayed, want fresh write")
		}

		req2 := IdempotencyRequest{Scope: req1.Scope, Key: req1.Key, RequestHash: "t4-hash-2"}
		var called atomic.Int32
		_, err = RunIdempotent(ctx, db, req2, func(ctx context.Context, tx DBTX) (string, *string, error) {
			called.Add(1)
			return "", nil, errors.New("callback must not run on conflict")
		})
		if !errors.Is(err, ErrIdempotencyConflict) {
			t.Fatalf("error = %v, want ErrIdempotencyConflict", err)
		}
		if called.Load() != 0 {
			t.Fatalf("conflict invoked callback %d times, want 0", called.Load())
		}
		if !strings.Contains(err.Error(), req2.Scope) || !strings.Contains(err.Error(), req2.Key) {
			t.Fatalf("conflict error %q should mention scope and key", err.Error())
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM artists`); got != 1 {
			t.Fatalf("artists rows after conflict = %d, want 1", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
			t.Fatalf("idempotency_keys rows after conflict = %d, want 1", got)
		}
		if got := queryString(t, db, `SELECT request_hash FROM idempotency_keys WHERE scope = ? AND key = ?`, req1.Scope, req1.Key); got != req1.RequestHash {
			t.Fatalf("stored request_hash = %q, want original %q", got, req1.RequestHash)
		}
		if got := queryString(t, db, `SELECT response_json FROM idempotency_keys WHERE scope = ? AND key = ?`, req1.Scope, req1.Key); got != response {
			t.Fatalf("stored response_json = %q, want original %q", got, response)
		}
	})

	t.Run("concurrent different hashes", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		db, _ := openFixtureDB(t)

		hashes := []string{"t4-concurrent-hash-a", "t4-concurrent-hash-b"}
		var calls atomic.Int32
		callback := insertArtistCallback(fixtureArtistID, "T4 Concurrent", `{"artist_id":"`+fixtureArtistID+`"}`, &calls, 120*time.Millisecond)
		start := make(chan struct{})
		errs := make([]error, 2)
		results := make([]IdempotencyResult, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				req := IdempotencyRequest{Scope: "CreateArtist", Key: "t4-concurrent", RequestHash: hashes[idx]}
				results[idx], errs[idx] = RunIdempotent(ctx, db, req, callback)
			}(i)
		}
		close(start)
		wg.Wait()

		successes, conflicts := 0, 0
		winnerHash := ""
		for i, err := range errs {
			switch {
			case err == nil:
				successes++
				winnerHash = hashes[i]
				if results[i].Replayed {
					t.Fatalf("winning goroutine %d unexpectedly replayed", i)
				}
			case errors.Is(err, ErrIdempotencyConflict):
				conflicts++
			default:
				t.Fatalf("goroutine %d unexpected error: %v", i, err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("successes=%d conflicts=%d, want 1 and 1", successes, conflicts)
		}
		if calls.Load() != 1 {
			t.Fatalf("callback invocations = %d, want 1", calls.Load())
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM artists`); got != 1 {
			t.Fatalf("artists rows = %d, want 1", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
			t.Fatalf("idempotency_keys rows = %d, want 1", got)
		}
		if got := queryString(t, db, `SELECT request_hash FROM idempotency_keys WHERE scope = 'CreateArtist' AND key = 't4-concurrent'`); got != winnerHash {
			t.Fatalf("stored request_hash = %q, want winner %q", got, winnerHash)
		}
	})
}

// T5: after closing and reopening the database, replaying the same key and
// hash returns the cached response without creating a new entity.
func TestT5CrossRestartReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "musiclib.db")
	req := IdempotencyRequest{Scope: "CreateArtist", Key: "t5-key", RequestHash: "t5-hash"}
	response := `{"artist_id":"` + fixtureArtistID + `"}`

	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	var calls atomic.Int32
	res1, err := RunIdempotent(ctx, db, req, insertArtistCallback(fixtureArtistID, "T5 Artist", response, &calls, 0))
	if err != nil {
		t.Fatalf("first RunIdempotent: %v", err)
	}
	if res1.Replayed {
		t.Fatal("first call was replayed, want fresh write")
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close before restart: %v", err)
	}

	for restart := 1; restart <= 2; restart++ {
		reopened, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("reopen %d: %v", restart, err)
		}
		var replayCalls atomic.Int32
		res, err := RunIdempotent(ctx, reopened, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
			replayCalls.Add(1)
			return "", nil, errors.New("callback must not run after restart replay")
		})
		if err != nil {
			reopened.Close()
			t.Fatalf("replay after restart %d: %v", restart, err)
		}
		if !res.Replayed {
			reopened.Close()
			t.Fatalf("restart %d: Replayed = false, want true", restart)
		}
		if res.ResponseJSON != response {
			reopened.Close()
			t.Fatalf("restart %d: response = %q, want %q", restart, res.ResponseJSON, response)
		}
		if res.EntityID == nil || *res.EntityID != fixtureArtistID {
			reopened.Close()
			t.Fatalf("restart %d: entity id = %v, want %q", restart, res.EntityID, fixtureArtistID)
		}
		if replayCalls.Load() != 0 {
			reopened.Close()
			t.Fatalf("restart %d: callback ran %d times, want 0", restart, replayCalls.Load())
		}
		if got := queryInt(t, reopened, `SELECT COUNT(*) FROM artists`); got != 1 {
			reopened.Close()
			t.Fatalf("restart %d: artists rows = %d, want 1", restart, got)
		}
		if got := queryInt(t, reopened, `SELECT COUNT(*) FROM idempotency_keys`); got != 1 {
			reopened.Close()
			t.Fatalf("restart %d: idempotency_keys rows = %d, want 1", restart, got)
		}
		if err := reopened.Close(); err != nil {
			t.Fatalf("close after restart %d: %v", restart, err)
		}
	}
}

func TestIdempotencyValidationAndErrorReporting(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)

	if _, err := RunIdempotent(ctx, nil, IdempotencyRequest{Scope: "S", Key: "K", RequestHash: "H"},
		func(ctx context.Context, tx DBTX) (string, *string, error) { return "{}", nil, nil }); err == nil {
		t.Fatal("RunIdempotent(nil db) succeeded, want error")
	}

	validReq := IdempotencyRequest{Scope: "S", Key: "K", RequestHash: "H"}
	if _, err := RunIdempotent(ctx, db, validReq, nil); err == nil {
		t.Fatal("RunIdempotent(nil callback) succeeded, want error")
	}

	badRequests := map[string]IdempotencyRequest{
		"empty scope":        {Key: "k", RequestHash: "h"},
		"empty key":          {Scope: "s", RequestHash: "h"},
		"empty request hash": {Scope: "s", Key: "k"},
	}
	for name, req := range badRequests {
		t.Run(name, func(t *testing.T) {
			called := false
			_, err := RunIdempotent(ctx, db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
				called = true
				return "{}", nil, nil
			})
			if err == nil {
				t.Fatal("RunIdempotent accepted invalid request, want error")
			}
			if called {
				t.Fatal("callback ran for invalid request")
			}
		})
	}

	t.Run("callback error rolls back and preserves cause", func(t *testing.T) {
		sentinel := errors.New("synthetic write failure")
		req := IdempotencyRequest{Scope: "CreateArtist", Key: "error-key", RequestHash: "error-hash"}
		_, err := RunIdempotent(ctx, db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO artists (id, canonical_name, version, created_at, updated_at)
				 VALUES (?, ?, 1, ?, ?)`,
				fixtureArtistID, "Rollback Artist", fixtureTimestamp, fixtureTimestamp); err != nil {
				return "", nil, err
			}
			return "", nil, sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("error = %v, want wrapped sentinel", err)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM artists`); got != 0 {
			t.Fatalf("artists after callback error = %d, want 0", got)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM idempotency_keys`); got != 0 {
			t.Fatalf("idempotency_keys after callback error = %d, want 0", got)
		}
	})

	t.Run("nullable entity id round-trips through replay", func(t *testing.T) {
		req := IdempotencyRequest{Scope: "CreateRelease", Key: "nil-entity", RequestHash: "nil-entity-hash"}
		response := `{"release_id":"` + fixtureRelease1ID + `"}`
		res, err := RunIdempotent(ctx, db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO releases (id, title, release_year, version, created_at, updated_at)
				 VALUES (?, ?, 1997, 1, ?, ?)`,
				fixtureRelease1ID, "NULL Entity Release", fixtureTimestamp, fixtureTimestamp); err != nil {
				return "", nil, err
			}
			return response, nil, nil
		})
		if err != nil {
			t.Fatalf("RunIdempotent: %v", err)
		}
		if res.Replayed {
			t.Fatal("first call was replayed, want fresh write")
		}
		if res.EntityID != nil {
			t.Fatalf("entity id = %v, want nil", *res.EntityID)
		}
		if got := queryInt(t, db,
			`SELECT COUNT(*) FROM idempotency_keys WHERE scope = ? AND key = ? AND entity_id IS NULL`,
			req.Scope, req.Key); got != 1 {
			t.Fatalf("idempotency row with NULL entity_id = %d, want 1", got)
		}
		replayed, err := RunIdempotent(ctx, db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
			return "", nil, errors.New("callback must not run on replay")
		})
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if !replayed.Replayed || replayed.ResponseJSON != response || replayed.EntityID != nil {
			t.Fatalf("replay = %+v, want Replayed=true response=%q entity=nil", replayed, response)
		}
	})
}
