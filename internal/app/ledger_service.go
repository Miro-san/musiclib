package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// LedgerService is the unified Core v1 application service described in
// docs/CORE.md §4. CLI, future local HTTP API / PWA, and branches all call
// this service instead of accessing SQLite tables directly.
type LedgerService struct {
	db    *sql.DB
	store *storage.LedgerStore
}

// NewLedgerService constructs a LedgerService over an open migrated database.
func NewLedgerService(db *sql.DB) *LedgerService {
	return &LedgerService{db: db, store: storage.NewLedgerStore(db)}
}

func makeIdempotency(scope, explicitKey string, canonicalPayload any) (storage.IdempotencyRequest, error) {
	hash, err := core.CanonicalRequestHash(canonicalPayload)
	if err != nil {
		return storage.IdempotencyRequest{}, err
	}
	key := strings.TrimSpace(explicitKey)
	if key == "" {
		key, err = core.NewUUIDv4()
		if err != nil {
			return storage.IdempotencyRequest{}, err
		}
	}
	return storage.IdempotencyRequest{Scope: scope, Key: key, RequestHash: hash}, nil
}

// --- Commands ---

type CreateArtistRequest struct {
	IdempotencyKey string `json:"-"`
	CanonicalName  string `json:"canonical_name"`
	Disambiguation string `json:"disambiguation,omitempty"`
	Notes          string `json:"notes,omitempty"`
}

func (s *LedgerService) CreateArtist(ctx context.Context, req CreateArtistRequest) (storage.WriteResult[core.Artist], error) {
	name, err := core.ValidateCreateArtist(req.CanonicalName)
	if err != nil {
		return storage.WriteResult[core.Artist]{}, err
	}
	req.CanonicalName = name
	req.Disambiguation = strings.TrimSpace(req.Disambiguation)
	req.Notes = strings.TrimSpace(req.Notes)
	idem, err := makeIdempotency("artist.create", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.Artist]{}, err
	}
	id, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.Artist]{}, err
	}
	return s.store.CreateArtist(ctx, idem, storage.CreateArtistParams{
		ID:             id,
		CanonicalName:  req.CanonicalName,
		Disambiguation: req.Disambiguation,
		Notes:          req.Notes,
	})
}

type UpdateArtistRequest struct {
	IdempotencyKey string                 `json:"-"`
	Input          core.UpdateArtistInput `json:"input"`
}

func (s *LedgerService) UpdateArtist(ctx context.Context, req UpdateArtistRequest) (storage.WriteResult[core.Artist], error) {
	clean, err := core.ValidateUpdateArtist(req.Input)
	if err != nil {
		return storage.WriteResult[core.Artist]{}, err
	}
	req.Input = clean
	idem, err := makeIdempotency("artist.update", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.Artist]{}, err
	}
	return s.store.UpdateArtist(ctx, idem, storage.UpdateArtistParams{Input: clean})
}

type AddAliasRequest struct {
	IdempotencyKey   string         `json:"-"`
	ArtistID         string         `json:"artist_id"`
	Alias            string         `json:"alias"`
	Kind             core.AliasKind `json:"kind,omitempty"`
	Locale           string         `json:"locale,omitempty"`
	SourceMetadataID string         `json:"source_metadata_id,omitempty"`
}

func (s *LedgerService) AddAlias(ctx context.Context, req AddAliasRequest) (storage.WriteResult[core.ArtistAlias], error) {
	alias, kind, err := core.ValidateAddAlias(req.ArtistID, req.Alias, req.Kind)
	if err != nil {
		return storage.WriteResult[core.ArtistAlias]{}, err
	}
	req.ArtistID = strings.TrimSpace(req.ArtistID)
	req.Alias = alias
	req.Kind = kind
	req.Locale = strings.TrimSpace(req.Locale)
	req.SourceMetadataID = strings.TrimSpace(req.SourceMetadataID)
	idem, err := makeIdempotency("artist.alias.add", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.ArtistAlias]{}, err
	}
	id, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.ArtistAlias]{}, err
	}
	return s.store.AddAlias(ctx, idem, storage.AddAliasParams{
		ID:               id,
		ArtistID:         req.ArtistID,
		Alias:            req.Alias,
		Kind:             req.Kind,
		Locale:           req.Locale,
		SourceMetadataID: req.SourceMetadataID,
	})
}

