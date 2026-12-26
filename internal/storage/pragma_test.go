package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// Checklist 2: connection PRAGMAs.
func TestConnectionPragmas(t *testing.T) {
	ctx := context.Background()

	t.Run("every pooled connection has required PRAGMAs and enforces FK", func(t *testing.T) {
		db, _ := openFixtureDB(t)

		const poolSize = 4
		conns := make([]*sql.Conn, 0, poolSize)
		for i := 0; i < poolSize; i++ {
			conn, err := db.Conn(ctx)
			if err != nil {
				t.Fatalf("acquire connection %d: %v", i, err)
			}
			conns = append(conns, conn)
			defer conn.Close()
		}

		for i, conn := range conns {
			var foreignKeys, busyTimeout, synchronous, tempStore int
			if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
				t.Fatalf("conn %d PRAGMA foreign_keys: %v", i, err)
			}
			if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
				t.Fatalf("conn %d PRAGMA busy_timeout: %v", i, err)
			}
			if err := conn.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
				t.Fatalf("conn %d PRAGMA synchronous: %v", i, err)
			}
			if err := conn.QueryRowContext(ctx, "PRAGMA temp_store").Scan(&tempStore); err != nil {
				t.Fatalf("conn %d PRAGMA temp_store: %v", i, err)
			}
			if foreignKeys != 1 {
				t.Fatalf("conn %d foreign_keys = %d, want 1", i, foreignKeys)
			}
			if busyTimeout != 5000 {
				t.Fatalf("conn %d busy_timeout = %d, want 5000", i, busyTimeout)
			}
			if synchronous != 1 { // 1 == NORMAL
				t.Fatalf("conn %d synchronous = %d, want 1 (NORMAL)", i, synchronous)
			}
			if tempStore != 2 { // 2 == MEMORY
				t.Fatalf("conn %d temp_store = %d, want 2 (MEMORY)", i, tempStore)
			}

			// Actual FK enforcement check, not just the PRAGMA value.
			_, err := conn.ExecContext(ctx,
				`INSERT INTO release_artists (release_id, artist_id, position, credited_name)
				 VALUES ('missing-release', 'missing-artist', 1, 'Nobody')`)
			if err == nil {
				t.Fatalf("conn %d accepted FK-violating insert, want FOREIGN KEY failure", i)
			}
			if !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
				t.Fatalf("conn %d FK error = %q, want FOREIGN KEY constraint failed", i, err.Error())
			}
		}
	})

	t.Run("WAL mode is enabled and persists across reopen", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "wal.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		if mode := queryString(t, db, "PRAGMA journal_mode"); !strings.EqualFold(mode, "wal") {
			t.Fatalf("journal_mode = %q, want wal", mode)
		}
		insertArtist(t, db, fixtureArtistID, "WAL Artist")
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		// Open the file with a bare connection (no configureDatabase call) so
		// the check proves WAL was persisted in the database header.
		bare, err := sql.Open(sqliteDriverName, "file:"+path)
		if err != nil {
			t.Fatalf("bare open: %v", err)
		}
		defer bare.Close()
		var mode string
		if err := bare.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
			t.Fatalf("bare PRAGMA journal_mode: %v", err)
		}
		if !strings.EqualFold(mode, "wal") {
			t.Fatalf("journal_mode after reopen = %q, want wal", mode)
		}
		if n := queryInt(t, bare, `SELECT COUNT(*) FROM artists`); n != 1 {
			t.Fatalf("artists after reopen = %d, want 1", n)
		}

		// Reopening through Open also keeps WAL.
		db2, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("reopen Open: %v", err)
		}
		defer db2.Close()
		if mode := queryString(t, db2, "PRAGMA journal_mode"); !strings.EqualFold(mode, "wal") {
			t.Fatalf("journal_mode after Open reopen = %q, want wal", mode)
		}
	})
}
