package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// CatalogRelease is an export projection. It deliberately omits purchase,
// location, provenance and free-text notes from the ledger.
type CatalogRelease struct {
	ReleaseID     string            `json:"release_id"`
	Title         string            `json:"title"`
	ReleaseYear   *int              `json:"release_year"`
	ReleaseStatus string            `json:"release_status"`
	CatalogNo     string            `json:"catalog_no"`
	Barcode       string            `json:"barcode"`
	ExternalIDs   []CatalogIdentity `json:"external_ids"`
	Artists       []CatalogArtist   `json:"artists"`
	OwnedItems    []OwnedItem       `json:"owned_items"`
}

type CatalogIdentity struct {
	Provider   string `json:"provider"`
	ExternalID string `json:"external_id"`
}
type CatalogArtist struct {
	ArtistID      string   `json:"artist_id"`
	CanonicalName string   `json:"canonical_name"`
	DisplayName   string   `json:"display_name"`
	Aliases       []string `json:"aliases"`
}
type OwnedItem struct {
	Kind     string `json:"kind"`
	Format   string `json:"format"`
	Count    int    `json:"count"`
	NoteHint string `json:"note_hint"`
}

// ReadCatalog uses three ordered result sets in one read transaction.
// Group by item before joining credits or identities: a rip, backup or
// second credit can never create an ownership row (K2).
func ReadCatalog(ctx context.Context, db *sql.DB) ([]CatalogRelease, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	releases := []CatalogRelease{}
	index := map[string]int{}
	err = scanCatalog(ctx, tx, `
 SELECT r.id,r.title,r.release_year,r.status,coalesce(r.catalog_number,''),coalesce(r.barcode,''),
        i.kind,coalesce(r.format,''),coalesce(min(lower(trim(c.format_summary))),''),
        coalesce(max(lower(trim(c.format_summary))),''),
        length(trim(coalesce(i.notes,'')))>0
 FROM collection_items i JOIN releases r ON r.id=i.release_id
 LEFT JOIN asset_digital_copies c ON c.collection_item_id=i.id AND i.kind='digital'
     AND c.provenance NOT IN ('cd_rip','vinyl_rip') AND trim(c.format_summary)<>''
 WHERE i.status='active'
 GROUP BY i.id ORDER BY r.id,i.kind,i.id`, func(rows *sql.Rows) error {
		r := CatalogRelease{ExternalIDs: []CatalogIdentity{}, Artists: []CatalogArtist{}, OwnedItems: []OwnedItem{}}
		var kind, format, lo, hi string
		var hasNote bool
		if err := rows.Scan(&r.ReleaseID, &r.Title, &r.ReleaseYear, &r.ReleaseStatus, &r.CatalogNo, &r.Barcode,
			&kind, &format, &lo, &hi, &hasNote); err != nil {
			return err
		}
		if _, ok := index[r.ReleaseID]; !ok {
			index[r.ReleaseID] = len(releases)
			releases = append(releases, r)
		}
		release := &releases[index[r.ReleaseID]]
		release.addItem(kind, catalogFormat(kind, format, lo, hi), hasNote)
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = scanCatalog(ctx, tx, `
 SELECT DISTINCT ra.release_id,a.id,a.canonical_name,
        coalesce(nullif(trim(d.value),''),a.canonical_name),aa.alias
 FROM release_artists ra JOIN artists a ON a.id=ra.artist_id
 LEFT JOIN display_preferences d ON d.entity_type='artist' AND d.entity_id=a.id AND d.field='display_name'
 LEFT JOIN artist_aliases aa ON aa.artist_id=a.id
 WHERE EXISTS (SELECT 1 FROM collection_items i WHERE i.release_id=ra.release_id AND i.status='active')
 ORDER BY ra.release_id,a.id,aa.alias`, func(rows *sql.Rows) error {
		var id string
		var alias sql.NullString
		var a CatalogArtist
		if err := rows.Scan(&id, &a.ArtistID, &a.CanonicalName, &a.DisplayName, &alias); err != nil {
			return err
		}
		pos, ok := index[id]
		if !ok {
			return fmt.Errorf("catalog: credit references missing release %q", id)
		}
		r := &releases[pos]
		n := len(r.Artists)
		if n == 0 || r.Artists[n-1].ArtistID != a.ArtistID {
			a.Aliases = []string{}
			r.Artists = append(r.Artists, a)
		}
		last := &r.Artists[len(r.Artists)-1]
		if alias.Valid {
			last.Aliases = append(last.Aliases, alias.String)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = scanCatalog(ctx, tx, `
 SELECT entity_id,provider,external_id FROM external_identities
 WHERE entity_type='release' AND status='active' AND trim(external_id)<>''
 ORDER BY entity_id,provider,external_id`, func(rows *sql.Rows) error {
		var id string
		var x CatalogIdentity
		if err := rows.Scan(&id, &x.Provider, &x.ExternalID); err != nil {
			return err
		}
		if pos, ok := index[id]; ok {
			releases[pos].ExternalIDs = append(releases[pos].ExternalIDs, x)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return releases, nil
}

func scanCatalog(ctx context.Context, tx *sql.Tx, query string, scan func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *CatalogRelease) addItem(kind, format string, hasNote bool) {
	hint := ""
	if hasNote {
		hint = "has_note"
	}
	for i := range r.OwnedItems {
		item := &r.OwnedItems[i]
		if item.Kind == kind && item.Format == format {
			item.Count++
			if hasNote {
				item.NoteHint = hint
			}
			return
		}
	}
	r.OwnedItems = append(r.OwnedItems, OwnedItem{kind, format, 1, hint})
}

// Preserve unknown physical edition names. A digital purchase of the
// same release never inherits a physical carrier such as CD.
func catalogFormat(kind, release, lo, hi string) string {
	f := strings.ToLower(strings.TrimSpace(release))
	if kind == "digital" {
		if lo != hi {
			return "digital"
		}
		if lo != "" {
			f = lo
		}
		switch f {
		case "flac", "alac", "wav", "aiff", "mp3", "aac", "m4a", "dsd", "dsf", "dff", "ogg", "opus":
			return f
		default:
			return "digital"
		}
	}
	switch f {
	case "lp", "vinyl", "vinyl lp", "黑胶", "黑膠":
		return "vinyl"
	case "cd", "compact disc", "audio cd", "cd-da":
		return "cd"
	case "cassette", "mc", "tape", "磁带":
		return "cassette"
	case "":
		return "unknown"
	default:
		return f
	}
}