type SetDisplayNameRequest struct {
	IdempotencyKey string `json:"-"`
	ArtistID       string `json:"artist_id"`
	DisplayName    string `json:"display_name"`
	Reason         string `json:"reason,omitempty"`
}

func (s *LedgerService) SetDisplayName(ctx context.Context, req SetDisplayNameRequest) (storage.WriteResult[core.DisplayPreference], error) {
	dn, err := core.ValidateSetDisplayName(req.ArtistID, req.DisplayName)
	if err != nil {
		return storage.WriteResult[core.DisplayPreference]{}, err
	}
	req.ArtistID = strings.TrimSpace(req.ArtistID)
	req.DisplayName = dn
	req.Reason = strings.TrimSpace(req.Reason)
	idem, err := makeIdempotency("artist.display_name.set", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.DisplayPreference]{}, err
	}
	prefID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.DisplayPreference]{}, err
	}
	histID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.DisplayPreference]{}, err
	}
	return s.store.SetDisplayName(ctx, idem, storage.SetDisplayNameParams{
		PreferenceID: prefID,
		HistoryID:    histID,
		ArtistID:     req.ArtistID,
		DisplayName:  req.DisplayName,
		Reason:       req.Reason,
	})
}

type CreateReleaseRequest struct {
	IdempotencyKey string                  `json:"-"`
	Input          core.CreateReleaseInput `json:"input"`
}

func (s *LedgerService) CreateRelease(ctx context.Context, req CreateReleaseRequest) (storage.WriteResult[core.Release], error) {
	clean, err := core.ValidateCreateRelease(req.Input)
	if err != nil {
		return storage.WriteResult[core.Release]{}, err
	}
	req.Input = clean
	idem, err := makeIdempotency("release.create", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.Release]{}, err
	}
	id, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.Release]{}, err
	}
	return s.store.CreateRelease(ctx, idem, storage.CreateReleaseParams{ID: id, Input: clean})
}

type ConfirmReleaseRequest struct {
	IdempotencyKey   string `json:"-"`
	ReleaseID        string `json:"release_id"`
	Reason           string `json:"reason"`
	EvidenceJSON     string `json:"evidence_json"`
	DecidedBy        string `json:"decided_by"`
	SourceMetadataID string `json:"source_metadata_id,omitempty"`
}

func (s *LedgerService) ConfirmRelease(ctx context.Context, req ConfirmReleaseRequest) (storage.WriteResult[storage.ConfirmReleaseResult], error) {
	req.ReleaseID = strings.TrimSpace(req.ReleaseID)
	req.Reason = strings.TrimSpace(req.Reason)
	req.EvidenceJSON = strings.TrimSpace(req.EvidenceJSON)
	req.DecidedBy = strings.TrimSpace(req.DecidedBy)
	req.SourceMetadataID = strings.TrimSpace(req.SourceMetadataID)
	if req.ReleaseID == "" {
		return storage.WriteResult[storage.ConfirmReleaseResult]{}, fmt.Errorf("%w: release_id is required", core.ErrInvalidInput)
	}
	if err := core.ValidateConfirmRelease(core.ReleasePendingConfirmation, req.Reason, req.EvidenceJSON, req.DecidedBy); err != nil {
		return storage.WriteResult[storage.ConfirmReleaseResult]{}, err
	}
	idem, err := makeIdempotency("release.confirm", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[storage.ConfirmReleaseResult]{}, err
	}
	decID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.ConfirmReleaseResult]{}, err
	}
	return s.store.ConfirmRelease(ctx, idem, storage.ConfirmReleaseParams{
		DecisionID:       decID,
		ReleaseID:        req.ReleaseID,
		Reason:           req.Reason,
		EvidenceJSON:     req.EvidenceJSON,
		DecidedBy:        req.DecidedBy,
		SourceMetadataID: req.SourceMetadataID,
	})
}

