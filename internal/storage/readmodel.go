package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// ReadModel is the strictly read-only query surface for the Gallery (collection
// wall). It never writes: OpenReadModel builds it on OpenReadOnly
// (mode=ro&immutable=1, refuses -wal/-shm companions, never creates or migrates
// the database) and every method below issues SELECT statements only.
//
// This layer returns raw row structs; presentation DTOs and business wording
// live in internal/app (ARCHITECTURE.md §2).
type ReadModel struct {
	db *sql.DB
}

// OpenReadModel opens the existing catalog at path read-only and returns a
// ReadModel. The caller owns it and must call Close.
func OpenReadModel(ctx context.Context, path string) (*ReadModel, error) {
	db, err := OpenReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	return &ReadModel{db: db}, nil
}

// Close releases the read-only handle.
func (r *ReadModel) Close() error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.Close()
}

// ExpectedSchemaVersion returns the highest migration version embedded in the
// binary (from the NNN_ prefix of migration file names).
func ExpectedSchemaVersion() (int, error) {
	fsys := EmbeddedMigrations()
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return 0, fmt.Errorf("storage: list embedded migrations: %w", err)
	}
	best := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		prefix := strings.SplitN(e.Name(), "_", 2)[0]
		n, err := strconv.Atoi(prefix)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("storage: embedded migration %q has an invalid version prefix", e.Name())
		}
		if n > best {
			best = n
		}
	}
	if best == 0 {
		return 0, errors.New("storage: no embedded migrations found")
	}
	return best, nil
}

// SchemaVersion returns MAX(version) recorded in schema_migrations (0 when the
// table is empty or missing). Read-only.
func (r *ReadModel) SchemaVersion(ctx context.Context) (int, error) {
	var version int
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("storage: read schema version: %w", err)
	}
	return version, nil
}

// ItemListRow is one collection item as needed by the collection list.
type ItemListRow struct {
	CollectionItemID   string
	Kind               string
	AcquisitionChannel *string
	AcquiredOn         *string
	CreatedAt          string
	ReleaseID          string
	ReleaseTitle       string
	ReleaseYear        *int
	YearPrecision      string
	ReleaseStatus      string
}

// ItemDetailRow is one collection item with its full display fields.
type ItemDetailRow struct {
	ItemListRow
	PriceCents    *int64
	Currency      *string
	Condition     *string
	ShelfLocation *string
	Notes         *string
	UpdatedAt     string
	ReleaseLabel  *string
	CatalogNumber *string
	Barcode       *string
	Country       *string
	Format        *string
	ReleaseNotes  *string
}

// AuditSummaryRow is the newest claim-decision summary for one item (without
// the raw evidence JSON).
type AuditSummaryRow struct {
	ReleaseResolution      string
	EditionEvidenceLevel   string
	DecidedAt              string
	YearMismatchOverridden bool
}

// StatsRow holds aggregate counters for GET /api/v1/stats.
type StatsRow struct {
	ItemsPhysical   int
	ItemsDigital    int
	ReleasesTotal   int
	ReleasesPending int
	ArtistsTotal    int
}

// ListCollectionItems returns one deterministic page of collection items
// ordered by created_at DESC, id DESC, plus the total item count. kind is
// "physical", "digital" or "" (all); callers validate kind before calling.
func (r *ReadModel) ListCollectionItems(ctx context.Context, kind string, limit, offset int) ([]ItemListRow, int, error) {
	where := ""
	args := []any{}
	if kind != "" {
		where = " WHERE ci.kind = ?"
		args = append(args, kind)
	}
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM collection_items ci`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("storage: count collection items: %w", err)
	}
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.db.QueryContext(ctx, `
		SELECT ci.id, ci.kind, ci.acquisition_channel, ci.acquired_on, ci.created_at,
		       r.id, r.title, r.release_year, r.year_precision, r.status
		FROM collection_items ci
		JOIN releases r ON r.id = ci.release_id`+where+`
		ORDER BY ci.created_at DESC, ci.id DESC
		LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("storage: list collection items: %w", err)
	}
	defer rows.Close()
	items := []ItemListRow{}
	for rows.Next() {
		var it ItemListRow
		var year sql.NullInt64
		var channel, acquired sql.NullString
		if err := rows.Scan(&it.CollectionItemID, &it.Kind, &channel, &acquired, &it.CreatedAt,
			&it.ReleaseID, &it.ReleaseTitle, &year, &it.YearPrecision, &it.ReleaseStatus); err != nil {
			return nil, 0, fmt.Errorf("storage: scan collection item: %w", err)
		}
		it.AcquisitionChannel = readNullString(channel)
		it.AcquiredOn = readNullString(acquired)
		if year.Valid {
			v := int(year.Int64)
			it.ReleaseYear = &v
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("storage: iterate collection items: %w", err)
	}
	return items, total, nil
}

