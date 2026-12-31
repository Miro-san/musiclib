package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/core"
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// LedgerStore provides transactional, idempotent read/write access to the
// core SQLite ledger tables (migrations 001 and 002). Business rule
// validation stays in internal/core.
type LedgerStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewLedgerStore wraps an open migrated *sql.DB.
func NewLedgerStore(db *sql.DB) *LedgerStore {
	return &LedgerStore{db: db, now: time.Now}
}

func (s *LedgerStore) nowRFC3339() string {
	return formatTimestamp(s.now())
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func intPtrFromNull(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func int64PtrFromNull(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func marshalResult(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("storage: marshal response: %w", err)
	}
	return string(b), nil
}

func unmarshalResult[T any](raw string) (T, error) {
	var out T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, fmt.Errorf("storage: decode replayed response: %w", err)
	}
	return out, nil
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) {
		return se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
	}
	return false
}

// WriteResult wraps a write operation outcome with idempotent replay metadata.
type WriteResult[T any] struct {
	Value    T
	Replayed bool
}

// CreateArtistParams holds pre-validated data for inserting an Artist.
type CreateArtistParams struct {
	ID             string
	CanonicalName  string
	Disambiguation string
	Notes          string
}

func (s *LedgerStore) CreateArtist(ctx context.Context, req IdempotencyRequest, p CreateArtistParams) (WriteResult[core.Artist], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		now := s.nowRFC3339()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO artists (id, canonical_name, disambiguation, notes, version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 1, ?, ?)`,
			p.ID, p.CanonicalName, nullString(p.Disambiguation), nullString(p.Notes), now, now); err != nil {
			return "", nil, fmt.Errorf("insert artist: %w", err)
		}
		out := core.Artist{
			ID:             p.ID,
			CanonicalName:  p.CanonicalName,
			Disambiguation: p.Disambiguation,
			Notes:          p.Notes,
			Version:        1,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := out.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.Artist]{}, err
	}
	val, err := unmarshalResult[core.Artist](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.Artist]{}, err
	}
	return WriteResult[core.Artist]{Value: val, Replayed: res.Replayed}, nil
}

// UpdateArtistParams holds pre-validated data for updating an Artist.
type UpdateArtistParams struct {
	Input core.UpdateArtistInput
}

func (s *LedgerStore) UpdateArtist(ctx context.Context, req IdempotencyRequest, p UpdateArtistParams) (WriteResult[core.Artist], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		clean, err := core.ValidateUpdateArtist(p.Input)
		if err != nil {
			return "", nil, err
		}
		var a core.Artist
		var disamb, notes sql.NullString
		err = tx.QueryRowContext(ctx,
			`SELECT id, canonical_name, disambiguation, notes, version, created_at, updated_at
			 FROM artists WHERE id = ?`, clean.ArtistID).
			Scan(&a.ID, &a.CanonicalName, &disamb, &notes, &a.Version, &a.CreatedAt, &a.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, fmt.Errorf("%w: artist %s", core.ErrNotFound, clean.ArtistID)
		}
		if err != nil {
			return "", nil, fmt.Errorf("storage: get artist %s: %w", clean.ArtistID, err)
		}
		prevVersion := a.Version
		if clean.ExpectedVersion != nil && prevVersion != *clean.ExpectedVersion {
			return "", nil, fmt.Errorf("%w: artist %s version mismatch (expected %d, current %d)",
				core.ErrConflict, a.ID, *clean.ExpectedVersion, prevVersion)
		}
		a.Disambiguation = disamb.String
		a.Notes = notes.String
		if clean.CanonicalName != nil {
			a.CanonicalName = *clean.CanonicalName
		}
		if clean.Disambiguation != nil {
			a.Disambiguation = *clean.Disambiguation
		}
		if clean.Notes != nil {
			a.Notes = *clean.Notes
		}
		now := s.nowRFC3339()
		a.Version++
		a.UpdatedAt = now
		// release_artists.credited_name and display_preferences are untouched (K6).
		execRes, err := tx.ExecContext(ctx,
			`UPDATE artists SET canonical_name = ?, disambiguation = ?, notes = ?, version = ?, updated_at = ?
			 WHERE id = ? AND version = ?`,
			a.CanonicalName, nullString(a.Disambiguation), nullString(a.Notes), a.Version, a.UpdatedAt, a.ID, prevVersion)
		if err != nil {
			return "", nil, fmt.Errorf("update artist: %w", err)
		}
		n, err := execRes.RowsAffected()
		if err != nil {
			return "", nil, fmt.Errorf("update artist rows affected: %w", err)
		}
		if n == 0 {
			return "", nil, fmt.Errorf("%w: artist %s version conflict", core.ErrConflict, a.ID)
		}
		if err := attachArtistExtrasTx(ctx, tx, &a); err != nil {
			return "", nil, err
		}
		raw, err := marshalResult(a)
		if err != nil {
			return "", nil, err
		}
		id := a.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.Artist]{}, err
	}
	val, err := unmarshalResult[core.Artist](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.Artist]{}, err
	}
	return WriteResult[core.Artist]{Value: val, Replayed: res.Replayed}, nil
}

// AddAliasParams holds pre-validated data for inserting an ArtistAlias.
type AddAliasParams struct {
	ID               string
	ArtistID         string
	Alias            string
	Kind             core.AliasKind
	Locale           string
	SourceMetadataID string
}

func (s *LedgerStore) AddAlias(ctx context.Context, req IdempotencyRequest, p AddAliasParams) (WriteResult[core.ArtistAlias], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		exists, err := entityExists(ctx, tx, "artists", p.ArtistID)
		if err != nil {
			return "", nil, err
		}
		if !exists {
			return "", nil, fmt.Errorf("%w: artist %s", core.ErrNotFound, p.ArtistID)
		}
		now := s.nowRFC3339()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO artist_aliases (id, artist_id, alias, kind, locale, source_metadata_id, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.ArtistID, p.Alias, string(p.Kind), nullString(p.Locale), nullString(p.SourceMetadataID), now); err != nil {
			if isUniqueViolation(err) {
				return "", nil, fmt.Errorf("%w: alias %q (%s) already exists for artist %s", core.ErrConflict, p.Alias, p.Kind, p.ArtistID)
			}
			return "", nil, fmt.Errorf("insert artist alias: %w", err)
		}
		out := core.ArtistAlias{
			ID:               p.ID,
			ArtistID:         p.ArtistID,
			Alias:            p.Alias,
			Kind:             p.Kind,
			Locale:           p.Locale,
			SourceMetadataID: p.SourceMetadataID,
			CreatedAt:        now,
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := out.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.ArtistAlias]{}, err
	}
	val, err := unmarshalResult[core.ArtistAlias](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.ArtistAlias]{}, err
	}
	return WriteResult[core.ArtistAlias]{Value: val, Replayed: res.Replayed}, nil
}

// SetDisplayNameParams holds pre-validated data for setting an artist display preference.
type SetDisplayNameParams struct {
	PreferenceID string
	HistoryID    string
	ArtistID     string
	DisplayName  string
	Reason       string
}

func (s *LedgerStore) SetDisplayName(ctx context.Context, req IdempotencyRequest, p SetDisplayNameParams) (WriteResult[core.DisplayPreference], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		exists, err := entityExists(ctx, tx, "artists", p.ArtistID)
		if err != nil {
			return "", nil, err
		}
		if !exists {
			return "", nil, fmt.Errorf("%w: artist %s", core.ErrNotFound, p.ArtistID)
		}
		now := s.nowRFC3339()

		var prefID, oldVal, createdAt string
		var oldNull sql.NullString
		err = tx.QueryRowContext(ctx,
			`SELECT id, value, created_at FROM display_preferences
			 WHERE entity_type = 'artist' AND entity_id = ? AND field = 'display_name'`,
			p.ArtistID).Scan(&prefID, &oldVal, &createdAt)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			prefID = p.PreferenceID
			createdAt = now
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO display_preferences (id, entity_type, entity_id, field, value, reason, decided_at, created_at, updated_at)
				 VALUES (?, 'artist', ?, 'display_name', ?, ?, ?, ?, ?)`,
				prefID, p.ArtistID, p.DisplayName, nullString(p.Reason), now, now, now); err != nil {
				return "", nil, fmt.Errorf("insert display preference: %w", err)
			}
		case err != nil:
			return "", nil, fmt.Errorf("query display preference: %w", err)
		default:
			oldNull = sql.NullString{String: oldVal, Valid: true}
			if _, err := tx.ExecContext(ctx,
				`UPDATE display_preferences SET value = ?, reason = ?, decided_at = ?, updated_at = ?
				 WHERE id = ?`,
				p.DisplayName, nullString(p.Reason), now, now, prefID); err != nil {
				return "", nil, fmt.Errorf("update display preference: %w", err)
			}
		}

		var oldArg any
		if oldNull.Valid {
			oldArg = oldNull.String
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO display_preference_history (id, preference_id, old_value, new_value, reason, decided_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			p.HistoryID, prefID, oldArg, p.DisplayName, nullString(p.Reason), now); err != nil {
			return "", nil, fmt.Errorf("insert display preference history: %w", err)
		}

		out := core.DisplayPreference{
			ID:         prefID,
			EntityType: "artist",
			EntityID:   p.ArtistID,
			Field:      "display_name",
			Value:      p.DisplayName,
			Reason:     p.Reason,
			DecidedAt:  now,
			CreatedAt:  createdAt,
			UpdatedAt:  now,
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := out.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.DisplayPreference]{}, err
	}
	val, err := unmarshalResult[core.DisplayPreference](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.DisplayPreference]{}, err
	}
	return WriteResult[core.DisplayPreference]{Value: val, Replayed: res.Replayed}, nil
}

