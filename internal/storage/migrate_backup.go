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
//     the database is left untouched.
//   - Pending migrations are then applied atomically in a single transaction
//     (the same semantics as Migrate). If any migration fails, the whole
//     pending batch rolls back, so the database stays at its exact
//     pre-migration state (for example version 1 when pending 002 succeeded
//     and 003 failed) and the verified backup remains on disk.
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

	if _, err := Backup(ctx, db, backupPath); err != nil {
		return fmt.Errorf("storage: pre-migration backup failed; no migrations were applied: %w", err)
	}
	if err := applyPending(ctx, db, fsys); err != nil {
		return fmt.Errorf("storage: migration failed after verified backup %q: %w", backupPath, err)
	}
	return nil
}
