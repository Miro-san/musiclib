package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors returned by pure ledger validation rules.
var (
	ErrInvalidInput                = errors.New("core: invalid input")
	ErrNotFound                    = errors.New("core: not found")
	ErrConflict                    = errors.New("core: conflict")
	ErrAdditionalCopyRequired      = errors.New("core: existing copy found; explicit additional_copy intent is required")
	ErrNoExistingCopyForAdditional = errors.New("core: additional_copy requested but no existing copy of same release and kind exists")
	ErrReleaseAlreadyConfirmed     = errors.New("core: release is already confirmed")
	ErrItemAlreadyRevoked          = errors.New("core: collection item is already revoked")
	ErrBarcodeNotExternalID        = errors.New("core: barcode is release evidence, not an external identity provider")
)

// AliasKind classifies an artist alias.
type AliasKind string

const (
	AliasAlternate       AliasKind = "alternate"
	AliasTransliteration AliasKind = "transliteration"
	AliasSourceCredit    AliasKind = "source_credit"
	AliasPersonal        AliasKind = "personal"
	AliasMisspelling     AliasKind = "misspelling"
)

func ValidAliasKind(k AliasKind) bool {
	switch k {
	case AliasAlternate, AliasTransliteration, AliasSourceCredit, AliasPersonal, AliasMisspelling:
		return true
	default:
		return false
	}
}

// ReleaseStatus tracks confirmation state for a specific edition (K3).
type ReleaseStatus string

const (
	ReleaseConfirmed           ReleaseStatus = "confirmed"
	ReleasePendingConfirmation ReleaseStatus = "pending_confirmation"
)

func ValidReleaseStatus(s ReleaseStatus) bool {
	return s == ReleaseConfirmed || s == ReleasePendingConfirmation
}

// YearPrecision records how accurate Release.ReleaseYear is.
type YearPrecision string

const (
	YearExact   YearPrecision = "exact"
	YearCirca   YearPrecision = "circa"
	YearDecade  YearPrecision = "decade"
	YearUnknown YearPrecision = "unknown"
)

func ValidYearPrecision(p YearPrecision) bool {
	switch p {
	case YearExact, YearCirca, YearDecade, YearUnknown:
		return true
	default:
		return false
	}
}

// ArtistRole classifies an artist's credit on a release.
type ArtistRole string

const (
	RoleMain      ArtistRole = "main"
	RoleFeatured  ArtistRole = "featured"
	RoleProducer  ArtistRole = "producer"
	RoleComposer  ArtistRole = "composer"
	RoleConductor ArtistRole = "conductor"
	RoleEnsemble  ArtistRole = "ensemble"
	RoleOther     ArtistRole = "other"
)

func ValidArtistRole(r ArtistRole) bool {
	switch r {
	case RoleMain, RoleFeatured, RoleProducer, RoleComposer, RoleConductor, RoleEnsemble, RoleOther:
		return true
	default:
		return false
	}
}

// CollectionKind distinguishes physical copies from independently acquired
// digital editions (K2). It is immutable once a CollectionItem is created.
type CollectionKind string

const (
	KindPhysical CollectionKind = "physical"
	KindDigital  CollectionKind = "digital"
)

func ValidCollectionKind(k CollectionKind) bool {
	return k == KindPhysical || k == KindDigital
}

// ExternalIdentityStatus tracks the lifecycle of an external ID mapping.
type ExternalIdentityStatus string

const (
	ExtIDActive     ExternalIdentityStatus = "active"
	ExtIDSuperseded ExternalIdentityStatus = "superseded"
	ExtIDConflict   ExternalIdentityStatus = "conflict"
)

// CollectionItemStatus tracks whether a claimed CollectionItem is currently
// part of the active collection or has been soft-revoked (K-6).
type CollectionItemStatus string

const (
	ItemActive  CollectionItemStatus = "active"
	ItemRevoked CollectionItemStatus = "revoked"
)

func ValidCollectionItemStatus(s CollectionItemStatus) bool {
	return s == ItemActive || s == ItemRevoked
}

// LedgerDecisionAction names a branch-agnostic append-only audit action.
type LedgerDecisionAction string

const (
	DecisionClaimCollection       LedgerDecisionAction = "claim_collection"
	DecisionConfirmRelease        LedgerDecisionAction = "confirm_release"
	DecisionRevokeCollection      LedgerDecisionAction = "revoke_collection"
	DecisionAmendConfirmedRelease LedgerDecisionAction = "amend_confirmed_release"
)

