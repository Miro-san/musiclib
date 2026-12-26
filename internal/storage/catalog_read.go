package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"example.com/musiclib/internal/core"
)

// Catalog is a strictly read-only view over the catalog tables used by the
// proposal phase (R-002). It only issues SELECT statements and never writes,
// updates or deletes rows.
//
// identity_decisions is intentionally NOT queried: in the P0 schema those
// rows are audit decisions about external_identities (provider + external_id
// link/supersede/conflict_resolve). The first phase is offline (Q-E) and has
// no external identities, so there is nothing to read; it becomes relevant
// only after external-source linking exists.
type Catalog struct {
	db *sql.DB
}

// NewCatalog wraps an open *sql.DB for read-only catalog lookups.
func NewCatalog(db *sql.DB) *Catalog { return &Catalog{db: db} }

// LookupArtist finds existing artists whose canonical_name or an alias
// exactly equals name (trimmed). Display preference (artist/display_name) is
// attached when present. Multiple matches are returned so the caller can mark
// the identity as ambiguous instead of guessing.
func (c *Catalog) LookupArtist(ctx context.Context, name string) (core.ArtistLookup, error) {
	out := core.ArtistLookup{Matches: []core.ArtistMatch{}}
	name = strings.TrimSpace(name)
	if name == "" || c == nil || c.db == nil {
		return out, nil
	}
	rows, err := c.db.QueryContext(ctx, `
		SELECT a.id, a.canonical_name
		FROM artists a
		WHERE a.canonical_name = ?
		   OR EXISTS (SELECT 1 FROM artist_aliases al WHERE al.artist_id = a.id AND al.alias = ?)
		ORDER BY a.id`, name, name)
	if err != nil {
		return core.ArtistLookup{}, fmt.Errorf("storage: lookup artist %q: %w", name, err)
	}
	defer rows.Close()
	type row struct{ id, canonical string }
	var found []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.canonical); err != nil {
			return core.ArtistLookup{}, fmt.Errorf("storage: scan artist row: %w", err)
		}
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		return core.ArtistLookup{}, fmt.Errorf("storage: iterate artist rows: %w", err)
	}
	for _, r := range found {
		m := core.ArtistMatch{ID: r.id, CanonicalName: r.canonical, MatchedVia: "alias"}
		if r.canonical == name {
			m.MatchedVia = "canonical_name"
		}
		display, err := c.artistDisplayName(ctx, r.id)
		if err != nil {
			return core.ArtistLookup{}, err
		}
		m.DisplayName = display
		out.Matches = append(out.Matches, m)
	}
	return out, nil
}

func (c *Catalog) artistDisplayName(ctx context.Context, artistID string) (string, error) {
	var value string
	err := c.db.QueryRowContext(ctx, `
		SELECT value FROM display_preferences
		WHERE entity_type = 'artist' AND entity_id = ? AND field = 'display_name'`, artistID).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("storage: look up display preference for artist %q: %w", artistID, err)
	}
	return strings.TrimSpace(value), nil
}

// CountCollectionItems returns how many collection_items rows exist for the
// given release_id and kind. It is strictly read-only.
func (c *Catalog) CountCollectionItems(ctx context.Context, releaseID, kind string) (int, error) {
	if c == nil || c.db == nil {
		return 0, nil
	}
	var n int
	if err := c.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM collection_items WHERE release_id = ? AND kind = ?`,
		releaseID, kind).Scan(&n); err != nil {
		return 0, fmt.Errorf("storage: count collection items for release %q kind %q: %w", releaseID, kind, err)
	}
	return n, nil
}

// LookupRelease finds existing releases with the exact album title that are
// credited (any role) to artistID. Zero, one or many matches are returned as
// is; the caller decides new_candidate / confirmed / needs_review.
func (c *Catalog) LookupRelease(ctx context.Context, title, artistID string) (core.ReleaseLookup, error) {
	out := core.ReleaseLookup{Matches: []core.ReleaseMatch{}}
	title = strings.TrimSpace(title)
	artistID = strings.TrimSpace(artistID)
	if title == "" || artistID == "" || c == nil || c.db == nil {
		return out, nil
	}
	rows, err := c.db.QueryContext(ctx, `
		SELECT r.id, r.title, COALESCE(r.release_year, 0), r.status
		FROM releases r
		JOIN release_artists ra ON ra.release_id = r.id
		WHERE r.title = ? AND ra.artist_id = ?
		ORDER BY r.id`, title, artistID)
	if err != nil {
		return core.ReleaseLookup{}, fmt.Errorf("storage: lookup release %q: %w", title, err)
	}
	defer rows.Close()
	for rows.Next() {
		var m core.ReleaseMatch
		if err := rows.Scan(&m.ID, &m.Title, &m.ReleaseYear, &m.Status); err != nil {
			return core.ReleaseLookup{}, fmt.Errorf("storage: scan release row: %w", err)
		}
		out.Matches = append(out.Matches, m)
	}
	if err := rows.Err(); err != nil {
		return core.ReleaseLookup{}, fmt.Errorf("storage: iterate release rows: %w", err)
	}
	return out, nil
}