// ArtistNamesForReleases returns credited artist names per release ordered by
// release_artists.position, artist_id (batched, no N+1 per item).
func (r *ReadModel) ArtistNamesForReleases(ctx context.Context, releaseIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(releaseIDs) == 0 {
		return out, nil
	}
	uniq := map[string]bool{}
	ids := make([]string, 0, len(releaseIDs))
	for _, id := range releaseIDs {
		if !uniq[id] {
			uniq[id] = true
			ids = append(ids, id)
		}
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT release_id, credited_name
		FROM release_artists
		WHERE release_id IN (`+placeholders+`)
		ORDER BY release_id, position, artist_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("storage: list release artists: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var rid, name string
		if err := rows.Scan(&rid, &name); err != nil {
			return nil, fmt.Errorf("storage: scan release artist: %w", err)
		}
		out[rid] = append(out[rid], name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: iterate release artists: %w", err)
	}
	return out, nil
}

// GetCollectionItem returns one item with its full display fields and credited
// artist names. found=false means the id does not exist (callers map to 404).
func (r *ReadModel) GetCollectionItem(ctx context.Context, id string) (ItemDetailRow, []string, bool, error) {
	var d ItemDetailRow
	var year, price sql.NullInt64
	var channel, acquired, currency, condition, shelf, notes, updated sql.NullString
	var label, catalog, barcode, country, format, rnotes sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT ci.id, ci.kind, ci.acquisition_channel, ci.acquired_on, ci.created_at,
		       ci.price_cents, ci.currency, ci.condition, ci.shelf_location, ci.notes, ci.updated_at,
		       r.id, r.title, r.release_year, r.year_precision, r.status,
		       r.label, r.catalog_number, r.barcode, r.country, r.format, r.notes
		FROM collection_items ci
		JOIN releases r ON r.id = ci.release_id
		WHERE ci.id = ?`, id).Scan(
		&d.CollectionItemID, &d.Kind, &channel, &acquired, &d.CreatedAt,
		&price, &currency, &condition, &shelf, &notes, &updated,
		&d.ReleaseID, &d.ReleaseTitle, &year, &d.YearPrecision, &d.ReleaseStatus,
		&label, &catalog, &barcode, &country, &format, &rnotes)
	if errors.Is(err, sql.ErrNoRows) {
		return ItemDetailRow{}, nil, false, nil
	}
	if err != nil {
		return ItemDetailRow{}, nil, false, fmt.Errorf("storage: get collection item %q: %w", id, err)
	}
	d.AcquisitionChannel = readNullString(channel)
	d.AcquiredOn = readNullString(acquired)
	d.Currency = readNullString(currency)
	d.Condition = readNullString(condition)
	d.ShelfLocation = readNullString(shelf)
	d.Notes = readNullString(notes)
	d.UpdatedAt = updated.String
	d.ReleaseLabel = readNullString(label)
	d.CatalogNumber = readNullString(catalog)
	d.Barcode = readNullString(barcode)
	d.Country = readNullString(country)
	d.Format = readNullString(format)
	d.ReleaseNotes = readNullString(rnotes)
	if year.Valid {
		v := int(year.Int64)
		d.ReleaseYear = &v
	}
	if price.Valid {
		p := price.Int64
		d.PriceCents = &p
	}
	names, err := r.ArtistNamesForReleases(ctx, []string{d.ReleaseID})
	if err != nil {
		return ItemDetailRow{}, nil, false, err
	}
	if names[d.ReleaseID] == nil {
		names[d.ReleaseID] = []string{}
	}
	return d, names[d.ReleaseID], true, nil
}

// ReleaseKindCounts returns the number of collection items per kind for one
// release (missing kinds are 0 in the returned map).
func (r *ReadModel) ReleaseKindCounts(ctx context.Context, releaseID string) (map[string]int, error) {
	out := map[string]int{}
	rows, err := r.db.QueryContext(ctx, `
		SELECT kind, COUNT(*) FROM collection_items WHERE release_id = ? GROUP BY kind`, releaseID)
	if err != nil {
		return nil, fmt.Errorf("storage: count release items: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return nil, fmt.Errorf("storage: scan release count: %w", err)
		}
		out[kind] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: iterate release counts: %w", err)
	}
	return out, nil
}

// hasClaimAudit reports whether the R-003b collection_claim_decisions table
// exists (schema-dependent; a 001-only catalog has no audit table yet).
func (r *ReadModel) hasClaimAudit(ctx context.Context) (bool, error) {
	var name string
	err := r.db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'collection_claim_decisions'`).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("storage: inspect claim audit table: %w", err)
	}
	return true, nil
}

