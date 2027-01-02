package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/storage"
)

type catalogSnapshot struct {
	SchemaVersion     string                   `json:"schema_version"`
	GeneratedAt       string                   `json:"generated_at"`
	ItemCount         int                      `json:"item_count"`
	DiscogsIDCoverage float64                  `json:"discogs_id_coverage"`
	Releases          []storage.CatalogRelease `json:"releases"`
}

func newCatalogSnapshot(releases []storage.CatalogRelease, now time.Time) catalogSnapshot {
	s := catalogSnapshot{SchemaVersion: "catalog_snapshot/v1", GeneratedAt: now.UTC().Format(time.RFC3339), Releases: releases}
	covered := 0
	for _, r := range releases {
		slices.SortFunc(r.OwnedItems, func(a, b storage.OwnedItem) int {
			return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Format, b.Format))
		})
		for _, item := range r.OwnedItems {
			s.ItemCount += item.Count
		}
		for _, x := range r.ExternalIDs {
			if x.Provider == "discogs_release" || x.Provider == "discogs_master" {
				covered++
				break
			}
		}
	}
	if len(releases) > 0 {
		s.DiscogsIDCoverage = float64(covered) / float64(len(releases))
	}
	return s
}

// RunExportCatalog implements musiclib export-catalog. Successful stdout
// contains exactly one snapshot, or is empty when publishing to a file.
func RunExportCatalog(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fs := newFlagSet("export-catalog", stderr)
	var dataDir, dbPath, out string
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "existing, cleanly closed ledger database (defaults to <data-dir>/ledger.db)")
	fs.Func("out", "new JSON file (default stdout)", func(value string) error {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("empty output path")
		}
		out = value
		return nil
	})
	if help, err := parseFlags(fs, args); err != nil {
		if help {
			return ExitOK
		}
		return writeCLIError(stderr, false, "USAGE_ERROR", err.Error(), "musiclib export-catalog [--data-dir <dir>] [--db <db>] [--out <file>]", ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, false, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	if strings.TrimSpace(dbPath) == "" {
		return writeCLIError(stderr, false, "USAGE_ERROR", "--db or --data-dir is required", "", ExitUsage)
	}
	ctx := context.Background()
	db, err := storage.OpenQueryOnly(ctx, dbPath, storage.ImmutableSnapshot)
	if err != nil {
		return mapLedgerError(stderr, false, err)
	}
	defer db.Close()
	releases, err := storage.ReadCatalog(ctx, db)
	if err != nil {
		return mapLedgerError(stderr, false, err)
	}
	snapshot := newCatalogSnapshot(releases, time.Now())
	if out == "" {
		err = encodeCatalog(stdout, snapshot)
	} else {
		err = publishCatalog(out, snapshot)
	}
	if err != nil {
		return writeCLIError(stderr, false, "EXPORT_FAILED", err.Error(), "", ExitRuntime)
	}
	return ExitOK
}

func encodeCatalog(w io.Writer, s catalogSnapshot) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(s)
}

func publishCatalog(path string, s catalogSnapshot) error {
	// Even a nonexistent SQLite companion is never a safe output target.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if strings.HasSuffix(strings.ToLower(path), suffix) {
			return fmt.Errorf("reserved database companion path %q", path)
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".musiclib-catalog-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = encodeCatalog(f, s); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return localfs.AtomicMoveNoReplace(f.Name(), path)
}