type UpdateReleaseRequest struct {
	IdempotencyKey string                  `json:"-"`
	Input          core.UpdateReleaseInput `json:"input"`
}

func (s *LedgerService) UpdateRelease(ctx context.Context, req UpdateReleaseRequest) (storage.WriteResult[storage.UpdateReleaseResult], error) {
	clean, _, err := core.ValidateUpdateRelease(req.Input, "")
	if err != nil {
		return storage.WriteResult[storage.UpdateReleaseResult]{}, err
	}
	req.Input = clean
	idem, err := makeIdempotency("release.update", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[storage.UpdateReleaseResult]{}, err
	}
	decID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.UpdateReleaseResult]{}, err
	}
	return s.store.UpdateRelease(ctx, idem, storage.UpdateReleaseParams{DecisionID: decID, Input: clean})
}

type AddItemRequest struct {
	IdempotencyKey string            `json:"-"`
	Input          core.AddItemInput `json:"input"`
}

func (s *LedgerService) AddItem(ctx context.Context, req AddItemRequest) (storage.WriteResult[storage.AddItemResult], error) {
	req.Input.ReleaseID = strings.TrimSpace(req.Input.ReleaseID)
	req.Input.Reason = strings.TrimSpace(req.Input.Reason)
	req.Input.DecidedBy = strings.TrimSpace(req.Input.DecidedBy)
	req.Input.AcquisitionChannel = strings.TrimSpace(req.Input.AcquisitionChannel)
	req.Input.AcquiredOn = strings.TrimSpace(req.Input.AcquiredOn)
	req.Input.Currency = strings.TrimSpace(req.Input.Currency)
	req.Input.Condition = strings.TrimSpace(req.Input.Condition)
	req.Input.ShelfLocation = strings.TrimSpace(req.Input.ShelfLocation)
	req.Input.Notes = strings.TrimSpace(req.Input.Notes)
	req.Input.SourceMetadataID = strings.TrimSpace(req.Input.SourceMetadataID)

	// Pre-validate non-count fields before opening a write transaction.
	expectedExisting := 0
	if req.Input.AdditionalCopy {
		expectedExisting = 1
	}
	if _, err := core.ValidateAddItem(req.Input, expectedExisting); err != nil {
		if !errors.Is(err, core.ErrAdditionalCopyRequired) && !errors.Is(err, core.ErrNoExistingCopyForAdditional) {
			return storage.WriteResult[storage.AddItemResult]{}, err
		}
	}
	idem, err := makeIdempotency("collection_item.add", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[storage.AddItemResult]{}, err
	}
	itemID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.AddItemResult]{}, err
	}
	decID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.AddItemResult]{}, err
	}
	return s.store.AddItem(ctx, idem, storage.AddItemParams{
		ItemID:     itemID,
		DecisionID: decID,
		Input:      req.Input,
	})
}

type UpdateItemRequest struct {
	IdempotencyKey string               `json:"-"`
	Input          core.UpdateItemInput `json:"input"`
}

func (s *LedgerService) UpdateItem(ctx context.Context, req UpdateItemRequest) (storage.WriteResult[core.CollectionItem], error) {
	req.Input.ItemID = strings.TrimSpace(req.Input.ItemID)
	if err := core.ValidateUpdateItem(req.Input); err != nil {
		return storage.WriteResult[core.CollectionItem]{}, err
	}
	idem, err := makeIdempotency("collection_item.update", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.CollectionItem]{}, err
	}
	return s.store.UpdateItem(ctx, idem, req.Input)
}

type RevokeItemRequest struct {
	IdempotencyKey string               `json:"-"`
	Input          core.RevokeItemInput `json:"input"`
}

