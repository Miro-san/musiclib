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

// ErrIdempotencyOutcomeUnknown is returned when COMMIT of an idempotent write
// transaction returned an error and the post-commit verification could not
// prove either the complete target state or the complete pre-state. Callers
// must not retry automatically or switch to a different key; retrying the
// same proposal/key/hash is safe.
var ErrIdempotencyOutcomeUnknown = errors.New("storage: idempotency transaction outcome unknown")

// postCommitIdempotencyVerifyTimeout bounds the read-only outcome verification
// after a COMMIT error (same 5s contract as migration post-commit checks).
const postCommitIdempotencyVerifyTimeout = 5 * time.Second

// Test-only seams (production leaves them nil). Tests that set them must not
// run in parallel.
var (
	// idempotencyCommitHook replaces COMMIT inside the idempotent transaction.
	idempotencyCommitHook func(conn *sql.Conn) error
	// idempotencyRollbackHook replaces the best-effort ROLLBACK after a COMMIT error.
	idempotencyRollbackHook func(conn *sql.Conn) error
	// idempotencyBeforeInsertHook runs after the write callback succeeded and
	// before the idempotency row is inserted; a non-nil error rolls back.
	idempotencyBeforeInsertHook func() error
	// idempotencyVerifyQueryHook is invoked before every post-commit
	// verification SELECT; a non-nil error simulates a query failure
	// (timeout, BUSY, connection loss) and must force the unknown outcome.
	idempotencyVerifyQueryHook func(ctx context.Context, query string) error
)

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

type idempotencyOutcomeClass int

const (
	outcomeUnknown idempotencyOutcomeClass = iota
	outcomeCommitted
	outcomeNotCommitted
)

type idempotencyWritten struct {
	responseJSON string
	entityID     *string
}

// idempotencyOutcomeCheck is implemented by domain-specific callers (the
// R-003b claim writer) to strictly classify a COMMIT error outcome using
// read-only queries on a fresh connection. It must never write or repair rows.
type idempotencyOutcomeCheck interface {
	checkIdempotencyOutcome(ctx context.Context, q DBTX, req IdempotencyRequest, written idempotencyWritten) (idempotencyOutcomeClass, IdempotencyResult, string)
}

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
//  5. If COMMIT returns an error, the connection is discarded (never returned
//     to the pool) and the outcome is verified read-only on a fresh
//     connection under a detached 5s context: a verified target state is
//     reported as success, a verified pre-state as an error wrapping the
//     commit error, and anything else as ErrIdempotencyOutcomeUnknown.
func RunIdempotent(ctx context.Context, db *sql.DB, req IdempotencyRequest, write IdempotentWriteFunc) (IdempotencyResult, error) {
	return runIdempotent(ctx, db, req, nil, write)
}

