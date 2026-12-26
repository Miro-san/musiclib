package storage

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
)

// MigrateWithBackup reconciles the database with the migrations in fsys with
// a fail-closed pre-migration snapshot written to the explicit backupPath.
//
// Behavior:
//   - Migration metadata is validated first (same checks as Migrate).
//   - If there are no pending migrations, MigrateWithBackup is a no-op: it
//     applies nothing and creates no backup file.
//   - If migrations are pending, Backup is run to backupPath and fully
//     verified before any migration is applied. If the backup fails (for
//     example the target exists or cannot be written), no migration runs and
//     the database is left untouched. If the backup is verified but its
//     temporary artifacts could not be cleaned up, MigrateWithBackup also
//     fails closed without applying migrations and reports the cleanup error
//     (the verified backup stays at backupPath).
//   - Pending migrations are then applied atomically in a single transaction
//     (the same semantics as Migrate). If any migration fails before COMMIT,
//     the whole pending batch rolls back, so the database stays at its exact
//     pre-migration state (for example version 1 when pending 002 succeeded
//     and 003 failed) and the verified backup remains on disk. If COMMIT
//     itself returns an error, the outcome is verified by re-reading the
//     applied set (see Migrate / ErrMigrationOutcomeUnknown) rather than
//     assumed; the verified pre-migration backup remains available for
//     restore.
//
// Backup directory selection/default wiring is deliberately not implemented
// here; the caller supplies backupPath explicitly.
func MigrateWithBackup(ctx context.Context, db *sql.DB, fsys fs.FS, backupPath string) error {
	plan, err := planMigrations(ctx, db, fsys)
	if err != nil {
		return err
	}
	if len(plan.pending) == 0 {
		return nil
	}

	if info, err := Backup(ctx, db, backupPath); err != nil {
		return fmt.Errorf("storage: pre-migration backup failed; no migrations were applied: %w", err)
	} else if info.CleanupError != nil {
		// The backup itself is verified and valid, but its temporary artifacts
		// could not be removed. Treat that residue as a fail-closed
		// precondition failure instead of migrating silently with an
		// unobservable cleanup problem.
		return fmt.Errorf("storage: pre-migration backup %q is verified but its temporary artifacts could not be cleaned up; no migrations were applied: %w", backupPath, info.CleanupError)
	}
	if err := applyPending(ctx, db, fsys); err != nil {
		return fmt.Errorf("storage: migration failed after verified backup %q: %w", backupPath, err)
	}
	return nil
}