func (s *LedgerService) RevokeItem(ctx context.Context, req RevokeItemRequest) (storage.WriteResult[storage.RevokeItemResult], error) {
	req.Input.ItemID = strings.TrimSpace(req.Input.ItemID)
	req.Input.Reason = strings.TrimSpace(req.Input.Reason)
	req.Input.DecidedBy = strings.TrimSpace(req.Input.DecidedBy)
	evJSON, err := core.ValidateRevokeItem(req.Input, "")
	if err != nil {
		return storage.WriteResult[storage.RevokeItemResult]{}, err
	}
	req.Input.EvidenceJSON = evJSON
	idem, err := makeIdempotency("collection_item.revoke", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[storage.RevokeItemResult]{}, err
	}
	decID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.RevokeItemResult]{}, err
	}
	return s.store.RevokeItem(ctx, idem, storage.RevokeItemParams{DecisionID: decID, Input: req.Input})
}

type RecordEvidenceRequest struct {
	IdempotencyKey string `json:"-"`
	EntityType     string `json:"entity_type"`
	EntityID       string `json:"entity_id"`
	Provider       string `json:"provider"`
	PayloadJSON    string `json:"payload_json"`
	FetchedAt      string `json:"fetched_at,omitempty"`
}

func (s *LedgerService) RecordEvidence(ctx context.Context, req RecordEvidenceRequest) (storage.WriteResult[core.SourceMetadata], error) {
	req.EntityType = strings.TrimSpace(req.EntityType)
	req.EntityID = strings.TrimSpace(req.EntityID)
	req.Provider = strings.TrimSpace(req.Provider)
	req.FetchedAt = strings.TrimSpace(req.FetchedAt)
	hash, err := core.ValidateRecordEvidence(req.EntityType, req.EntityID, req.Provider, req.PayloadJSON)
	if err != nil {
		return storage.WriteResult[core.SourceMetadata]{}, err
	}
	idem, err := makeIdempotency("evidence.record", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.SourceMetadata]{}, err
	}
	id, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.SourceMetadata]{}, err
	}
	return s.store.RecordEvidence(ctx, idem, storage.RecordEvidenceParams{
		ID:          id,
		EntityType:  req.EntityType,
		EntityID:    req.EntityID,
		Provider:    req.Provider,
		PayloadJSON: req.PayloadJSON,
		ContentHash: hash,
		FetchedAt:   req.FetchedAt,
	})
}

type LinkExternalIdentityRequest struct {
	IdempotencyKey   string `json:"-"`
	Provider         string `json:"provider"`
	EntityType       string `json:"entity_type"`
	EntityID         string `json:"entity_id"`
	ExternalID       string `json:"external_id"`
	SourceMetadataID string `json:"source_metadata_id,omitempty"`
	Note             string `json:"note,omitempty"`
	Reason           string `json:"reason"`
	DecidedBy        string `json:"decided_by"`
}

func (s *LedgerService) LinkExternalIdentity(ctx context.Context, req LinkExternalIdentityRequest) (storage.WriteResult[core.ExternalIdentity], error) {
	req.Provider = strings.TrimSpace(req.Provider)
	req.EntityType = strings.TrimSpace(req.EntityType)
	req.EntityID = strings.TrimSpace(req.EntityID)
	req.ExternalID = strings.TrimSpace(req.ExternalID)
	req.SourceMetadataID = strings.TrimSpace(req.SourceMetadataID)
	req.Note = strings.TrimSpace(req.Note)
	req.Reason = strings.TrimSpace(req.Reason)
	req.DecidedBy = strings.TrimSpace(req.DecidedBy)
	if err := core.ValidateLinkExternalIdentity(req.Provider, req.EntityType, req.EntityID, req.ExternalID, req.Reason, req.DecidedBy); err != nil {
		return storage.WriteResult[core.ExternalIdentity]{}, err
	}
	idem, err := makeIdempotency("external_identity.link", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[core.ExternalIdentity]{}, err
	}
	extID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.ExternalIdentity]{}, err
	}
	decID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[core.ExternalIdentity]{}, err
	}
	return s.store.LinkExternalIdentity(ctx, idem, storage.LinkExternalIdentityParams{
		ExtID:            extID,
		DecisionID:       decID,
		Provider:         req.Provider,
		EntityType:       req.EntityType,
		EntityID:         req.EntityID,
		ExternalID:       req.ExternalID,
		SourceMetadataID: req.SourceMetadataID,
		Note:             req.Note,
		Reason:           req.Reason,
		DecidedBy:        req.DecidedBy,
	})
}