func runIdempotent(ctx context.Context, db *sql.DB, req IdempotencyRequest, check idempotencyOutcomeCheck, write IdempotentWriteFunc) (IdempotencyResult, error) {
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
	doRollback := func() error {
		if idempotencyRollbackHook != nil {
			return idempotencyRollbackHook(conn)
		}
		_, err := conn.ExecContext(context.Background(), `ROLLBACK`)
		return err
	}
	doCommit := func() error {
		if idempotencyCommitHook != nil {
			return idempotencyCommitHook(conn)
		}
		_, err := conn.ExecContext(ctx, `COMMIT`)
		return err
	}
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
		if rbErr := doRollback(); rbErr != nil {
			return errors.Join(cause, fmt.Errorf("storage: rollback idempotent transaction: %w", rbErr))
		}
		return cause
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
		if commitErr := doCommit(); commitErr != nil {
			inTx = false
			// COMMIT outcome is not assumed: discard the suspect connection
			// and verify on a fresh read-only connection. No business write
			// callback ran in this branch, so verify only the idempotency row.
			discardConn(conn)
			return resolveIdempotentCommitOutcome(ctx, db, req, nil, idempotencyWritten{}, commitErr)
		}
		inTx = false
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
	if idempotencyBeforeInsertHook != nil {
		if err := idempotencyBeforeInsertHook(); err != nil {
			return IdempotencyResult{}, rollback(fmt.Errorf("storage: record idempotency key: %w", err))
		}
	}
	createdAt := time.Now().UTC().Format(time.RFC3339)
	insertQuery := `INSERT INTO idempotency_keys (scope, key, request_hash, response_json, entity_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`
	claimTrace(insertQuery, req.Scope, req.Key, req.RequestHash, responseJSON, entityArg, createdAt)
	if _, err := conn.ExecContext(ctx, insertQuery,
		req.Scope, req.Key, req.RequestHash, responseJSON, entityArg, createdAt); err != nil {
		return IdempotencyResult{}, rollback(fmt.Errorf("storage: record idempotency key: %w", err))
	}

	if commitErr := doCommit(); commitErr != nil {
		inTx = false
		// Best-effort rollback on the suspect connection; its result is not
		// trusted as evidence of the outcome. Never return this connection to
		// the pool.
		if idempotencyRollbackHook != nil {
			_ = idempotencyRollbackHook(conn)
		} else {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
		discardConn(conn)
		written := idempotencyWritten{responseJSON: responseJSON, entityID: entityOut}
		return resolveIdempotentCommitOutcome(ctx, db, req, check, written, commitErr)
	}
	inTx = false
	return IdempotencyResult{
		ResponseJSON: responseJSON,
		EntityID:     entityOut,
		Replayed:     false,
	}, nil
}

func verifyGuard(ctx context.Context, query string) error {
	if idempotencyVerifyQueryHook != nil {
		return idempotencyVerifyQueryHook(ctx, query)
	}
	return nil
}

// resolveIdempotentCommitOutcome re-reads the committed state on a fresh
// connection from the pool using read-only SELECTs under a detached bounded
// context. Any verification query error/timeout/BUSY/connection failure is
// classified as unknown (fail-closed), never as "not committed".
func resolveIdempotentCommitOutcome(ctx context.Context, db *sql.DB, req IdempotencyRequest, check idempotencyOutcomeCheck, written idempotencyWritten, commitErr error) (IdempotencyResult, error) {
	verifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postCommitIdempotencyVerifyTimeout)
	defer cancel()

	conn, err := db.Conn(verifyCtx)
	if err != nil {
		return IdempotencyResult{}, fmt.Errorf("%w: commit error (%w); post-commit verification connection failed (%v); retry the same proposal or inspect the backup",
			ErrIdempotencyOutcomeUnknown, commitErr, err)
	}
	defer conn.Close()

	var (
		class  idempotencyOutcomeClass
		result IdempotencyResult
		detail string
	)
	if check != nil {
		class, result, detail = check.checkIdempotencyOutcome(verifyCtx, conn, req, written)
	} else {
		class, result, detail = verifyGenericIdempotencyOutcome(verifyCtx, conn, req, written)
	}
	switch class {
	case outcomeCommitted:
		return result, nil
	case outcomeNotCommitted:
		return IdempotencyResult{}, fmt.Errorf("storage: commit idempotent transaction failed; verified no rows were committed (retry with the same key): %w", commitErr)
	default:
		if detail == "" {
			detail = "state matches neither complete target nor complete pre-state"
		}
		return IdempotencyResult{}, fmt.Errorf("%w: commit error (%w); post-commit verification failed (%s); retry the same proposal or inspect the backup",
			ErrIdempotencyOutcomeUnknown, commitErr, detail)
	}
}

// verifyGenericIdempotencyOutcome classifies a COMMIT error for callers that
// did not provide a domain-specific checker: only the idempotency row is
// verified. The claim writer always supplies its own strict checker.
func verifyGenericIdempotencyOutcome(ctx context.Context, q DBTX, req IdempotencyRequest, written idempotencyWritten) (idempotencyOutcomeClass, IdempotencyResult, string) {
	query := `SELECT request_hash, response_json, entity_id FROM idempotency_keys WHERE scope = ? AND key = ?`
	if err := verifyGuard(ctx, query); err != nil {
		return outcomeUnknown, IdempotencyResult{}, fmt.Sprintf("verification query failed: %v", err)
	}
	var requestHash, responseJSON string
	var entityID sql.NullString
	err := q.QueryRowContext(ctx, query, req.Scope, req.Key).Scan(&requestHash, &responseJSON, &entityID)
	if errors.Is(err, sql.ErrNoRows) {
		return outcomeNotCommitted, IdempotencyResult{}, "idempotency row absent"
	}
	if err != nil {
		return outcomeUnknown, IdempotencyResult{}, fmt.Sprintf("lookup idempotency row: %v", err)
	}
	if requestHash != req.RequestHash {
		return outcomeUnknown, IdempotencyResult{}, "idempotency row exists with a different request_hash"
	}
	var entity *string
	if entityID.Valid {
		v := entityID.String
		entity = &v
	}
	return outcomeCommitted, IdempotencyResult{ResponseJSON: responseJSON, EntityID: entity, Replayed: false}, ""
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