// CreateReleaseParams holds pre-validated data for creating a pending_confirmation Release.
type CreateReleaseParams struct {
	ID    string
	Input core.CreateReleaseInput
}

func (s *LedgerStore) CreateRelease(ctx context.Context, req IdempotencyRequest, p CreateReleaseParams) (WriteResult[core.Release], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		for _, a := range p.Input.Artists {
			exists, err := entityExists(ctx, tx, "artists", a.ArtistID)
			if err != nil {
				return "", nil, err
			}
			if !exists {
				return "", nil, fmt.Errorf("%w: artist %s", core.ErrNotFound, a.ArtistID)
			}
		}
		now := s.nowRFC3339()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO releases
			 (id, title, label, catalog_number, barcode, release_year, year_precision, release_date_text, country, format, status, notes, version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending_confirmation', ?, 1, ?, ?)`,
			p.ID, p.Input.Title, nullString(p.Input.Label), nullString(p.Input.CatalogNumber),
			nullString(p.Input.Barcode), nullInt(p.Input.ReleaseYear), string(p.Input.YearPrecision),
			nullString(p.Input.ReleaseDateText), nullString(p.Input.Country), nullString(p.Input.Format),
			nullString(p.Input.Notes), now, now); err != nil {
			return "", nil, fmt.Errorf("insert release: %w", err)
		}
		artists := make([]core.ReleaseArtist, 0, len(p.Input.Artists))
		for _, a := range p.Input.Artists {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
				 VALUES (?, ?, ?, ?, ?)`,
				p.ID, a.ArtistID, a.Position, string(a.Role), a.CreditedName); err != nil {
				return "", nil, fmt.Errorf("insert release_artist: %w", err)
			}
			artists = append(artists, core.ReleaseArtist{
				ReleaseID:    p.ID,
				ArtistID:     a.ArtistID,
				Position:     a.Position,
				Role:         a.Role,
				CreditedName: a.CreditedName,
			})
		}
		out := core.Release{
			ID:              p.ID,
			Title:           p.Input.Title,
			Label:           p.Input.Label,
			CatalogNumber:   p.Input.CatalogNumber,
			Barcode:         p.Input.Barcode,
			ReleaseYear:     p.Input.ReleaseYear,
			YearPrecision:   p.Input.YearPrecision,
			ReleaseDateText: p.Input.ReleaseDateText,
			Country:         p.Input.Country,
			Format:          p.Input.Format,
			Status:          core.ReleasePendingConfirmation,
			Notes:           p.Input.Notes,
			Artists:         artists,
			Version:         1,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := out.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.Release]{}, err
	}
	val, err := unmarshalResult[core.Release](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.Release]{}, err
	}
	return WriteResult[core.Release]{Value: val, Replayed: res.Replayed}, nil
}

// ConfirmReleaseParams holds data for promoting a release to confirmed.
type ConfirmReleaseParams struct {
	DecisionID       string
	ReleaseID        string
	Reason           string
	EvidenceJSON     string
	DecidedBy        string
	SourceMetadataID string
}

// ConfirmReleaseResult returns the updated release and its appended audit row.
type ConfirmReleaseResult struct {
	Release  core.Release        `json:"release"`
	Decision core.LedgerDecision `json:"decision"`
}

func (s *LedgerStore) ConfirmRelease(ctx context.Context, req IdempotencyRequest, p ConfirmReleaseParams) (WriteResult[ConfirmReleaseResult], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		rel, err := getReleaseTx(ctx, tx, p.ReleaseID)
		if err != nil {
			return "", nil, err
		}
		if err := core.ValidateConfirmRelease(rel.Status, p.Reason, p.EvidenceJSON, p.DecidedBy); err != nil {
			return "", nil, err
		}
		now := s.nowRFC3339()
		if _, err := tx.ExecContext(ctx,
			`UPDATE releases SET status = 'confirmed', version = version + 1, updated_at = ?
			 WHERE id = ?`,
			now, p.ReleaseID); err != nil {
			return "", nil, fmt.Errorf("confirm release: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO ledger_decisions
			 (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, source_metadata_id, created_at)
			 VALUES (?, 'confirm_release', 'release', ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.DecisionID, p.ReleaseID, p.ReleaseID, p.Reason, p.EvidenceJSON,
			p.DecidedBy, now, nullString(p.SourceMetadataID), now); err != nil {
			return "", nil, fmt.Errorf("insert confirm_release decision: %w", err)
		}
		rel.Status = core.ReleaseConfirmed
		rel.Version++
		rel.UpdatedAt = now
		out := ConfirmReleaseResult{
			Release: rel,
			Decision: core.LedgerDecision{
				ID:               p.DecisionID,
				Action:           core.DecisionConfirmRelease,
				EntityType:       "release",
				EntityID:         p.ReleaseID,
				ReleaseID:        p.ReleaseID,
				Reason:           p.Reason,
				EvidenceJSON:     p.EvidenceJSON,
				DecidedBy:        p.DecidedBy,
				DecidedAt:        now,
				SourceMetadataID: p.SourceMetadataID,
				CreatedAt:        now,
			},
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := rel.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[ConfirmReleaseResult]{}, err
	}
	val, err := unmarshalResult[ConfirmReleaseResult](res.ResponseJSON)
	if err != nil {
		return WriteResult[ConfirmReleaseResult]{}, err
	}
	return WriteResult[ConfirmReleaseResult]{Value: val, Replayed: res.Replayed}, nil
}

// UpdateReleaseParams holds pre-validated data for updating a Release.
type UpdateReleaseParams struct {
	DecisionID string
	Input      core.UpdateReleaseInput
}

// UpdateReleaseResult returns the updated release and optional amendment audit row.
type UpdateReleaseResult struct {
	Release  core.Release         `json:"release"`
	Decision *core.LedgerDecision `json:"decision,omitempty"`
}

func (s *LedgerStore) UpdateRelease(ctx context.Context, req IdempotencyRequest, p UpdateReleaseParams) (WriteResult[UpdateReleaseResult], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		rel, err := getReleaseTx(ctx, tx, p.Input.ReleaseID)
		if err != nil {
			return "", nil, err
		}
		clean, requiresAudit, err := core.ValidateUpdateRelease(p.Input, rel.Status)
		if err != nil {
			return "", nil, err
		}
		prevVersion := rel.Version
		if clean.ExpectedVersion != nil && prevVersion != *clean.ExpectedVersion {
			return "", nil, fmt.Errorf("%w: release %s version mismatch (expected %d, current %d)",
				core.ErrConflict, rel.ID, *clean.ExpectedVersion, prevVersion)
		}

		changes := map[string]any{}
		recordChange := func(field string, before, after any) {
			changes[field] = map[string]any{"before": before, "after": after}
		}

		if clean.Title != nil {
			recordChange("title", rel.Title, *clean.Title)
			rel.Title = *clean.Title
		}
		if clean.Label != nil {
			recordChange("label", rel.Label, *clean.Label)
			rel.Label = *clean.Label
		}
		if clean.CatalogNumber != nil {
			recordChange("catalog_number", rel.CatalogNumber, *clean.CatalogNumber)
			rel.CatalogNumber = *clean.CatalogNumber
		}
		if clean.Barcode != nil {
			recordChange("barcode", rel.Barcode, *clean.Barcode)
			rel.Barcode = *clean.Barcode
		}
		if clean.ClearYear {
			var before any
			if rel.ReleaseYear != nil {
				before = *rel.ReleaseYear
			}
			recordChange("release_year", before, nil)
			rel.ReleaseYear = nil
			if clean.YearPrecision == nil {
				recordChange("year_precision", rel.YearPrecision, core.YearUnknown)
				rel.YearPrecision = core.YearUnknown
			}
		} else if clean.ReleaseYear != nil {
			var before any
			if rel.ReleaseYear != nil {
				before = *rel.ReleaseYear
			}
			v := *clean.ReleaseYear
			recordChange("release_year", before, v)
			rel.ReleaseYear = &v
			if clean.YearPrecision == nil && rel.YearPrecision == core.YearUnknown {
				recordChange("year_precision", rel.YearPrecision, core.YearExact)
				rel.YearPrecision = core.YearExact
			}
		}
		if clean.YearPrecision != nil {
			recordChange("year_precision", rel.YearPrecision, *clean.YearPrecision)
			rel.YearPrecision = *clean.YearPrecision
		}
		if clean.ReleaseDateText != nil {
			recordChange("release_date_text", rel.ReleaseDateText, *clean.ReleaseDateText)
			rel.ReleaseDateText = *clean.ReleaseDateText
		}
		if clean.Country != nil {
			recordChange("country", rel.Country, *clean.Country)
			rel.Country = *clean.Country
		}
		if clean.Format != nil {
			recordChange("format", rel.Format, *clean.Format)
			rel.Format = *clean.Format
		}
		if clean.Notes != nil {
			recordChange("notes", rel.Notes, *clean.Notes)
			rel.Notes = *clean.Notes
		}

		now := s.nowRFC3339()
		rel.Version++
		rel.UpdatedAt = now
		execRes, err := tx.ExecContext(ctx,
			`UPDATE releases
			 SET title = ?, label = ?, catalog_number = ?, barcode = ?,
			     release_year = ?, year_precision = ?, release_date_text = ?,
			     country = ?, format = ?, notes = ?, version = ?, updated_at = ?
			 WHERE id = ? AND version = ?`,
			rel.Title, nullString(rel.Label), nullString(rel.CatalogNumber), nullString(rel.Barcode),
			nullInt(rel.ReleaseYear), string(rel.YearPrecision), nullString(rel.ReleaseDateText),
			nullString(rel.Country), nullString(rel.Format), nullString(rel.Notes),
			rel.Version, rel.UpdatedAt, rel.ID, prevVersion)
		if err != nil {
			return "", nil, fmt.Errorf("update release: %w", err)
		}
		n, err := execRes.RowsAffected()
		if err != nil {
			return "", nil, fmt.Errorf("update release rows affected: %w", err)
		}
		if n == 0 {
			return "", nil, fmt.Errorf("%w: release %s version conflict", core.ErrConflict, rel.ID)
		}

		var decision *core.LedgerDecision
		if requiresAudit {
			evBytes, err := json.Marshal(map[string]any{"changes": changes})
			if err != nil {
				return "", nil, fmt.Errorf("marshal release amendment evidence: %w", err)
			}
			evJSON := string(evBytes)
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO ledger_decisions
				 (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, source_metadata_id, created_at)
				 VALUES (?, 'amend_confirmed_release', 'release', ?, ?, ?, ?, ?, ?, NULL, ?)`,
				p.DecisionID, rel.ID, rel.ID, clean.Reason, evJSON, clean.DecidedBy, now, now); err != nil {
				return "", nil, fmt.Errorf("insert amend_confirmed_release decision: %w", err)
			}
			decision = &core.LedgerDecision{
				ID:           p.DecisionID,
				Action:       core.DecisionAmendConfirmedRelease,
				EntityType:   "release",
				EntityID:     rel.ID,
				ReleaseID:    rel.ID,
				Reason:       clean.Reason,
				EvidenceJSON: evJSON,
				DecidedBy:    clean.DecidedBy,
				DecidedAt:    now,
				CreatedAt:    now,
			}
		}

		out := UpdateReleaseResult{Release: rel, Decision: decision}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := rel.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[UpdateReleaseResult]{}, err
	}
	val, err := unmarshalResult[UpdateReleaseResult](res.ResponseJSON)
	if err != nil {
		return WriteResult[UpdateReleaseResult]{}, err
	}
	return WriteResult[UpdateReleaseResult]{Value: val, Replayed: res.Replayed}, nil
}