// --- Queries ---

func (s *LedgerService) GetArtist(ctx context.Context, id string) (core.Artist, error) {
	return s.store.GetArtist(ctx, strings.TrimSpace(id))
}

func (s *LedgerService) FindArtists(ctx context.Context, query string) ([]core.Artist, error) {
	return s.store.FindArtists(ctx, query)
}

func (s *LedgerService) GetRelease(ctx context.Context, id string) (core.Release, error) {
	return s.store.GetRelease(ctx, strings.TrimSpace(id))
}

func (s *LedgerService) FindReleaseCandidates(ctx context.Context, f storage.ReleaseFilter) ([]core.Release, error) {
	return s.store.FindReleaseCandidates(ctx, f)
}

func (s *LedgerService) GetItem(ctx context.Context, id string) (storage.ItemDetail, error) {
	return s.store.GetItem(ctx, strings.TrimSpace(id))
}

func (s *LedgerService) ListItems(ctx context.Context, f storage.ItemFilter) (storage.ItemPage, error) {
	return s.store.ListItems(ctx, f)
}

func (s *LedgerService) LoadActiveCollectionBatch(ctx context.Context) (storage.ActiveCollectionBatch, error) {
	return s.store.LoadActiveCollectionBatch(ctx)
}

func (s *LedgerService) LoadActiveReleaseBriefs(ctx context.Context) ([]storage.ActiveReleaseBrief, map[string]storage.ArtistDisplayRow, error) {
	return s.store.LoadActiveReleaseBriefs(ctx)
}

func (s *LedgerService) Stats(ctx context.Context) (core.CollectionStats, error) {
	items, releases, err := s.store.LoadItemsAndReleases(ctx)
	if err != nil {
		return core.CollectionStats{}, err
	}
	return core.ComputeCollectionStats(items, releases)
}

func (s *LedgerService) ListDecisions(ctx context.Context, releaseID string) ([]core.LedgerDecision, error) {
	return s.store.ListDecisions(ctx, strings.TrimSpace(releaseID))
}

func (s *LedgerService) SchemaVersion(ctx context.Context) (int, error) {
	return storage.SchemaVersion(ctx, s.db)
}

func (s *LedgerService) LookupIdempotencyRecord(ctx context.Context, scope, key string) (storage.IdempotencyRecord, bool, error) {
	return s.store.LookupIdempotencyRecord(ctx, scope, key)
}

func (s *LedgerService) FindArtistsExactCI(ctx context.Context, name string) ([]core.Artist, error) {
	return s.store.FindArtistsExactCI(ctx, name)
}

func (s *LedgerService) FindReleasesByExternalID(ctx context.Context, provider, externalID string) ([]core.Release, error) {
	return s.store.FindReleasesByExternalID(ctx, provider, externalID)
}

func (s *LedgerService) FindReleasesByNormalizedBarcode(ctx context.Context, normalizedBarcode string) ([]core.Release, error) {
	return s.store.FindReleasesByNormalizedBarcode(ctx, normalizedBarcode)
}

func (s *LedgerService) FindReleasesByArtistAndTitleCI(ctx context.Context, artistID, title string) ([]core.Release, error) {
	return s.store.FindReleasesByArtistAndTitleCI(ctx, artistID, title)
}

func (s *LedgerService) FindActiveItemsByReleaseIDs(ctx context.Context, releaseIDs []string) (map[string][]core.CollectionItem, error) {
	return s.store.FindActiveItemsByReleaseIDs(ctx, releaseIDs)
}
