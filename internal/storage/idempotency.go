package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var _ DBTX = (*sql.DB)(nil)
var _ DBTX = (*sql.Conn)(nil)

// ErrIdempotencyConflict is returned when an idempotency key already exists
// with a different request hash. The stored result is not reused and no new
// business rows are written.
var ErrIdempotencyConflict = errors.New("storage: idempotency key conflict")

// DBTX is the subset of *sql.Conn used inside an idempotent write callback.
// All statements executed on it participate in the helper's BEGIN IMMEDIATE
// transaction.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// IdempotencyRequest identifies one idempotent operation. Scope is the
// operation name; Key is the caller's idempotency key; RequestHash is the
// caller-computed canonical request digest (for example SHA-256 of canonical
// request JSON without the idempotency key).
type IdempotencyRequest struct {
	Scope       string
	Key         string
	RequestHash string
}

// IdempotencyResult is the outcome of RunIdempotent. Replayed is true when
// the stored response was returned instead of running the write callback.
type IdempotencyResult struct {
	ResponseJSON string
	EntityID     *string
	Replayed     bool
}

// IdempotentWriteFunc performs the caller's business writes inside the
// helper's write transaction and returns the response JSON to persist for
// replay plus an optional entity ID (nil is stored as NULL). Request
// validation and response construction belong to the caller.
type IdempotentWriteFunc func(ctx context.Context, tx DBTX) (responseJSON string, entityID *string, err error)

// RunIdempotent implements the storage-layer idempotent transaction pattern
// (DEV-003 §4.7):
//
//  1. Initial lookup: an existing key with the same request hash replays the
//     stored response without opening a write transaction; a different hash
//     returns ErrIdempotencyConflict.
//  2. Otherwise a dedicated connection runs BEGIN IMMEDIATE (serializing
//     concurrent writers on the same key) and re-checks the key inside the
//     write lock to handle races between the initial lookup and BEGIN.
//  3. The caller's write callback executes inside the same transaction; the
//     idempotency row is inserted in that same transaction, and only then is
//     the transaction committed.
//  4. Any callback or insert error rolls the entire transaction back, so no
//     business rows and no idempotency row remain.
func RunIdempotent(ctx context.Context, db *sql.DB, req IdempotencyRequest, write IdempotentWriteFunc) (IdempotencyResult, error) {
	if db == nil {
		return IdempotencyResult{}, errors.New("storage: idempotent transaction: nil database")
	}
	if req.Scope == "" || req.Key == "" || req.RequestHash == "" {
		return IdempotencyResult{}, errors.New("storage: idempotent transaction: scope, key and request hash are required")
	}
	if write == nil {
		return IdempotencyResult{}, errors.New("storage: idempotent transaction: write callback is nil")
	}

	row, found, err := lookupIdempotencyRow(ctx, db, req.Scope, req.Key)
	if err != nil {
		return IdempotencyResult{}, err
	}
	if found {
		if row.requestHash == req.RequestHash {
			return IdempotencyResult{
				ResponseJSON: row.responseJSON,
				EntityID:     row.entityID,
				Replayed:     true,
			}, nil
		}
		return IdempotencyResult{}, conflictError(req)
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return IdempotencyResult{}, fmt.Errorf("storage: acquire connection for idempotent transaction: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return IdempotencyResult{}, fmt.Errorf("storage: begin immediate transaction: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()

	rollback := func(cause error) error {
		if !inTx {
			return cause
		}
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			return errors.Join(cause, fmt.Errorf("storage: rollback idempotent transaction: %w", rbErr))
		}
		return cause
	}
	commit := func() error {
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return rollback(fmt.Errorf("storage: commit idempotent transaction: %w", err))
		}
		inTx = false
		return nil
	}

	// Re-check inside the write lock: another writer may have committed the
	// same key between the initial lookup and BEGIN IMMEDIATE.
	row, found, err = lookupIdempotencyRow(ctx, conn, req.Scope, req.Key)
	if err != nil {
		return IdempotencyResult{}, rollback(err)
	}
	if found {
		if row.requestHash != req.RequestHash {
			return IdempotencyResult{}, rollback(conflictError(req))
		}
		if err := commit(); err != nil {
			return IdempotencyResult{}, err
		}
		return IdempotencyResult{
			ResponseJSON: row.responseJSON,
			EntityID:     row.entityID,
			Replayed:     true,
		}, nil
	}

	responseJSON, entityID, err := write(ctx, conn)
	if err != nil {
		return IdempotencyResult{}, rollback(fmt.Errorf("storage: idempotent write failed: %w", err))
	}

	var entityArg any
	var entityOut *string
	if entityID != nil {
		v := *entityID
		entityArg = v
		entityOut = &v
	}
	createdAt := time.Now().UTC().Format(time.RFC3339)
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO idempotency_keys (scope, key, request_hash, response_json, entity_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		req.Scope, req.Key, req.RequestHash, responseJSON, entityArg, createdAt); err != nil {
		return IdempotencyResult{}, rollback(fmt.Errorf("storage: record idempotency key: %w", err))
	}

	if err := commit(); err != nil {
		return IdempotencyResult{}, err
	}
	return IdempotencyResult{
		ResponseJSON: responseJSON,
		EntityID:     entityOut,
		Replayed:     false,
	}, nil
}

type idempotencyRow struct {
	requestHash  string
	responseJSON string
	entityID     *string
}

func lookupIdempotencyRow(ctx context.Context, q DBTX, scope, key string) (idempotencyRow, bool, error) {
	var requestHash, responseJSON string
	var entityID sql.NullString
	err := q.QueryRowContext(ctx,
		`SELECT request_hash, response_json, entity_id
		   FROM idempotency_keys
		  WHERE scope = ? AND key = ?`,
		scope, key).Scan(&requestHash, &responseJSON, &entityID)
	if errors.Is(err, sql.ErrNoRows) {
		return idempotencyRow{}, false, nil
	}
	if err != nil {
		return idempotencyRow{}, false, fmt.Errorf("storage: lookup idempotency key: %w", err)
	}
	row := idempotencyRow{requestHash: requestHash, responseJSON: responseJSON}
	if entityID.Valid {
		v := entityID.String
		row.entityID = &v
	}
	return row, true, nil
}

func conflictError(req IdempotencyRequest) error {
	return fmt.Errorf("%w: scope %q key %q has a different request hash", ErrIdempotencyConflict, req.Scope, req.Key)
}