// AddItemParams holds data for explicitly claiming a CollectionItem.
type AddItemParams struct {
	ItemID     string
	DecisionID string
	Input      core.AddItemInput
}

// AddItemResult returns the created CollectionItem and its claim audit row.
type AddItemResult struct {
	Item          core.CollectionItem `json:"item"`
	Decision      core.LedgerDecision `json:"decision"`
	ClaimIntent   string              `json:"claim_intent"`
	ExistingCount int                 `json:"existing_count"`
	ClaimOrdinal  int                 `json:"claim_ordinal"`
}

func (s *LedgerStore) AddItem(ctx context.Context, req IdempotencyRequest, p AddItemParams) (WriteResult[AddItemResult], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		exists, err := entityExists(ctx, tx, "releases", p.Input.ReleaseID)
		if err != nil {
			return "", nil, err
		}
		if !exists {
			return "", nil, fmt.Errorf("%w: release %s", core.ErrNotFound, p.Input.ReleaseID)
		}
		var existing int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM collection_items WHERE release_id = ? AND kind = ? AND status = 'active'`,
			p.Input.ReleaseID, string(p.Input.Kind)).Scan(&existing); err != nil {
			return "", nil, fmt.Errorf("count existing collection items: %w", err)
		}
		plan, err := core.ValidateAddItem(p.Input, existing)
		if err != nil {
			return "", nil, err
		}
		now := s.nowRFC3339()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO collection_items
			 (id, release_id, kind, status, acquisition_channel, acquired_on, price_cents, currency, condition, shelf_location, notes, version, created_at, updated_at)
			 VALUES (?, ?, ?, 'active', ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
			p.ItemID, p.Input.ReleaseID, string(p.Input.Kind),
			nullString(p.Input.AcquisitionChannel), nullString(p.Input.AcquiredOn),
			nullInt64(p.Input.PriceCents), nullString(p.Input.Currency),
			nullString(p.Input.Condition), nullString(p.Input.ShelfLocation),
			nullString(p.Input.Notes), now, now); err != nil {
			return "", nil, fmt.Errorf("insert collection_item: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO ledger_decisions
			 (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, source_metadata_id, created_at)
			 VALUES (?, 'claim_collection', 'collection_item', ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.DecisionID, p.ItemID, p.Input.ReleaseID, p.Input.Reason, plan.EvidenceJSON,
			p.Input.DecidedBy, now, nullString(p.Input.SourceMetadataID), now); err != nil {
			return "", nil, fmt.Errorf("insert claim_collection decision: %w", err)
		}
		out := AddItemResult{
			Item: core.CollectionItem{
				ID:                 p.ItemID,
				ReleaseID:          p.Input.ReleaseID,
				Kind:               p.Input.Kind,
				Status:             core.ItemActive,
				AcquisitionChannel: p.Input.AcquisitionChannel,
				AcquiredOn:         p.Input.AcquiredOn,
				PriceCents:         p.Input.PriceCents,
				Currency:           p.Input.Currency,
				Condition:          p.Input.Condition,
				ShelfLocation:      p.Input.ShelfLocation,
				Notes:              p.Input.Notes,
				Version:            1,
				CreatedAt:          now,
				UpdatedAt:          now,
			},
			Decision: core.LedgerDecision{
				ID:               p.DecisionID,
				Action:           core.DecisionClaimCollection,
				EntityType:       "collection_item",
				EntityID:         p.ItemID,
				ReleaseID:        p.Input.ReleaseID,
				Reason:           p.Input.Reason,
				EvidenceJSON:     plan.EvidenceJSON,
				DecidedBy:        p.Input.DecidedBy,
				DecidedAt:        now,
				SourceMetadataID: p.Input.SourceMetadataID,
				CreatedAt:        now,
			},
			ClaimIntent:   plan.ClaimIntent,
			ExistingCount: plan.ExistingCount,
			ClaimOrdinal:  plan.ClaimOrdinal,
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := p.ItemID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[AddItemResult]{}, err
	}
	val, err := unmarshalResult[AddItemResult](res.ResponseJSON)
	if err != nil {
		return WriteResult[AddItemResult]{}, err
	}
	return WriteResult[AddItemResult]{Value: val, Replayed: res.Replayed}, nil
}

func (s *LedgerStore) UpdateItem(ctx context.Context, req IdempotencyRequest, in core.UpdateItemInput) (WriteResult[core.CollectionItem], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		item, err := getItemTx(ctx, tx, in.ItemID)
		if err != nil {
			return "", nil, err
		}
		if item.Status == core.ItemRevoked {
			return "", nil, fmt.Errorf("%w: collection_item %s", core.ErrItemAlreadyRevoked, item.ID)
		}
		prevVersion := item.Version
		if in.ExpectedVersion != nil && prevVersion != *in.ExpectedVersion {
			return "", nil, fmt.Errorf("%w: collection_item %s version mismatch (expected %d, current %d)",
				core.ErrConflict, item.ID, *in.ExpectedVersion, prevVersion)
		}
		if in.AcquisitionChannel != nil {
			item.AcquisitionChannel = *in.AcquisitionChannel
		}
		if in.AcquiredOn != nil {
			item.AcquiredOn = *in.AcquiredOn
		}
		if in.ClearPrice {
			item.PriceCents = nil
		} else if in.PriceCents != nil {
			v := *in.PriceCents
			item.PriceCents = &v
		}
		if in.Currency != nil {
			item.Currency = *in.Currency
		}
		if in.Condition != nil {
			item.Condition = *in.Condition
		}
		if in.ShelfLocation != nil {
			item.ShelfLocation = *in.ShelfLocation
		}
		if in.Notes != nil {
			item.Notes = *in.Notes
		}
		now := s.nowRFC3339()
		item.Version++
		item.UpdatedAt = now
		// Kind and release_id are intentionally omitted from the UPDATE (K2).
		execRes, err := tx.ExecContext(ctx,
			`UPDATE collection_items
			 SET acquisition_channel = ?, acquired_on = ?, price_cents = ?, currency = ?,
			     condition = ?, shelf_location = ?, notes = ?, version = ?, updated_at = ?
			 WHERE id = ? AND version = ?`,
			nullString(item.AcquisitionChannel), nullString(item.AcquiredOn),
			nullInt64(item.PriceCents), nullString(item.Currency),
			nullString(item.Condition), nullString(item.ShelfLocation),
			nullString(item.Notes), item.Version, item.UpdatedAt, item.ID, prevVersion)
		if err != nil {
			return "", nil, fmt.Errorf("update collection_item: %w", err)
		}
		n, err := execRes.RowsAffected()
		if err != nil {
			return "", nil, fmt.Errorf("update collection_item rows affected: %w", err)
		}
		if n == 0 {
			return "", nil, fmt.Errorf("%w: collection_item %s version conflict", core.ErrConflict, item.ID)
		}
		raw, err := marshalResult(item)
		if err != nil {
			return "", nil, err
		}
		id := item.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.CollectionItem]{}, err
	}
	val, err := unmarshalResult[core.CollectionItem](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.CollectionItem]{}, err
	}
	return WriteResult[core.CollectionItem]{Value: val, Replayed: res.Replayed}, nil
}

// RevokeItemParams holds data for soft-revoking an active CollectionItem (K-6).
type RevokeItemParams struct {
	DecisionID string
	Input      core.RevokeItemInput
}

// RevokeItemResult returns the revoked CollectionItem and its append-only audit row.
type RevokeItemResult struct {
	Item     core.CollectionItem `json:"item"`
	Decision core.LedgerDecision `json:"decision"`
}

func (s *LedgerStore) RevokeItem(ctx context.Context, req IdempotencyRequest, p RevokeItemParams) (WriteResult[RevokeItemResult], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		item, err := getItemTx(ctx, tx, p.Input.ItemID)
		if err != nil {
			return "", nil, err
		}
		evJSON, err := core.ValidateRevokeItem(p.Input, item.Status)
		if err != nil {
			return "", nil, err
		}
		prevVersion := item.Version
		if p.Input.ExpectedVersion != nil && prevVersion != *p.Input.ExpectedVersion {
			return "", nil, fmt.Errorf("%w: collection_item %s version mismatch (expected %d, current %d)",
				core.ErrConflict, item.ID, *p.Input.ExpectedVersion, prevVersion)
		}
		now := s.nowRFC3339()
		item.Status = core.ItemRevoked
		item.RevokedAt = now
		item.Version++
		item.UpdatedAt = now
		execRes, err := tx.ExecContext(ctx,
			`UPDATE collection_items
			 SET status = 'revoked', revoked_at = ?, version = ?, updated_at = ?
			 WHERE id = ? AND version = ? AND status = 'active'`,
			item.RevokedAt, item.Version, item.UpdatedAt, item.ID, prevVersion)
		if err != nil {
			return "", nil, fmt.Errorf("revoke collection_item: %w", err)
		}
		n, err := execRes.RowsAffected()
		if err != nil {
			return "", nil, fmt.Errorf("revoke collection_item rows affected: %w", err)
		}
		if n == 0 {
			return "", nil, fmt.Errorf("%w: collection_item %s version or status conflict", core.ErrConflict, item.ID)
		}
		reason := strings.TrimSpace(p.Input.Reason)
		decidedBy := strings.TrimSpace(p.Input.DecidedBy)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO ledger_decisions
			 (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, source_metadata_id, created_at)
			 VALUES (?, 'revoke_collection', 'collection_item', ?, ?, ?, ?, ?, ?, NULL, ?)`,
			p.DecisionID, item.ID, item.ReleaseID, reason, evJSON, decidedBy, now, now); err != nil {
			return "", nil, fmt.Errorf("insert revoke_collection decision: %w", err)
		}
		out := RevokeItemResult{
			Item: item,
			Decision: core.LedgerDecision{
				ID:           p.DecisionID,
				Action:       core.DecisionRevokeCollection,
				EntityType:   "collection_item",
				EntityID:     item.ID,
				ReleaseID:    item.ReleaseID,
				Reason:       reason,
				EvidenceJSON: evJSON,
				DecidedBy:    decidedBy,
				DecidedAt:    now,
				CreatedAt:    now,
			},
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := item.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[RevokeItemResult]{}, err
	}
	val, err := unmarshalResult[RevokeItemResult](res.ResponseJSON)
	if err != nil {
		return WriteResult[RevokeItemResult]{}, err
	}
	return WriteResult[RevokeItemResult]{Value: val, Replayed: res.Replayed}, nil
}