// Core ledger entities aligned with SQLite migrations 001 and 002.

type Artist struct {
	ID             string        `json:"id"`
	CanonicalName  string        `json:"canonical_name"`
	Disambiguation string        `json:"disambiguation,omitempty"`
	Notes          string        `json:"notes,omitempty"`
	DisplayName    string        `json:"display_name,omitempty"`
	Aliases        []ArtistAlias `json:"aliases,omitempty"`
	Version        int           `json:"version"`
	CreatedAt      string        `json:"created_at"`
	UpdatedAt      string        `json:"updated_at"`
}

type ArtistAlias struct {
	ID               string    `json:"id"`
	ArtistID         string    `json:"artist_id"`
	Alias            string    `json:"alias"`
	Kind             AliasKind `json:"kind"`
	Locale           string    `json:"locale,omitempty"`
	SourceMetadataID string    `json:"source_metadata_id,omitempty"`
	CreatedAt        string    `json:"created_at"`
}

type DisplayPreference struct {
	ID         string `json:"id"`
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	Field      string `json:"field"`
	Value      string `json:"value"`
	Reason     string `json:"reason,omitempty"`
	DecidedAt  string `json:"decided_at"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

type DisplayPreferenceHistory struct {
	ID           string `json:"id"`
	PreferenceID string `json:"preference_id"`
	OldValue     string `json:"old_value,omitempty"`
	NewValue     string `json:"new_value"`
	Reason       string `json:"reason,omitempty"`
	DecidedAt    string `json:"decided_at"`
}

type ReleaseArtist struct {
	ReleaseID    string     `json:"release_id"`
	ArtistID     string     `json:"artist_id"`
	Position     int        `json:"position"`
	Role         ArtistRole `json:"role"`
	CreditedName string     `json:"credited_name"`
}

type Release struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Label           string          `json:"label,omitempty"`
	CatalogNumber   string          `json:"catalog_number,omitempty"`
	Barcode         string          `json:"barcode,omitempty"`
	ReleaseYear     *int            `json:"release_year,omitempty"`
	YearPrecision   YearPrecision   `json:"year_precision"`
	ReleaseDateText string          `json:"release_date_text,omitempty"`
	Country         string          `json:"country,omitempty"`
	Format          string          `json:"format,omitempty"`
	Status          ReleaseStatus   `json:"status"`
	Notes           string          `json:"notes,omitempty"`
	Artists         []ReleaseArtist `json:"artists,omitempty"`
	Version         int             `json:"version"`
	CreatedAt       string          `json:"created_at"`
	UpdatedAt       string          `json:"updated_at"`
}

type CollectionItem struct {
	ID                 string               `json:"id"`
	ReleaseID          string               `json:"release_id"`
	Kind               CollectionKind       `json:"kind"`
	Status             CollectionItemStatus `json:"status"`
	RevokedAt          string               `json:"revoked_at,omitempty"`
	AcquisitionChannel string               `json:"acquisition_channel,omitempty"`
	AcquiredOn         string               `json:"acquired_on,omitempty"`
	PriceCents         *int64               `json:"price_cents,omitempty"`
	Currency           string               `json:"currency,omitempty"`
	Condition          string               `json:"condition,omitempty"`
	ShelfLocation      string               `json:"shelf_location,omitempty"`
	Notes              string               `json:"notes,omitempty"`
	Version            int                  `json:"version"`
	CreatedAt          string               `json:"created_at"`
	UpdatedAt          string               `json:"updated_at"`
}

type SourceMetadata struct {
	ID          string `json:"id"`
	EntityType  string `json:"entity_type"`
	EntityID    string `json:"entity_id"`
	Provider    string `json:"provider"`
	PayloadJSON string `json:"payload_json"`
	ContentHash string `json:"content_hash"`
	FetchedAt   string `json:"fetched_at"`
	CreatedAt   string `json:"created_at"`
}

type ExternalIdentity struct {
	ID               string                 `json:"id"`
	Provider         string                 `json:"provider"`
	EntityType       string                 `json:"entity_type"`
	EntityID         string                 `json:"entity_id"`
	ExternalID       string                 `json:"external_id"`
	Status           ExternalIdentityStatus `json:"status"`
	SourceMetadataID string                 `json:"source_metadata_id,omitempty"`
	FirstSeenAt      string                 `json:"first_seen_at"`
	LastVerifiedAt   string                 `json:"last_verified_at,omitempty"`
	SupersededBy     string                 `json:"superseded_by,omitempty"`
	Note             string                 `json:"note,omitempty"`
	CreatedAt        string                 `json:"created_at"`
	UpdatedAt        string                 `json:"updated_at"`
}

type LedgerDecision struct {
	ID               string               `json:"id"`
	Action           LedgerDecisionAction `json:"action"`
	EntityType       string               `json:"entity_type"`
	EntityID         string               `json:"entity_id"`
	ReleaseID        string               `json:"release_id"`
	Reason           string               `json:"reason"`
	EvidenceJSON     string               `json:"evidence_json"`
	DecidedBy        string               `json:"decided_by"`
	DecidedAt        string               `json:"decided_at"`
	SourceMetadataID string               `json:"source_metadata_id,omitempty"`
	CreatedAt        string               `json:"created_at"`
}

// CollectionStats summarizes collection counts under K2 (R-01) rules.
// Confirmed and pending_confirmation releases are reported separately (K3).
type CollectionStats struct {
	TotalItems                  int `json:"total_items"`
	PhysicalItems               int `json:"physical_items"`
	DigitalItems                int `json:"digital_items"`
	TotalDistinctReleases       int `json:"total_distinct_releases"`
	ConfirmedReleases           int `json:"confirmed_releases"`
	PendingConfirmationReleases int `json:"pending_confirmation_releases"`
}

// CreateReleaseArtistInput specifies one artist credit on a new release.
type CreateReleaseArtistInput struct {
	ArtistID     string     `json:"artist_id"`
	Position     int        `json:"position"`
	Role         ArtistRole `json:"role,omitempty"`
	CreditedName string     `json:"credited_name"`
}

// CreateReleaseInput describes a new Release. Per K3, new releases always
// start as pending_confirmation regardless of how much metadata is supplied.
type CreateReleaseInput struct {
	Title           string                     `json:"title"`
	Label           string                     `json:"label,omitempty"`
	CatalogNumber   string                     `json:"catalog_number,omitempty"`
	Barcode         string                     `json:"barcode,omitempty"`
	ReleaseYear     *int                       `json:"release_year,omitempty"`
	YearPrecision   YearPrecision              `json:"year_precision,omitempty"`
	ReleaseDateText string                     `json:"release_date_text,omitempty"`
	Country         string                     `json:"country,omitempty"`
	Format          string                     `json:"format,omitempty"`
	Notes           string                     `json:"notes,omitempty"`
	Artists         []CreateReleaseArtistInput `json:"artists,omitempty"`
}

// AddItemInput describes an explicit human request to add one CollectionItem.
type AddItemInput struct {
	ReleaseID          string         `json:"release_id"`
	Kind               CollectionKind `json:"kind"`
	AdditionalCopy     bool           `json:"additional_copy,omitempty"`
	AcquisitionChannel string         `json:"acquisition_channel,omitempty"`
	AcquiredOn         string         `json:"acquired_on,omitempty"`
	PriceCents         *int64         `json:"price_cents,omitempty"`
	Currency           string         `json:"currency,omitempty"`
	Condition          string         `json:"condition,omitempty"`
	ShelfLocation      string         `json:"shelf_location,omitempty"`
	Notes              string         `json:"notes,omitempty"`
	Reason             string         `json:"reason"`
	EvidenceJSON       string         `json:"evidence_json,omitempty"`
	DecidedBy          string         `json:"decided_by"`
	SourceMetadataID   string         `json:"source_metadata_id,omitempty"`
}

// AddItemPlan is the validated claim metadata derived from AddItemInput and
// the current count of existing items sharing the same release and kind.
type AddItemPlan struct {
	ClaimIntent   string `json:"claim_intent"`
	ExistingCount int    `json:"existing_count"`
	ClaimOrdinal  int    `json:"claim_ordinal"`
	EvidenceJSON  string `json:"evidence_json"`
}

// UpdateItemInput updates only mutable non-identity fields on a CollectionItem.
// Kind and ReleaseID are intentionally excluded because they are immutable (K2).
type UpdateItemInput struct {
	ItemID             string  `json:"item_id"`
	ExpectedVersion    *int    `json:"expected_version,omitempty"`
	AcquisitionChannel *string `json:"acquisition_channel,omitempty"`
	AcquiredOn         *string `json:"acquired_on,omitempty"`
	PriceCents         *int64  `json:"price_cents,omitempty"`
	ClearPrice         bool    `json:"clear_price,omitempty"`
	Currency           *string `json:"currency,omitempty"`
	Condition          *string `json:"condition,omitempty"`
	ShelfLocation      *string `json:"shelf_location,omitempty"`
	Notes              *string `json:"notes,omitempty"`
}

// UpdateArtistInput updates canonical artist metadata without mutating
// release_artists.credited_name or personal display preferences (K6).
type UpdateArtistInput struct {
	ArtistID        string  `json:"artist_id"`
	ExpectedVersion *int    `json:"expected_version,omitempty"`
	CanonicalName   *string `json:"canonical_name,omitempty"`
	Disambiguation  *string `json:"disambiguation,omitempty"`
	Notes           *string `json:"notes,omitempty"`
}

// UpdateReleaseInput updates release metadata fields. Editing identity fields
// on a confirmed release requires Reason and DecidedBy so an append-only
// amend_confirmed_release audit decision can be recorded (K3 / K-6).
type UpdateReleaseInput struct {
	ReleaseID       string         `json:"release_id"`
	ExpectedVersion *int           `json:"expected_version,omitempty"`
	Title           *string        `json:"title,omitempty"`
	Label           *string        `json:"label,omitempty"`
	CatalogNumber   *string        `json:"catalog_number,omitempty"`
	Barcode         *string        `json:"barcode,omitempty"`
	ReleaseYear     *int           `json:"release_year,omitempty"`
	ClearYear       bool           `json:"clear_year,omitempty"`
	YearPrecision   *YearPrecision `json:"year_precision,omitempty"`
	ReleaseDateText *string        `json:"release_date_text,omitempty"`
	Country         *string        `json:"country,omitempty"`
	Format          *string        `json:"format,omitempty"`
	Notes           *string        `json:"notes,omitempty"`
	Reason          string         `json:"reason,omitempty"`
	DecidedBy       string         `json:"decided_by,omitempty"`
}

// RevokeItemInput describes a soft-revocation of an active CollectionItem (K-6).
// Revoked items are retained for audit history and cannot be reactivated.
type RevokeItemInput struct {
	ItemID          string `json:"item_id"`
	ExpectedVersion *int   `json:"expected_version,omitempty"`
	Reason          string `json:"reason"`
	EvidenceJSON    string `json:"evidence_json,omitempty"`
	DecidedBy       string `json:"decided_by"`
}

// ValidateCreateArtist trims and validates a canonical artist name.
// Duplicate canonical names are legal under K5.
func ValidateCreateArtist(canonicalName string) (string, error) {
	name := strings.TrimSpace(canonicalName)
	if name == "" {
		return "", fmt.Errorf("%w: artist canonical_name is required", ErrInvalidInput)
	}
	return name, nil
}

// ValidateAddAlias validates an artist alias and defaults empty kind to alternate.
func ValidateAddAlias(artistID, alias string, kind AliasKind) (string, AliasKind, error) {
	if strings.TrimSpace(artistID) == "" {
		return "", "", fmt.Errorf("%w: artist_id is required", ErrInvalidInput)
	}
	trimmed := strings.TrimSpace(alias)
	if trimmed == "" {
		return "", "", fmt.Errorf("%w: alias is required", ErrInvalidInput)
	}
	if kind == "" {
		kind = AliasAlternate
	}
	if !ValidAliasKind(kind) {
		return "", "", fmt.Errorf("%w: invalid alias kind %q", ErrInvalidInput, kind)
	}
	return trimmed, kind, nil
}

// ValidateSetDisplayName validates an artist display preference value (K6).
func ValidateSetDisplayName(artistID, displayName string) (string, error) {
	if strings.TrimSpace(artistID) == "" {
		return "", fmt.Errorf("%w: artist_id is required", ErrInvalidInput)
	}
	trimmed := strings.TrimSpace(displayName)
	if trimmed == "" {
		return "", fmt.Errorf("%w: display_name is required", ErrInvalidInput)
	}
	return trimmed, nil
}

// ValidateCreateRelease normalizes and validates a new release input.
// The initial status is always pending_confirmation (K3).
func ValidateCreateRelease(in CreateReleaseInput) (CreateReleaseInput, error) {
	out := in
	out.Title = strings.TrimSpace(in.Title)
	if out.Title == "" {
		return CreateReleaseInput{}, fmt.Errorf("%w: release title is required", ErrInvalidInput)
	}
	out.Label = strings.TrimSpace(in.Label)
	out.CatalogNumber = strings.TrimSpace(in.CatalogNumber)
	out.Barcode = strings.TrimSpace(in.Barcode)
	out.ReleaseDateText = strings.TrimSpace(in.ReleaseDateText)
	out.Country = strings.TrimSpace(in.Country)
	out.Format = strings.TrimSpace(in.Format)
	out.Notes = strings.TrimSpace(in.Notes)

	if out.ReleaseYear != nil {
		y := *out.ReleaseYear
		if y < 1000 || y > 2100 {
			return CreateReleaseInput{}, fmt.Errorf("%w: release_year %d must be between 1000 and 2100", ErrInvalidInput, y)
		}
		if out.YearPrecision == "" {
			out.YearPrecision = YearExact
		}
	} else if out.YearPrecision == "" {
		out.YearPrecision = YearUnknown
	}
	if !ValidYearPrecision(out.YearPrecision) {
		return CreateReleaseInput{}, fmt.Errorf("%w: invalid year_precision %q", ErrInvalidInput, out.YearPrecision)
	}

	seenPos := make(map[int]bool, len(in.Artists))
	out.Artists = make([]CreateReleaseArtistInput, len(in.Artists))
	for i, a := range in.Artists {
		artistID := strings.TrimSpace(a.ArtistID)
		credited := strings.TrimSpace(a.CreditedName)
		if artistID == "" {
			return CreateReleaseInput{}, fmt.Errorf("%w: artist credit %d missing artist_id", ErrInvalidInput, i)
		}
		if credited == "" {
			return CreateReleaseInput{}, fmt.Errorf("%w: artist credit %d missing credited_name", ErrInvalidInput, i)
		}
		if a.Position < 1 {
			return CreateReleaseInput{}, fmt.Errorf("%w: artist credit position must be >= 1", ErrInvalidInput)
		}
		if seenPos[a.Position] {
			return CreateReleaseInput{}, fmt.Errorf("%w: duplicate artist credit position %d", ErrInvalidInput, a.Position)
		}
		seenPos[a.Position] = true
		role := a.Role
		if role == "" {
			role = RoleMain
		}
		if !ValidArtistRole(role) {
			return CreateReleaseInput{}, fmt.Errorf("%w: invalid artist role %q", ErrInvalidInput, role)
		}
		out.Artists[i] = CreateReleaseArtistInput{
			ArtistID:     artistID,
			Position:     a.Position,
			Role:         role,
			CreditedName: credited,
		}
	}
	return out, nil
}

// ValidateConfirmRelease validates a pending_confirmation -> confirmed transition (K3).
func ValidateConfirmRelease(current ReleaseStatus, reason, evidenceJSON, decidedBy string) error {
	if current == ReleaseConfirmed {
		return ErrReleaseAlreadyConfirmed
	}
	if current != ReleasePendingConfirmation {
		return fmt.Errorf("%w: unknown release status %q", ErrInvalidInput, current)
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: confirmation reason is required", ErrInvalidInput)
	}
	if strings.TrimSpace(decidedBy) == "" {
		return fmt.Errorf("%w: decided_by is required", ErrInvalidInput)
	}
	if err := validateJSONObject(evidenceJSON); err != nil {
		return fmt.Errorf("%w: evidence_json: %v", ErrInvalidInput, err)
	}
	return nil
}

// ValidateAddItem enforces K1 (explicit human reason and actor) and K2/K8
// duplicate copy semantics for a CollectionItem claim.
func ValidateAddItem(in AddItemInput, existingSameReleaseAndKind int) (AddItemPlan, error) {
	if strings.TrimSpace(in.ReleaseID) == "" {
		return AddItemPlan{}, fmt.Errorf("%w: release_id is required", ErrInvalidInput)
	}
	if !ValidCollectionKind(in.Kind) {
		return AddItemPlan{}, fmt.Errorf("%w: kind must be physical or digital", ErrInvalidInput)
	}
	if in.PriceCents != nil && *in.PriceCents < 0 {
		return AddItemPlan{}, fmt.Errorf("%w: price_cents must be >= 0", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Reason) == "" {
		return AddItemPlan{}, fmt.Errorf("%w: reason is required", ErrInvalidInput)
	}
	if strings.TrimSpace(in.DecidedBy) == "" {
		return AddItemPlan{}, fmt.Errorf("%w: decided_by is required", ErrInvalidInput)
	}
	if existingSameReleaseAndKind < 0 {
		return AddItemPlan{}, fmt.Errorf("%w: negative existing copy count", ErrInvalidInput)
	}
	if existingSameReleaseAndKind > 0 && !in.AdditionalCopy {
		return AddItemPlan{}, fmt.Errorf("%w: %d %s copy(s) already recorded for release %s",
			ErrAdditionalCopyRequired, existingSameReleaseAndKind, in.Kind, in.ReleaseID)
	}
	if existingSameReleaseAndKind == 0 && in.AdditionalCopy {
		return AddItemPlan{}, fmt.Errorf("%w: release %s kind %s",
			ErrNoExistingCopyForAdditional, in.ReleaseID, in.Kind)
	}
	intent := "initial"
	if in.AdditionalCopy {
		intent = "additional"
	}
	ev := strings.TrimSpace(in.EvidenceJSON)
	if ev == "" {
		raw, err := json.Marshal(map[string]any{
			"claim_intent":   intent,
			"kind":           in.Kind,
			"existing_count": existingSameReleaseAndKind,
			"claim_ordinal":  existingSameReleaseAndKind + 1,
		})
		if err != nil {
			return AddItemPlan{}, fmt.Errorf("core: marshal default evidence: %w", err)
		}
		ev = string(raw)
	} else if err := validateJSONObject(ev); err != nil {
		return AddItemPlan{}, fmt.Errorf("%w: evidence_json: %v", ErrInvalidInput, err)
	}
	return AddItemPlan{
		ClaimIntent:   intent,
		ExistingCount: existingSameReleaseAndKind,
		ClaimOrdinal:  existingSameReleaseAndKind + 1,
		EvidenceJSON:  ev,
	}, nil
}

// ValidateUpdateItem validates non-identity updates to a CollectionItem (K2).
func ValidateUpdateItem(in UpdateItemInput) error {
	if strings.TrimSpace(in.ItemID) == "" {
		return fmt.Errorf("%w: item_id is required", ErrInvalidInput)
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion < 1 {
		return fmt.Errorf("%w: expected_version must be >= 1", ErrInvalidInput)
	}
	if in.PriceCents != nil && *in.PriceCents < 0 {
		return fmt.Errorf("%w: price_cents must be >= 0", ErrInvalidInput)
	}
	if in.ClearPrice && in.PriceCents != nil {
		return fmt.Errorf("%w: cannot set both price_cents and clear_price", ErrInvalidInput)
	}
	return nil
}

// ValidateUpdateArtist trims and validates mutable artist fields (K-6).
func ValidateUpdateArtist(in UpdateArtistInput) (UpdateArtistInput, error) {
	out := in
	out.ArtistID = strings.TrimSpace(in.ArtistID)
	if out.ArtistID == "" {
		return UpdateArtistInput{}, fmt.Errorf("%w: artist_id is required", ErrInvalidInput)
	}
	if out.ExpectedVersion != nil && *out.ExpectedVersion < 1 {
		return UpdateArtistInput{}, fmt.Errorf("%w: expected_version must be >= 1", ErrInvalidInput)
	}
	if out.CanonicalName == nil && out.Disambiguation == nil && out.Notes == nil {
		return UpdateArtistInput{}, fmt.Errorf("%w: at least one artist field must be provided", ErrInvalidInput)
	}
	if out.CanonicalName != nil {
		v := strings.TrimSpace(*out.CanonicalName)
		if v == "" {
			return UpdateArtistInput{}, fmt.Errorf("%w: canonical_name cannot be empty", ErrInvalidInput)
		}
		out.CanonicalName = &v
	}
	if out.Disambiguation != nil {
		v := strings.TrimSpace(*out.Disambiguation)
		out.Disambiguation = &v
	}
	if out.Notes != nil {
		v := strings.TrimSpace(*out.Notes)
		out.Notes = &v
	}
	return out, nil
}

// UpdateReleaseTouchesIdentity reports whether an UpdateReleaseInput modifies
// edition identity fields (anything other than free-form notes).
func UpdateReleaseTouchesIdentity(in UpdateReleaseInput) bool {
	return in.Title != nil ||
		in.Label != nil ||
		in.CatalogNumber != nil ||
		in.Barcode != nil ||
		in.ReleaseYear != nil ||
		in.ClearYear ||
		in.YearPrecision != nil ||
		in.ReleaseDateText != nil ||
		in.Country != nil ||
		in.Format != nil
}

// ValidateUpdateRelease trims and validates metadata edits to a Release.
// When currentStatus is ReleaseConfirmed and identity fields are modified,
// requiresAudit is returned as true and Reason + DecidedBy must be non-empty.
// When currentStatus is empty (pre-validation before reading the row), the
// confirmed-only audit requirement is deferred until the row status is known.
func ValidateUpdateRelease(in UpdateReleaseInput, currentStatus ReleaseStatus) (UpdateReleaseInput, bool, error) {
	out := in
	out.ReleaseID = strings.TrimSpace(in.ReleaseID)
	out.Reason = strings.TrimSpace(in.Reason)
	out.DecidedBy = strings.TrimSpace(in.DecidedBy)
	if out.ReleaseID == "" {
		return UpdateReleaseInput{}, false, fmt.Errorf("%w: release_id is required", ErrInvalidInput)
	}
	if out.ExpectedVersion != nil && *out.ExpectedVersion < 1 {
		return UpdateReleaseInput{}, false, fmt.Errorf("%w: expected_version must be >= 1", ErrInvalidInput)
	}
	if currentStatus != "" && !ValidReleaseStatus(currentStatus) {
		return UpdateReleaseInput{}, false, fmt.Errorf("%w: unknown release status %q", ErrInvalidInput, currentStatus)
	}
	if !UpdateReleaseTouchesIdentity(out) && out.Notes == nil {
		return UpdateReleaseInput{}, false, fmt.Errorf("%w: at least one release field must be provided", ErrInvalidInput)
	}
	if out.ClearYear && out.ReleaseYear != nil {
		return UpdateReleaseInput{}, false, fmt.Errorf("%w: cannot set both release_year and clear_year", ErrInvalidInput)
	}
	if out.Title != nil {
		v := strings.TrimSpace(*out.Title)
		if v == "" {
			return UpdateReleaseInput{}, false, fmt.Errorf("%w: release title cannot be empty", ErrInvalidInput)
		}
		out.Title = &v
	}
	if out.Label != nil {
		v := strings.TrimSpace(*out.Label)
		out.Label = &v
	}
	if out.CatalogNumber != nil {
		v := strings.TrimSpace(*out.CatalogNumber)
		out.CatalogNumber = &v
	}
	if out.Barcode != nil {
		v := strings.TrimSpace(*out.Barcode)
		out.Barcode = &v
	}
	if out.ReleaseYear != nil {
		y := *out.ReleaseYear
		if y < 1000 || y > 2100 {
			return UpdateReleaseInput{}, false, fmt.Errorf("%w: release_year %d must be between 1000 and 2100", ErrInvalidInput, y)
		}
		out.ReleaseYear = &y
	}
	if out.YearPrecision != nil {
		if !ValidYearPrecision(*out.YearPrecision) {
			return UpdateReleaseInput{}, false, fmt.Errorf("%w: invalid year_precision %q", ErrInvalidInput, *out.YearPrecision)
		}
		p := *out.YearPrecision
		out.YearPrecision = &p
	}
	if out.ReleaseDateText != nil {
		v := strings.TrimSpace(*out.ReleaseDateText)
		out.ReleaseDateText = &v
	}
	if out.Country != nil {
		v := strings.TrimSpace(*out.Country)
		out.Country = &v
	}
	if out.Format != nil {
		v := strings.TrimSpace(*out.Format)
		out.Format = &v
	}
	if out.Notes != nil {
		v := strings.TrimSpace(*out.Notes)
		out.Notes = &v
	}
	requiresAudit := currentStatus == ReleaseConfirmed && UpdateReleaseTouchesIdentity(out)
	if requiresAudit {
		if out.Reason == "" {
			return UpdateReleaseInput{}, true, fmt.Errorf("%w: reason is required when updating identity fields of a confirmed release", ErrInvalidInput)
		}
		if out.DecidedBy == "" {
			return UpdateReleaseInput{}, true, fmt.Errorf("%w: decided_by is required when updating identity fields of a confirmed release", ErrInvalidInput)
		}
	}
	return out, requiresAudit, nil
}

// ValidateRevokeItem validates soft-revocation of a CollectionItem (K-6).
// Returns normalized evidence JSON ready for ledger_decisions.
func ValidateRevokeItem(in RevokeItemInput, currentStatus CollectionItemStatus) (string, error) {
	if strings.TrimSpace(in.ItemID) == "" {
		return "", fmt.Errorf("%w: item_id is required", ErrInvalidInput)
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion < 1 {
		return "", fmt.Errorf("%w: expected_version must be >= 1", ErrInvalidInput)
	}
	if currentStatus == ItemRevoked {
		return "", ErrItemAlreadyRevoked
	}
	if currentStatus != "" && currentStatus != ItemActive {
		return "", fmt.Errorf("%w: unknown collection_item status %q", ErrInvalidInput, currentStatus)
	}
	if strings.TrimSpace(in.Reason) == "" {
		return "", fmt.Errorf("%w: revocation reason is required", ErrInvalidInput)
	}
	if strings.TrimSpace(in.DecidedBy) == "" {
		return "", fmt.Errorf("%w: decided_by is required", ErrInvalidInput)
	}
	ev := strings.TrimSpace(in.EvidenceJSON)
	if ev == "" {
		return `{"action":"revoke_collection"}`, nil
	}
	if err := validateJSONObject(ev); err != nil {
		return "", fmt.Errorf("%w: evidence_json: %v", ErrInvalidInput, err)
	}
	return ev, nil
}

// ValidateRecordEvidence validates a source_metadata row and computes its
// deterministic content hash.
func ValidateRecordEvidence(entityType, entityID, provider, payloadJSON string) (string, error) {
	if !isCoreEntityType(entityType) {
		return "", fmt.Errorf("%w: unsupported entity_type %q", ErrInvalidInput, entityType)
	}
	if strings.TrimSpace(entityID) == "" {
		return "", fmt.Errorf("%w: entity_id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(provider) == "" {
		return "", fmt.Errorf("%w: provider is required", ErrInvalidInput)
	}
	if !json.Valid([]byte(payloadJSON)) {
		return "", fmt.Errorf("%w: payload_json must be valid JSON", ErrInvalidInput)
	}
	sum := sha256.Sum256([]byte(payloadJSON))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// ValidateLinkExternalIdentity enforces K5 (barcode is not an external ID).
func ValidateLinkExternalIdentity(provider, entityType, entityID, externalID, reason, decidedBy string) error {
	prov := strings.TrimSpace(provider)
	if prov == "" {
		return fmt.Errorf("%w: provider is required", ErrInvalidInput)
	}
	if strings.EqualFold(prov, "barcode") {
		return ErrBarcodeNotExternalID
	}
	if !isCoreEntityType(entityType) {
		return fmt.Errorf("%w: unsupported entity_type %q", ErrInvalidInput, entityType)
	}
	if strings.TrimSpace(entityID) == "" {
		return fmt.Errorf("%w: entity_id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(externalID) == "" {
		return fmt.Errorf("%w: external_id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: reason is required", ErrInvalidInput)
	}
	if strings.TrimSpace(decidedBy) == "" {
		return fmt.Errorf("%w: decided_by is required", ErrInvalidInput)
	}
	return nil
}

// ComputeCollectionStats calculates collection statistics under K2 (R-01) and
// K3 (pending_confirmation releases counted separately from confirmed ones).
// It fails closed if any item references a missing release or has an invalid kind.
func ComputeCollectionStats(items []CollectionItem, releases map[string]Release) (CollectionStats, error) {
	var stats CollectionStats
	seenReleases := make(map[string]ReleaseStatus, len(releases))
	for _, it := range items {
		switch it.Status {
		case "", ItemActive:
			// active item
		case ItemRevoked:
			continue
		default:
			return CollectionStats{}, fmt.Errorf("%w: item %s has invalid status %q", ErrInvalidInput, it.ID, it.Status)
		}
		switch it.Kind {
		case KindPhysical:
			stats.PhysicalItems++
		case KindDigital:
			stats.DigitalItems++
		default:
			return CollectionStats{}, fmt.Errorf("%w: item %s has invalid kind %q", ErrInvalidInput, it.ID, it.Kind)
		}
		stats.TotalItems++
		rel, ok := releases[it.ReleaseID]
		if !ok {
			return CollectionStats{}, fmt.Errorf("%w: item %s references unknown release %s", ErrNotFound, it.ID, it.ReleaseID)
		}
		if !ValidReleaseStatus(rel.Status) {
			return CollectionStats{}, fmt.Errorf("%w: release %s has invalid status %q", ErrInvalidInput, rel.ID, rel.Status)
		}
		seenReleases[rel.ID] = rel.Status
	}
	for _, st := range seenReleases {
		stats.TotalDistinctReleases++
		if st == ReleaseConfirmed {
			stats.ConfirmedReleases++
		} else {
			stats.PendingConfirmationReleases++
		}
	}
	return stats, nil
}

// CanonicalRequestHash returns the lowercase SHA-256 hex digest of v serialized
// as deterministic JSON (Go sorts map keys and preserves struct field order).
func CanonicalRequestHash(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("core: marshal canonical request: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func isCoreEntityType(t string) bool {
	return t == "artist" || t == "release" || t == "collection_item"
}

func validateJSONObject(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("must be a non-empty JSON object")
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return fmt.Errorf("must be valid JSON object: %w", err)
	}
	if obj == nil {
		return errors.New("must be a JSON object, not null")
	}
	return nil
}
