package storage

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Miro-san/musiclib/internal/core"
)

// ArtistDisplayRow holds the narrow artist naming fields needed by list views
// without loading unused artist_aliases rows.
type ArtistDisplayRow struct {
	ID            string
	CanonicalName string
	DisplayName   string
}

// ActiveCollectionBatch bundles all active collection items, their referenced
// releases (with release_artists), and artist display names loaded in one
// short read-only transaction.
type ActiveCollectionBatch struct {
	Items    []core.CollectionItem
	Releases map[string]core.Release
	Artists  map[string]ArtistDisplayRow
}

// ActiveReleaseBrief holds the minimal release metadata needed by lightweight
// Today curation.
type ActiveReleaseBrief struct {
	ID              string
	Title           string
	ReleaseYear     *int
	ReleaseDateText string
	Artists         []core.ReleaseArtist
}

// LoadActiveCollectionBatch reads all active collection_items, their releases
// and release_artists, and narrow artist display names inside one read-only
// transaction.
func (s *LedgerStore) LoadActiveCollectionBatch(ctx context.Context) (ActiveCollectionBatch, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ActiveCollectionBatch{}, fmt.Errorf("storage: begin read-only tx for active collection batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	items := []core.CollectionItem{}
	itemRows, err := tx.QueryContext(ctx,
		`SELECT id, release_id, kind, status, revoked_at, acquisition_channel, acquired_on, price_cents,
		        currency, condition, shelf_location, notes, version, created_at, updated_at
		   FROM collection_items
		  WHERE status = 'active'
		  ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return ActiveCollectionBatch{}, fmt.Errorf("storage: load active collection_items batch: %w", err)
	}
	for itemRows.Next() {
		var it core.CollectionItem
		var kind, status string
		var revokedAt, ch, on, cur, cond, shelf, notes sql.NullString
		var price sql.NullInt64
		if err := itemRows.Scan(&it.ID, &it.ReleaseID, &kind, &status, &revokedAt, &ch, &on, &price, &cur, &cond, &shelf, &notes, &it.Version, &it.CreatedAt, &it.UpdatedAt); err != nil {
			_ = itemRows.Close()
			return ActiveCollectionBatch{}, fmt.Errorf("storage: scan collection_item batch: %w", err)
		}
		it.Kind = core.CollectionKind(kind)
		it.Status = core.CollectionItemStatus(status)
		it.RevokedAt = revokedAt.String
		it.AcquisitionChannel = ch.String
		it.AcquiredOn = on.String
		it.PriceCents = int64PtrFromNull(price)
		it.Currency = cur.String
		it.Condition = cond.String
		it.ShelfLocation = shelf.String
		it.Notes = notes.String
		items = append(items, it)
	}
	if err := itemRows.Err(); err != nil {
		_ = itemRows.Close()
		return ActiveCollectionBatch{}, fmt.Errorf("storage: iterate collection_items batch: %w", err)
	}
	if err := itemRows.Close(); err != nil {
		return ActiveCollectionBatch{}, fmt.Errorf("storage: close collection_items batch: %w", err)
	}

	releases := make(map[string]core.Release)
	relRows, err := tx.QueryContext(ctx,
		`SELECT r.id, r.title, r.label, r.catalog_number, r.barcode, r.release_year, r.year_precision,
		        r.release_date_text, r.country, r.format, r.status, r.notes, r.version, r.created_at, r.updated_at
		   FROM releases r
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = r.id AND ci.status = 'active')`)
	if err != nil {
		return ActiveCollectionBatch{}, fmt.Errorf("storage: load active releases batch: %w", err)
	}
	for relRows.Next() {
		var r core.Release
		var label, catNo, barcode, dateText, country, format, notes sql.NullString
		var year sql.NullInt64
		var prec, status string
		if err := relRows.Scan(&r.ID, &r.Title, &label, &catNo, &barcode, &year, &prec,
			&dateText, &country, &format, &status, &notes, &r.Version, &r.CreatedAt, &r.UpdatedAt); err != nil {
			_ = relRows.Close()
			return ActiveCollectionBatch{}, fmt.Errorf("storage: scan release batch: %w", err)
		}
		r.Label = label.String
		r.CatalogNumber = catNo.String
		r.Barcode = barcode.String
		r.ReleaseYear = intPtrFromNull(year)
		r.YearPrecision = core.YearPrecision(prec)
		r.ReleaseDateText = dateText.String
		r.Country = country.String
		r.Format = format.String
		r.Status = core.ReleaseStatus(status)
		r.Notes = notes.String
		releases[r.ID] = r
	}
	if err := relRows.Err(); err != nil {
		_ = relRows.Close()
		return ActiveCollectionBatch{}, fmt.Errorf("storage: iterate releases batch: %w", err)
	}
	if err := relRows.Close(); err != nil {
		return ActiveCollectionBatch{}, fmt.Errorf("storage: close releases batch: %w", err)
	}

	raRows, err := tx.QueryContext(ctx,
		`SELECT ra.release_id, ra.artist_id, ra.position, ra.role, ra.credited_name
		   FROM release_artists ra
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = ra.release_id AND ci.status = 'active')
		  ORDER BY ra.release_id ASC, ra.position ASC, ra.artist_id ASC`)
	if err != nil {
		return ActiveCollectionBatch{}, fmt.Errorf("storage: load release_artists batch: %w", err)
	}
	for raRows.Next() {
		var ra core.ReleaseArtist
		var role string
		if err := raRows.Scan(&ra.ReleaseID, &ra.ArtistID, &ra.Position, &role, &ra.CreditedName); err != nil {
			_ = raRows.Close()
			return ActiveCollectionBatch{}, fmt.Errorf("storage: scan release_artist batch: %w", err)
		}
		ra.Role = core.ArtistRole(role)
		if rel, ok := releases[ra.ReleaseID]; ok {
			rel.Artists = append(rel.Artists, ra)
			releases[ra.ReleaseID] = rel
		}
	}
	if err := raRows.Err(); err != nil {
		_ = raRows.Close()
		return ActiveCollectionBatch{}, fmt.Errorf("storage: iterate release_artists batch: %w", err)
	}
	if err := raRows.Close(); err != nil {
		return ActiveCollectionBatch{}, fmt.Errorf("storage: close release_artists batch: %w", err)
	}

	artists, err := loadArtistDisplayMapTx(ctx, tx)
	if err != nil {
		return ActiveCollectionBatch{}, err
	}

	return ActiveCollectionBatch{
		Items:    items,
		Releases: releases,
		Artists:  artists,
	}, nil
}

// LoadActiveReleaseBriefs loads distinct active releases ordered by their
// earliest active collection item together with narrow artist display names,
// tailored for lightweight Today curation.
func (s *LedgerStore) LoadActiveReleaseBriefs(ctx context.Context) ([]ActiveReleaseBrief, map[string]ArtistDisplayRow, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, fmt.Errorf("storage: begin read-only tx for active release briefs: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	briefs := []ActiveReleaseBrief{}
	idxByRel := make(map[string]int)
	rRows, err := tx.QueryContext(ctx,
		`SELECT r.id, r.title, r.release_year, COALESCE(r.release_date_text, '')
		   FROM releases r
		   JOIN (
		       SELECT release_id, MIN(created_at) AS first_at, MIN(id) AS first_id
		         FROM collection_items
		        WHERE status = 'active'
		        GROUP BY release_id
		   ) act ON act.release_id = r.id
		  ORDER BY act.first_at ASC, act.first_id ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("storage: load active release briefs: %w", err)
	}
	for rRows.Next() {
		var b ActiveReleaseBrief
		var year sql.NullInt64
		if err := rRows.Scan(&b.ID, &b.Title, &year, &b.ReleaseDateText); err != nil {
			_ = rRows.Close()
			return nil, nil, fmt.Errorf("storage: scan active release brief: %w", err)
		}
		b.ReleaseYear = intPtrFromNull(year)
		idxByRel[b.ID] = len(briefs)
		briefs = append(briefs, b)
	}
	if err := rRows.Err(); err != nil {
		_ = rRows.Close()
		return nil, nil, fmt.Errorf("storage: iterate active release briefs: %w", err)
	}
	if err := rRows.Close(); err != nil {
		return nil, nil, fmt.Errorf("storage: close active release briefs: %w", err)
	}

	raRows, err := tx.QueryContext(ctx,
		`SELECT ra.release_id, ra.artist_id, ra.position, ra.role, ra.credited_name
		   FROM release_artists ra
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = ra.release_id AND ci.status = 'active')
		  ORDER BY ra.release_id ASC, ra.position ASC, ra.artist_id ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("storage: load active release brief artists: %w", err)
	}
	for raRows.Next() {
		var ra core.ReleaseArtist
		var role string
		if err := raRows.Scan(&ra.ReleaseID, &ra.ArtistID, &ra.Position, &role, &ra.CreditedName); err != nil {
			_ = raRows.Close()
			return nil, nil, fmt.Errorf("storage: scan active release brief artist: %w", err)
		}
		ra.Role = core.ArtistRole(role)
		if idx, ok := idxByRel[ra.ReleaseID]; ok {
			briefs[idx].Artists = append(briefs[idx].Artists, ra)
		}
	}
	if err := raRows.Err(); err != nil {
		_ = raRows.Close()
		return nil, nil, fmt.Errorf("storage: iterate active release brief artists: %w", err)
	}
	if err := raRows.Close(); err != nil {
		return nil, nil, fmt.Errorf("storage: close active release brief artists: %w", err)
	}

	artists, err := loadArtistDisplayMapTx(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	return briefs, artists, nil
}

func loadArtistDisplayMapTx(ctx context.Context, tx *sql.Tx) (map[string]ArtistDisplayRow, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT a.id, a.canonical_name, COALESCE(dp.value, '')
		   FROM artists a
		   LEFT JOIN display_preferences dp
		     ON dp.entity_type = 'artist'
		    AND dp.entity_id = a.id
		    AND dp.field = 'display_name'`)
	if err != nil {
		return nil, fmt.Errorf("storage: load artists display batch: %w", err)
	}
	defer rows.Close()

	out := make(map[string]ArtistDisplayRow)
	for rows.Next() {
		var r ArtistDisplayRow
		if err := rows.Scan(&r.ID, &r.CanonicalName, &r.DisplayName); err != nil {
			return nil, fmt.Errorf("storage: scan artist display batch: %w", err)
		}
		out[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: iterate artists display batch: %w", err)
	}
	return out, nil
}