// RecordEvidenceParams holds pre-validated source_metadata fields.
type RecordEvidenceParams struct {
	ID          string
	EntityType  string
	EntityID    string
	Provider    string
	PayloadJSON string
	ContentHash string
	FetchedAt   string
}

func (s *LedgerStore) RecordEvidence(ctx context.Context, req IdempotencyRequest, p RecordEvidenceParams) (WriteResult[core.SourceMetadata], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		table, err := entityTableForType(p.EntityType)
		if err != nil {
			return "", nil, err
		}
		exists, err := entityExists(ctx, tx, table, p.EntityID)
		if err != nil {
			return "", nil, err
		}
		if !exists {
			return "", nil, fmt.Errorf("%w: %s %s", core.ErrNotFound, p.EntityType, p.EntityID)
		}
		now := s.nowRFC3339()
		fetched := p.FetchedAt
		if fetched == "" {
			fetched = now
		}
		var out core.SourceMetadata
		err = tx.QueryRowContext(ctx,
			`SELECT id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at
			 FROM source_metadata
			 WHERE entity_type = ? AND entity_id = ? AND provider = ? AND content_hash = ?`,
			p.EntityType, p.EntityID, p.Provider, p.ContentHash).
			Scan(&out.ID, &out.EntityType, &out.EntityID, &out.Provider, &out.PayloadJSON, &out.ContentHash, &out.FetchedAt, &out.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO source_metadata (id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				p.ID, p.EntityType, p.EntityID, p.Provider, p.PayloadJSON, p.ContentHash, fetched, now); err != nil {
				return "", nil, fmt.Errorf("insert source_metadata: %w", err)
			}
			out = core.SourceMetadata{
				ID:          p.ID,
				EntityType:  p.EntityType,
				EntityID:    p.EntityID,
				Provider:    p.Provider,
				PayloadJSON: p.PayloadJSON,
				ContentHash: p.ContentHash,
				FetchedAt:   fetched,
				CreatedAt:   now,
			}
		} else if err != nil {
			return "", nil, fmt.Errorf("lookup source_metadata: %w", err)
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := out.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.SourceMetadata]{}, err
	}
	val, err := unmarshalResult[core.SourceMetadata](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.SourceMetadata]{}, err
	}
	return WriteResult[core.SourceMetadata]{Value: val, Replayed: res.Replayed}, nil
}