// LatestClaimAudit returns the newest claim-decision summary for itemID. ok is
// false when the audit table does not exist yet (001-only schema) or when the
// item has no audit row. The raw evidence_json is never selected.
func (r *ReadModel) LatestClaimAudit(ctx context.Context, itemID string) (AuditSummaryRow, bool, error) {
	exists, err := r.hasClaimAudit(ctx)
	if err != nil || !exists {
		return AuditSummaryRow{}, false, err
	}
	var a AuditSummaryRow
	var override int
	err = r.db.QueryRowContext(ctx, `
		SELECT release_resolution, edition_evidence_level, decided_at, year_mismatch_overridden
		FROM collection_claim_decisions
		WHERE collection_item_id = ?
		ORDER BY decided_at DESC, id DESC
		LIMIT 1`, itemID).Scan(&a.ReleaseResolution, &a.EditionEvidenceLevel, &a.DecidedAt, &override)
	if errors.Is(err, sql.ErrNoRows) {
		return AuditSummaryRow{}, false, nil
	}
	if err != nil {
		return AuditSummaryRow{}, false, fmt.Errorf("storage: read claim audit summary: %w", err)
	}
	a.YearMismatchOverridden = override != 0
	return a, true, nil
}

// Stats returns aggregate collection counters.
func (r *ReadModel) Stats(ctx context.Context) (StatsRow, error) {
	var s StatsRow
	rows, err := r.db.QueryContext(ctx, `SELECT kind, COUNT(*) FROM collection_items GROUP BY kind`)
	if err != nil {
		return StatsRow{}, fmt.Errorf("storage: count collection items by kind: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return StatsRow{}, fmt.Errorf("storage: scan item kind count: %w", err)
		}
		switch kind {
		case "physical":
			s.ItemsPhysical = n
		case "digital":
			s.ItemsDigital = n
		}
	}
	if err := rows.Err(); err != nil {
		return StatsRow{}, fmt.Errorf("storage: iterate item kind counts: %w", err)
	}
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN status = 'pending_confirmation' THEN 1 ELSE 0 END), 0)
		FROM releases`).Scan(&s.ReleasesTotal, &s.ReleasesPending); err != nil {
		return StatsRow{}, fmt.Errorf("storage: count releases: %w", err)
	}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM artists`).Scan(&s.ArtistsTotal); err != nil {
		return StatsRow{}, fmt.Errorf("storage: count artists: %w", err)
	}
	return s, nil
}

// readNullString converts a nullable TEXT column into a *string (nil when NULL).
func readNullString(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}