// LinkExternalIdentityParams holds pre-validated data for linking an external ID.
type LinkExternalIdentityParams struct {
	ExtID            string
	DecisionID       string
	Provider         string
	EntityType       string
	EntityID         string
	ExternalID       string
	SourceMetadataID string
	Note             string
	Reason           string
	DecidedBy        string
}

func (s *LedgerStore) LinkExternalIdentity(ctx context.Context, req IdempotencyRequest, p LinkExternalIdentityParams) (WriteResult[core.ExternalIdentity], error) {
	res, err := RunIdempotent(ctx, s.db, req, func(ctx context.Context, tx DBTX) (string, *string, error) {
		table, err := entityTableForType(p.EntityType)
		if err != nil {
			return "", nil, err
		}
		exists, err := entityExists(ctx, tx, table, p.EntityID)
		if err != nil {
			return "", nil, err
		}
		if !exists {
			return "", nil, fmt.Errorf("%w: %s %s", core.ErrNotFound, p.EntityType, p.EntityID)
		}
		now := s.nowRFC3339()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO external_identities
			 (id, provider, entity_type, entity_id, external_id, status, source_metadata_id, first_seen_at, note, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)`,
			p.ExtID, p.Provider, p.EntityType, p.EntityID, p.ExternalID,
			nullString(p.SourceMetadataID), now, nullString(p.Note), now, now); err != nil {
			if isUniqueViolation(err) {
				return "", nil, fmt.Errorf("%w: active external identity (%s, %s, %s) already linked", core.ErrConflict, p.Provider, p.EntityType, p.ExternalID)
			}
			return "", nil, fmt.Errorf("insert external_identity: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO identity_decisions
			 (id, external_identity_id, action, provider, entity_type, external_id, internal_id, reason, decided_by, decided_at, evidence_source_metadata_id, created_at)
			 VALUES (?, ?, 'link', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.DecisionID, p.ExtID, p.Provider, p.EntityType, p.ExternalID, p.EntityID,
			p.Reason, p.DecidedBy, now, nullString(p.SourceMetadataID), now); err != nil {
			return "", nil, fmt.Errorf("insert identity_decision: %w", err)
		}
		out := core.ExternalIdentity{
			ID:               p.ExtID,
			Provider:         p.Provider,
			EntityType:       p.EntityType,
			EntityID:         p.EntityID,
			ExternalID:       p.ExternalID,
			Status:           core.ExtIDActive,
			SourceMetadataID: p.SourceMetadataID,
			FirstSeenAt:      now,
			Note:             p.Note,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		raw, err := marshalResult(out)
		if err != nil {
			return "", nil, err
		}
		id := out.ID
		return raw, &id, nil
	})
	if err != nil {
		return WriteResult[core.ExternalIdentity]{}, err
	}
	val, err := unmarshalResult[core.ExternalIdentity](res.ResponseJSON)
	if err != nil {
		return WriteResult[core.ExternalIdentity]{}, err
	}
	return WriteResult[core.ExternalIdentity]{Value: val, Replayed: res.Replayed}, nil
}

// --- Read queries ---

func (s *LedgerStore) GetArtist(ctx context.Context, id string) (core.Artist, error) {
	var a core.Artist
	var disamb, notes sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, canonical_name, disambiguation, notes, version, created_at, updated_at
		 FROM artists WHERE id = ?`, id).
		Scan(&a.ID, &a.CanonicalName, &disamb, &notes, &a.Version, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Artist{}, fmt.Errorf("%w: artist %s", core.ErrNotFound, id)
	}
	if err != nil {
		return core.Artist{}, fmt.Errorf("storage: get artist %s: %w", id, err)
	}
	a.Disambiguation = disamb.String
	a.Notes = notes.String
	if err := s.attachArtistExtras(ctx, &a); err != nil {
		return core.Artist{}, err
	}
	return a, nil
}

func (s *LedgerStore) FindArtists(ctx context.Context, query string) ([]core.Artist, error) {
	q := strings.TrimSpace(query)
	var rows *sql.Rows
	var err error
	if q == "" {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, canonical_name, disambiguation, notes, version, created_at, updated_at
			 FROM artists ORDER BY canonical_name ASC, id ASC`)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT a.id, a.canonical_name, a.disambiguation, a.notes, a.version, a.created_at, a.updated_at
			 FROM artists a
			 WHERE a.canonical_name = ?
			    OR EXISTS (SELECT 1 FROM artist_aliases al WHERE al.artist_id = a.id AND al.alias = ?)
			 ORDER BY a.canonical_name ASC, a.id ASC`, q, q)
	}
	if err != nil {
		return nil, fmt.Errorf("storage: find artists: %w", err)
	}
	defer rows.Close()
	out := []core.Artist{}
	for rows.Next() {
		var a core.Artist
		var disamb, notes sql.NullString
		if err := rows.Scan(&a.ID, &a.CanonicalName, &disamb, &notes, &a.Version, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan artist: %w", err)
		}
		a.Disambiguation = disamb.String
		a.Notes = notes.String
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: iterate artists: %w", err)
	}
	for i := range out {
		if err := s.attachArtistExtras(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *LedgerStore) attachArtistExtras(ctx context.Context, a *core.Artist) error {
	return attachArtistExtrasTx(ctx, s.db, a)
}

func attachArtistExtrasTx(ctx context.Context, q DBTX, a *core.Artist) error {
	var dn string
	err := q.QueryRowContext(ctx,
		`SELECT value FROM display_preferences
		 WHERE entity_type = 'artist' AND entity_id = ? AND field = 'display_name'`, a.ID).Scan(&dn)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("storage: load display_name for %s: %w", a.ID, err)
	}
	a.DisplayName = dn

	rows, err := q.QueryContext(ctx,
		`SELECT id, artist_id, alias, kind, locale, source_metadata_id, created_at
		 FROM artist_aliases WHERE artist_id = ? ORDER BY kind ASC, alias ASC, id ASC`, a.ID)
	if err != nil {
		return fmt.Errorf("storage: load aliases for %s: %w", a.ID, err)
	}
	defer rows.Close()
	for rows.Next() {
		var al core.ArtistAlias
		var kind string
		var locale, srcID sql.NullString
		if err := rows.Scan(&al.ID, &al.ArtistID, &al.Alias, &kind, &locale, &srcID, &al.CreatedAt); err != nil {
			return fmt.Errorf("storage: scan alias: %w", err)
		}
		al.Kind = core.AliasKind(kind)
		al.Locale = locale.String
		al.SourceMetadataID = srcID.String
		a.Aliases = append(a.Aliases, al)
	}
	return rows.Err()
}

func (s *LedgerStore) GetRelease(ctx context.Context, id string) (core.Release, error) {
	return getReleaseTx(ctx, s.db, id)
}

func getReleaseTx(ctx context.Context, q DBTX, id string) (core.Release, error) {
	var r core.Release
	var label, catNo, barcode, dateText, country, format, notes sql.NullString
	var year sql.NullInt64
	var prec, status string
	err := q.QueryRowContext(ctx,
		`SELECT id, title, label, catalog_number, barcode, release_year, year_precision,
		        release_date_text, country, format, status, notes, version, created_at, updated_at
		 FROM releases WHERE id = ?`, id).
		Scan(&r.ID, &r.Title, &label, &catNo, &barcode, &year, &prec,
			&dateText, &country, &format, &status, &notes, &r.Version, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Release{}, fmt.Errorf("%w: release %s", core.ErrNotFound, id)
	}
	if err != nil {
		return core.Release{}, fmt.Errorf("storage: get release %s: %w", id, err)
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

	rows, err := q.QueryContext(ctx,
		`SELECT release_id, artist_id, position, role, credited_name
		 FROM release_artists WHERE release_id = ? ORDER BY position ASC, artist_id ASC`, id)
	if err != nil {
		return core.Release{}, fmt.Errorf("storage: load release_artists for %s: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var ra core.ReleaseArtist
		var role string
		if err := rows.Scan(&ra.ReleaseID, &ra.ArtistID, &ra.Position, &role, &ra.CreditedName); err != nil {
			return core.Release{}, fmt.Errorf("storage: scan release_artist: %w", err)
		}
		ra.Role = core.ArtistRole(role)
		r.Artists = append(r.Artists, ra)
	}
	if err := rows.Err(); err != nil {
		return core.Release{}, err
	}
	return r, nil
}

// ReleaseFilter filters FindReleaseCandidates. Empty fields are ignored.
type ReleaseFilter struct {
	Title         string
	ArtistID      string
	Barcode       string
	CatalogNumber string
	Status        core.ReleaseStatus
}

func (s *LedgerStore) FindReleaseCandidates(ctx context.Context, f ReleaseFilter) ([]core.Release, error) {
	var where []string
	var args []any
	if v := strings.TrimSpace(f.Title); v != "" {
		where = append(where, "r.title = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.ArtistID); v != "" {
		where = append(where, "EXISTS (SELECT 1 FROM release_artists ra WHERE ra.release_id = r.id AND ra.artist_id = ?)")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Barcode); v != "" {
		where = append(where, "r.barcode = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.CatalogNumber); v != "" {
		where = append(where, "r.catalog_number = ?")
		args = append(args, v)
	}
	if f.Status != "" {
		where = append(where, "r.status = ?")
		args = append(args, string(f.Status))
	}
	query := "SELECT r.id FROM releases r"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY r.title ASC, r.id ASC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("storage: find releases: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: scan release id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]core.Release, 0, len(ids))
	for _, id := range ids {
		r, err := getReleaseTx(ctx, s.db, id)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// ItemDetail bundles a CollectionItem with its Release and audit decisions.
type ItemDetail struct {
	Item           core.CollectionItem  `json:"item"`
	Release        core.Release         `json:"release"`
	ClaimDecision  *core.LedgerDecision `json:"claim_decision,omitempty"`
	RevokeDecision *core.LedgerDecision `json:"revoke_decision,omitempty"`
}

func (s *LedgerStore) GetItem(ctx context.Context, id string) (ItemDetail, error) {
	it, err := getItemTx(ctx, s.db, id)
	if err != nil {
		return ItemDetail{}, err
	}
	rel, err := getReleaseTx(ctx, s.db, it.ReleaseID)
	if err != nil {
		return ItemDetail{}, err
	}
	detail := ItemDetail{Item: it, Release: rel}
	dec, err := s.getItemDecisionByAction(ctx, id, core.DecisionClaimCollection)
	if err != nil {
		return ItemDetail{}, err
	}
	detail.ClaimDecision = dec
	revDec, err := s.getItemDecisionByAction(ctx, id, core.DecisionRevokeCollection)
	if err != nil {
		return ItemDetail{}, err
	}
	detail.RevokeDecision = revDec
	return detail, nil
}

func getItemTx(ctx context.Context, q DBTX, id string) (core.CollectionItem, error) {
	var it core.CollectionItem
	var kind, status string
	var revokedAt, ch, on, cur, cond, shelf, notes sql.NullString
	var price sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT id, release_id, kind, status, revoked_at, acquisition_channel, acquired_on, price_cents,
		        currency, condition, shelf_location, notes, version, created_at, updated_at
		 FROM collection_items WHERE id = ?`, id).
		Scan(&it.ID, &it.ReleaseID, &kind, &status, &revokedAt, &ch, &on, &price, &cur, &cond, &shelf, &notes, &it.Version, &it.CreatedAt, &it.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return core.CollectionItem{}, fmt.Errorf("%w: collection_item %s", core.ErrNotFound, id)
	}
	if err != nil {
		return core.CollectionItem{}, fmt.Errorf("storage: get collection_item %s: %w", id, err)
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
	return it, nil
}

func (s *LedgerStore) getItemDecisionByAction(ctx context.Context, itemID string, action core.LedgerDecisionAction) (*core.LedgerDecision, error) {
	var d core.LedgerDecision
	var act string
	var srcID sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, action, entity_type, entity_id, release_id, reason, evidence_json,
		        decided_by, decided_at, source_metadata_id, created_at
		 FROM ledger_decisions
		 WHERE action = ? AND entity_type = 'collection_item' AND entity_id = ?`, string(action), itemID).
		Scan(&d.ID, &act, &d.EntityType, &d.EntityID, &d.ReleaseID, &d.Reason,
			&d.EvidenceJSON, &d.DecidedBy, &d.DecidedAt, &srcID, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("storage: load %s decision for %s: %w", action, itemID, err)
	}
	d.Action = core.LedgerDecisionAction(act)
	d.SourceMetadataID = srcID.String
	return &d, nil
}

// ItemFilter filters ListItems with stable (created_at, id) cursor pagination.
type ItemFilter struct {
	Kind           core.CollectionKind
	Status         core.CollectionItemStatus
	IncludeRevoked bool
	ReleaseID      string
	ReleaseStatus  core.ReleaseStatus
	ArtistID       string
	Query          string
	Limit          int
	Cursor         string
}

func escapeLikePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

type itemCursor struct {
	CreatedAt string `json:"c"`
	ID        string `json:"i"`
}

func encodeItemCursor(c itemCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeItemCursor(raw string) (itemCursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return itemCursor{}, fmt.Errorf("%w: invalid cursor", core.ErrInvalidInput)
	}
	var c itemCursor
	if err := json.Unmarshal(b, &c); err != nil || c.CreatedAt == "" || c.ID == "" {
		return itemCursor{}, fmt.Errorf("%w: invalid cursor payload", core.ErrInvalidInput)
	}
	return c, nil
}

// ItemPage is one deterministic page of CollectionItems.
type ItemPage struct {
	Items      []core.CollectionItem `json:"items"`
	NextCursor string                `json:"next_cursor,omitempty"`
}

func (s *LedgerStore) ListItems(ctx context.Context, f ItemFilter) (ItemPage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	var where []string
	var args []any
	if f.Kind != "" {
		if !core.ValidCollectionKind(f.Kind) {
			return ItemPage{}, fmt.Errorf("%w: invalid kind %q", core.ErrInvalidInput, f.Kind)
		}
		where = append(where, "ci.kind = ?")
		args = append(args, string(f.Kind))
	}
	if f.Status != "" {
		if !core.ValidCollectionItemStatus(f.Status) {
			return ItemPage{}, fmt.Errorf("%w: invalid item status %q", core.ErrInvalidInput, f.Status)
		}
		where = append(where, "ci.status = ?")
		args = append(args, string(f.Status))
	} else if !f.IncludeRevoked {
		where = append(where, "ci.status = 'active'")
	}
	if v := strings.TrimSpace(f.ReleaseID); v != "" {
		where = append(where, "ci.release_id = ?")
		args = append(args, v)
	}
	if f.ReleaseStatus != "" {
		if !core.ValidReleaseStatus(f.ReleaseStatus) {
			return ItemPage{}, fmt.Errorf("%w: invalid release status %q", core.ErrInvalidInput, f.ReleaseStatus)
		}
		where = append(where, "r.status = ?")
		args = append(args, string(f.ReleaseStatus))
	}
	if v := strings.TrimSpace(f.ArtistID); v != "" {
		where = append(where, "EXISTS (SELECT 1 FROM release_artists ra WHERE ra.release_id = ci.release_id AND ra.artist_id = ?)")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Query); v != "" {
		pat := "%" + escapeLikePattern(v) + "%"
		where = append(where, `(
			LOWER(r.title) LIKE LOWER(?) ESCAPE '\'
			OR EXISTS (
				SELECT 1 FROM release_artists ra
				JOIN artists a ON a.id = ra.artist_id
				WHERE ra.release_id = ci.release_id
				  AND (
					LOWER(ra.credited_name) LIKE LOWER(?) ESCAPE '\'
					OR LOWER(a.canonical_name) LIKE LOWER(?) ESCAPE '\'
					OR EXISTS (
						SELECT 1 FROM artist_aliases al
						WHERE al.artist_id = a.id AND LOWER(al.alias) LIKE LOWER(?) ESCAPE '\'
					)
					OR EXISTS (
						SELECT 1 FROM display_preferences dp
						WHERE dp.entity_type = 'artist' AND dp.entity_id = a.id AND dp.field = 'display_name'
						  AND LOWER(dp.value) LIKE LOWER(?) ESCAPE '\'
					)
				  )
			)
		)`)
		args = append(args, pat, pat, pat, pat, pat)
	}
	if f.Cursor != "" {
		cur, err := decodeItemCursor(f.Cursor)
		if err != nil {
			return ItemPage{}, err
		}
		where = append(where, "(ci.created_at > ? OR (ci.created_at = ? AND ci.id > ?))")
		args = append(args, cur.CreatedAt, cur.CreatedAt, cur.ID)
	}
	query := `SELECT ci.id, ci.release_id, ci.kind, ci.status, ci.revoked_at, ci.acquisition_channel, ci.acquired_on, ci.price_cents,
	                 ci.currency, ci.condition, ci.shelf_location, ci.notes, ci.version, ci.created_at, ci.updated_at
	          FROM collection_items ci
	          JOIN releases r ON r.id = ci.release_id`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY ci.created_at ASC, ci.id ASC LIMIT ?"
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ItemPage{}, fmt.Errorf("storage: list collection_items: %w", err)
	}
	defer rows.Close()
	items := []core.CollectionItem{}
	for rows.Next() {
		var it core.CollectionItem
		var kind, status string
		var revokedAt, ch, on, cur, cond, shelf, notes sql.NullString
		var price sql.NullInt64
		if err := rows.Scan(&it.ID, &it.ReleaseID, &kind, &status, &revokedAt, &ch, &on, &price, &cur, &cond, &shelf, &notes, &it.Version, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return ItemPage{}, fmt.Errorf("storage: scan collection_item: %w", err)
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
	if err := rows.Err(); err != nil {
		return ItemPage{}, err
	}
	var next string
	if len(items) > limit {
		last := items[limit-1]
		items = items[:limit]
		next = encodeItemCursor(itemCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	return ItemPage{Items: items, NextCursor: next}, nil
}

// LoadItemsAndReleases loads all collection_items and their referenced
// releases so the application layer can compute stats via core.ComputeCollectionStats.
func (s *LedgerStore) LoadItemsAndReleases(ctx context.Context) ([]core.CollectionItem, map[string]core.Release, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, fmt.Errorf("storage: begin read-only tx for stats: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	items := []core.CollectionItem{}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, release_id, kind, status, revoked_at, acquisition_channel, acquired_on, price_cents,
		        currency, condition, shelf_location, notes, version, created_at, updated_at
		 FROM collection_items ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("storage: load items for stats: %w", err)
	}
	for rows.Next() {
		var it core.CollectionItem
		var kind, status string
		var revokedAt, ch, on, cur, cond, shelf, notes sql.NullString
		var price sql.NullInt64
		if err := rows.Scan(&it.ID, &it.ReleaseID, &kind, &status, &revokedAt, &ch, &on, &price, &cur, &cond, &shelf, &notes, &it.Version, &it.CreatedAt, &it.UpdatedAt); err != nil {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("storage: scan item for stats: %w", err)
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
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, nil, fmt.Errorf("storage: close item rows for stats: %w", err)
	}

	releases := make(map[string]core.Release)
	rRows, err := tx.QueryContext(ctx,
		`SELECT id, title, status, year_precision, version, created_at, updated_at FROM releases`)
	if err != nil {
		return nil, nil, fmt.Errorf("storage: load releases for stats: %w", err)
	}
	for rRows.Next() {
		var r core.Release
		var st, prec string
		if err := rRows.Scan(&r.ID, &r.Title, &st, &prec, &r.Version, &r.CreatedAt, &r.UpdatedAt); err != nil {
			_ = rRows.Close()
			return nil, nil, fmt.Errorf("storage: scan release for stats: %w", err)
		}
		r.Status = core.ReleaseStatus(st)
		r.YearPrecision = core.YearPrecision(prec)
		releases[r.ID] = r
	}
	if err := rRows.Err(); err != nil {
		_ = rRows.Close()
		return nil, nil, err
	}
	if err := rRows.Close(); err != nil {
		return nil, nil, fmt.Errorf("storage: close release rows for stats: %w", err)
	}
	return items, releases, nil
}

func (s *LedgerStore) ListDecisions(ctx context.Context, releaseID string) ([]core.LedgerDecision, error) {
	var rows *sql.Rows
	var err error
	if strings.TrimSpace(releaseID) == "" {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, action, entity_type, entity_id, release_id, reason, evidence_json,
			        decided_by, decided_at, source_metadata_id, created_at
			 FROM ledger_decisions ORDER BY decided_at ASC, id ASC`)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, action, entity_type, entity_id, release_id, reason, evidence_json,
			        decided_by, decided_at, source_metadata_id, created_at
			 FROM ledger_decisions WHERE release_id = ? ORDER BY decided_at ASC, id ASC`, releaseID)
	}
	if err != nil {
		return nil, fmt.Errorf("storage: list ledger_decisions: %w", err)
	}
	defer rows.Close()
	out := []core.LedgerDecision{}
	for rows.Next() {
		var d core.LedgerDecision
		var action string
		var srcID sql.NullString
		if err := rows.Scan(&d.ID, &action, &d.EntityType, &d.EntityID, &d.ReleaseID, &d.Reason,
			&d.EvidenceJSON, &d.DecidedBy, &d.DecidedAt, &srcID, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan ledger_decision: %w", err)
		}
		d.Action = core.LedgerDecisionAction(action)
		d.SourceMetadataID = srcID.String
		out = append(out, d)
	}
	return out, rows.Err()
}

func entityTableForType(entityType string) (string, error) {
	switch entityType {
	case "artist":
		return "artists", nil
	case "release":
		return "releases", nil
	case "collection_item":
		return "collection_items", nil
	default:
		return "", fmt.Errorf("%w: unsupported entity_type %q", core.ErrInvalidInput, entityType)
	}
}

func entityExists(ctx context.Context, q DBTX, table, id string) (bool, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE id = ?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("storage: check %s(%s): %w", table, id, err)
	}
	return n > 0, nil
}

// IdempotencyRecord exposes a persisted idempotency row for read-only replay
// checks across multi-step application orchestrations.
type IdempotencyRecord struct {
	Scope        string
	Key          string
	RequestHash  string
	ResponseJSON string
	EntityID     *string
}

// LookupIdempotencyRecord reads an existing idempotency_keys entry without
// opening a write transaction.
func (s *LedgerStore) LookupIdempotencyRecord(ctx context.Context, scope, key string) (IdempotencyRecord, bool, error) {
	row, found, err := lookupIdempotencyRow(ctx, s.db, scope, key)
	if err != nil || !found {
		return IdempotencyRecord{}, found, err
	}
	return IdempotencyRecord{
		Scope:        scope,
		Key:          key,
		RequestHash:  row.requestHash,
		ResponseJSON: row.responseJSON,
		EntityID:     row.entityID,
	}, true, nil
}

// FindArtistsExactCI returns all artists whose canonical_name matches name
// case-insensitively after trimming whitespace (never merges homonymous rows).
func (s *LedgerStore) FindArtistsExactCI(ctx context.Context, name string) ([]core.Artist, error) {
	q := strings.TrimSpace(name)
	if q == "" {
		return []core.Artist{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, canonical_name, disambiguation, notes, version, created_at, updated_at
		   FROM artists
		  WHERE LOWER(TRIM(canonical_name)) = LOWER(TRIM(?))
		  ORDER BY created_at ASC, id ASC`, q)
	if err != nil {
		return nil, fmt.Errorf("storage: find exact artists: %w", err)
	}
	defer rows.Close()
	out := []core.Artist{}
	for rows.Next() {
		var a core.Artist
		var disamb, notes sql.NullString
		if err := rows.Scan(&a.ID, &a.CanonicalName, &disamb, &notes, &a.Version, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan exact artist: %w", err)
		}
		a.Disambiguation = disamb.String
		a.Notes = notes.String
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: iterate exact artists: %w", err)
	}
	for i := range out {
		if err := s.attachArtistExtras(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// FindReleasesByExternalID returns releases linked to an active external identity
// matching (provider, externalID).
func (s *LedgerStore) FindReleasesByExternalID(ctx context.Context, provider, externalID string) ([]core.Release, error) {
	prov := strings.TrimSpace(provider)
	extID := strings.TrimSpace(externalID)
	if prov == "" || extID == "" {
		return []core.Release{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT entity_id
		   FROM external_identities
		  WHERE entity_type = 'release'
		    AND status = 'active'
		    AND LOWER(provider) = LOWER(?)
		    AND external_id = ?
		  ORDER BY entity_id ASC`, prov, extID)
	if err != nil {
		return nil, fmt.Errorf("storage: find releases by external_id (%s, %s): %w", prov, extID, err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: scan release id by external_id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]core.Release, 0, len(ids))
	for _, id := range ids {
		r, err := getReleaseTx(ctx, s.db, id)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// FindReleasesByNormalizedBarcode returns releases whose barcode matches
// normalizedBarcode after removing spaces, hyphens, underscores, and tabs.
func (s *LedgerStore) FindReleasesByNormalizedBarcode(ctx context.Context, normalizedBarcode string) ([]core.Release, error) {
	bc := strings.TrimSpace(normalizedBarcode)
	if bc == "" {
		return []core.Release{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id
		   FROM releases
		  WHERE barcode IS NOT NULL
		    AND REPLACE(REPLACE(REPLACE(REPLACE(TRIM(barcode), '-', ''), ' ', ''), '_', ''), char(9), '') = ?
		  ORDER BY created_at ASC, id ASC`, bc)
	if err != nil {
		return nil, fmt.Errorf("storage: find releases by normalized barcode: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: scan release id by barcode: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]core.Release, 0, len(ids))
	for _, id := range ids {
		r, err := getReleaseTx(ctx, s.db, id)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// FindReleasesByArtistAndTitleCI returns releases linked to artistID whose title
// matches title case-insensitively after trimming whitespace.
func (s *LedgerStore) FindReleasesByArtistAndTitleCI(ctx context.Context, artistID, title string) ([]core.Release, error) {
	aid := strings.TrimSpace(artistID)
	t := strings.TrimSpace(title)
	if aid == "" || t == "" {
		return []core.Release{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id
		   FROM releases r
		  WHERE LOWER(TRIM(r.title)) = LOWER(TRIM(?))
		    AND EXISTS (SELECT 1 FROM release_artists ra WHERE ra.release_id = r.id AND ra.artist_id = ?)
		  ORDER BY r.created_at ASC, r.id ASC`, t, aid)
	if err != nil {
		return nil, fmt.Errorf("storage: find releases by artist and title: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: scan release id by artist/title: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]core.Release, 0, len(ids))
	for _, id := range ids {
		r, err := getReleaseTx(ctx, s.db, id)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// FindActiveItemsByReleaseIDs loads active collection_items grouped by release_id.
func (s *LedgerStore) FindActiveItemsByReleaseIDs(ctx context.Context, releaseIDs []string) (map[string][]core.CollectionItem, error) {
	out := make(map[string][]core.CollectionItem)
	seen := make(map[string]bool, len(releaseIDs))
	uniq := make([]string, 0, len(releaseIDs))
	for _, id := range releaseIDs {
		t := strings.TrimSpace(id)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		uniq = append(uniq, t)
	}
	if len(uniq) == 0 {
		return out, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(uniq)), ",")
	args := make([]any, len(uniq))
	for i, id := range uniq {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, release_id, kind, status, revoked_at, acquisition_channel, acquired_on, price_cents,
		        currency, condition, shelf_location, notes, version, created_at, updated_at
		   FROM collection_items
		  WHERE status = 'active'
		    AND release_id IN (`+placeholders+`)
		  ORDER BY created_at ASC, id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("storage: find active items by release ids: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var it core.CollectionItem
		var kind, status string
		var revokedAt, ch, on, cur, cond, shelf, notes sql.NullString
		var price sql.NullInt64
		if err := rows.Scan(&it.ID, &it.ReleaseID, &kind, &status, &revokedAt, &ch, &on, &price, &cur, &cond, &shelf, &notes, &it.Version, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan active item: %w", err)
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
		out[it.ReleaseID] = append(out[it.ReleaseID], it)
	}
	return out, rows.Err()
}
