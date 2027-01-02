package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/branches/intake"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// IntakeServiceDeps configures external/filesystem dependencies for IntakeService.
type IntakeServiceDeps struct {
	CoverDir           string
	Offline            bool
	DiscogsToken       string
	CacheDir           string
	DiscogsBaseURL     string
	MBBaseURL          string
	HTTPClient         *http.Client
	CoverFetcher       *lookup.CoverFetcher
	PostIntakeEnqueuer PostIntakeEnqueuer
	Now                func() time.Time
	MinInterval        time.Duration
	RetryBase          time.Duration
}

// IntakeService orchestrates read-only preview, Core-ledger-safe physical intake
// commit (exclusively via LedgerService), best-effort Gallery linkage, 4-tier
// quality-first cover fetching, and B4 manual fallback search.
type IntakeService struct {
	readLedger   *LedgerService
	writeLedger  *LedgerService
	readGallery  *storage.GalleryStore
	writeGallery *storage.GalleryStore
	coverFetcher *lookup.CoverFetcher
	deps         IntakeServiceDeps
}

// NewIntakeService creates an IntakeService backed by a single writable DB pool
// (convenience constructor for CLI and unit tests).
func NewIntakeService(db *sql.DB, deps IntakeServiceDeps) *IntakeService {
	return NewIntakeServiceWithWriter(db, db, deps)
}

// NewIntakeServiceWithWriter creates an IntakeService with separated read and
// write pools. When writeDB is nil, Commit fails closed while Preview and Search
// remain usable.
func NewIntakeServiceWithWriter(readDB, writeDB *sql.DB, deps IntakeServiceDeps) *IntakeService {
	readGallery := storage.NewGalleryStore(readDB)
	if deps.Now != nil {
		readGallery.SetClock(deps.Now)
	}
	var writeLedger *LedgerService
	var writeGallery *storage.GalleryStore
	if writeDB != nil {
		writeLedger = NewLedgerService(writeDB)
		writeGallery = storage.NewGalleryStore(writeDB)
		if deps.Now != nil {
			writeGallery.SetClock(deps.Now)
		}
	}
	fetcher := deps.CoverFetcher
	if fetcher == nil {
		fetcher = lookup.NewCoverFetcher(lookup.CoverFetchOptions{
			HTTPClient: deps.HTTPClient,
			Offline:    deps.Offline,
		})
	}
	return &IntakeService{
		readLedger:   NewLedgerService(readDB),
		writeLedger:  writeLedger,
		readGallery:  readGallery,
		writeGallery: writeGallery,
		coverFetcher: fetcher,
		deps:         deps,
	}
}

// IntakeBlockedError is returned when Commit is blocked fail-closed by an
// unresolved duplicate edition or missing decision parameter.
type IntakeBlockedError struct {
	Code    string              `json:"code"`
	Message string              `json:"message"`
	Preview IntakePreviewResult `json:"preview"`
}

func (e *IntakeBlockedError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// IntakePreviewItemSummary exposes the normalized identity fields echoed by Preview.
type IntakePreviewItemSummary struct {
	Schema           string            `json:"schema"`
	Artist           string            `json:"artist"`
	Title            string            `json:"title"`
	ReleaseYear      *int              `json:"release_year,omitempty"`
	Label            string            `json:"label,omitempty"`
	CatalogNo        string            `json:"catalog_no,omitempty"`
	Barcode          string            `json:"barcode,omitempty"`
	Country          string            `json:"country,omitempty"`
	Format           string            `json:"format,omitempty"`
	ReleaseType      string            `json:"release_type,omitempty"`
	IsClassical      bool              `json:"is_classical,omitempty"`
	DiscogsReleaseID int64             `json:"discogs_release_id,omitempty"`
	DiscogsMasterID  int64             `json:"discogs_master_id,omitempty"`
	MBID             string            `json:"mbid,omitempty"`
	Resolution       intake.Resolution `json:"resolution,omitempty"`
	TargetReleaseID  string            `json:"target_release_id,omitempty"`
	TargetWorkID     string            `json:"target_work_id,omitempty"`
}

// IntakePreviewResult is returned by Preview (strictly read-only).
type IntakePreviewResult struct {
	Item     IntakePreviewItemSummary `json:"item"`
	Replayed bool                     `json:"replayed,omitempty"`
	intake.PreviewDecision
}

// IntakeCommitResult summarizes the outcome of Commit.
type IntakeCommitResult struct {
	Replayed            bool               `json:"replayed"`
	ArtistID            string             `json:"artist_id"`
	ArtistCreated       bool               `json:"artist_created"`
	ReleaseID           string             `json:"release_id"`
	ReleaseCreated      bool               `json:"release_created"`
	ReleaseStatus       core.ReleaseStatus `json:"release_status"`
	ItemID              string             `json:"item_id"`
	EvidenceID          string             `json:"evidence_id,omitempty"`
	ExternalIdentityIDs []string           `json:"external_identity_ids"`
	WorkID              string             `json:"work_id,omitempty"`
	WorkAction          string             `json:"work_action,omitempty"`
	Repertoire          string             `json:"repertoire"`
	CoverID             string             `json:"cover_id,omitempty"`
	CoverSource         string             `json:"cover_source,omitempty"`
	CoverRelPath        string             `json:"cover_rel_path,omitempty"`
	DominantRGB         string             `json:"dominant_rgb,omitempty"`
	EnrichedSource      string             `json:"enriched_source,omitempty"`
	EnrichedTracks      int                `json:"enriched_tracks,omitempty"`
	EnrichedCredits     int                `json:"enriched_credits,omitempty"`
	EnrichmentQueued    bool               `json:"enrichment_queued,omitempty"`
	Warnings            []string           `json:"warnings"`
}

// IntakeSearchQuery describes a manual fallback search request.
type IntakeSearchQuery struct {
	Barcode string
	CatNo   string
	Label   string
	Artist  string
	Title   string
	Page    int
}

// IntakeSearchCandidate is a normalized search result aligned with intake_item/v1.
type IntakeSearchCandidate struct {
	Provider         string `json:"provider"`
	Artist           string `json:"artist"`
	Title            string `json:"title"`
	ReleaseYear      *int   `json:"release_year,omitempty"`
	Label            string `json:"label,omitempty"`
	CatalogNo        string `json:"catalog_no,omitempty"`
	Barcode          string `json:"barcode,omitempty"`
	Country          string `json:"country,omitempty"`
	Format           string `json:"format,omitempty"`
	DiscogsReleaseID int64  `json:"discogs_release_id,omitempty"`
	DiscogsMasterID  int64  `json:"discogs_master_id,omitempty"`
	MBID             string `json:"mbid,omitempty"`
	DiscogsCoverURL  string `json:"discogs_cover_url,omitempty"`
}

// IntakeSearchResult wraps manual fallback search results.
type IntakeSearchResult struct {
	Candidates []IntakeSearchCandidate `json:"candidates"`
	Page       int                     `json:"page"`
	Pages      int                     `json:"pages"`
	Warnings   []string                `json:"warnings"`
}

func summarizeIntakeItem(in intake.IntakeItem) IntakePreviewItemSummary {
	return IntakePreviewItemSummary{
		Schema:           in.Schema,
		Artist:           in.Artist,
		Title:            in.Title,
		ReleaseYear:      in.ReleaseYear,
		Label:            in.Label,
		CatalogNo:        in.CatalogNo,
		Barcode:          in.Barcode,
		Country:          in.Country,
		Format:           in.Format,
		ReleaseType:      in.ReleaseType,
		IsClassical:      in.IsClassical,
		DiscogsReleaseID: in.DiscogsReleaseID,
		DiscogsMasterID:  in.DiscogsMasterID,
		MBID:             in.MBID,
		Resolution:       in.Resolution,
		TargetReleaseID:  in.TargetReleaseID,
		TargetWorkID:     in.TargetWorkID,
	}
}

// Preview evaluates an intake item strictly read-only against the local ledger
// and gallery_works tables. If idempotency_key matches an already-committed
// request, it reports Replayed=true (or ErrIdempotencyConflict on payload mismatch).
func (s *IntakeService) Preview(ctx context.Context, item intake.IntakeItem) (IntakePreviewResult, error) {
	clean, err := intake.ValidateAndNormalizeItem(item, false)
	if err != nil {
		return IntakePreviewResult{}, err
	}
	if clean.IdempotencyKey != "" {
		itemKey := "intake:" + clean.IdempotencyKey + ":item"
		if rec, found, lerr := s.readLedger.LookupIdempotencyRecord(ctx, "collection_item.add", itemKey); lerr != nil {
			return IntakePreviewResult{}, lerr
		} else if found {
			reqHash, herr := core.CanonicalRequestHash(canonicalIntakePayload(clean))
			if herr != nil {
				return IntakePreviewResult{}, herr
			}
			var addRes storage.AddItemResult
			if err := json.Unmarshal([]byte(rec.ResponseJSON), &addRes); err == nil {
				var ev struct {
					IntakeRequestHash string `json:"intake_request_hash"`
				}
				_ = json.Unmarshal([]byte(addRes.Decision.EvidenceJSON), &ev)
				if ev.IntakeRequestHash != "" && ev.IntakeRequestHash != reqHash {
					return IntakePreviewResult{}, fmt.Errorf("%w: intake idempotency_key %q reused with different payload", storage.ErrIdempotencyConflict, clean.IdempotencyKey)
				}
			}
			relStatus := core.ReleasePendingConfirmation
			if clean.DiscogsReleaseID > 0 || strings.TrimSpace(clean.MBID) != "" {
				relStatus = core.ReleaseConfirmed
			}
			return IntakePreviewResult{
				Item:     summarizeIntakeItem(clean),
				Replayed: true,
				PreviewDecision: intake.PreviewDecision{
					Status:          intake.StatusReady,
					ReleaseStatus:   relStatus,
					MatchedArtists:  []intake.ExistingArtistCandidate{},
					MatchedReleases: []intake.ExistingReleaseSummary{},
					MatchedWorks:    []intake.ExistingWorkSummary{},
					CoverCandidates: intake.BuildCoverCandidates(clean),
					Warnings:        []string{},
				},
			}, nil
		}
	}
	return s.previewNormalized(ctx, clean, "")
}

func (s *IntakeService) previewNormalized(ctx context.Context, clean intake.IntakeItem, ignoreDuplicateReleaseID string) (IntakePreviewResult, error) {
	artists, err := s.readLedger.FindArtistsExactCI(ctx, clean.Artist)
	if err != nil {
		return IntakePreviewResult{}, err
	}
	exactArtists := make([]intake.ExistingArtistCandidate, 0, len(artists))
	for _, a := range artists {
		exactArtists = append(exactArtists, intake.ExistingArtistCandidate{
			ID:             a.ID,
			CanonicalName:  a.CanonicalName,
			DisplayName:    a.DisplayName,
			Disambiguation: a.Disambiguation,
		})
	}

	// Duplicate edition detection (discogs_release_id / mbid / normalized barcode).
	dupByID := make(map[string]core.Release)
	dupReasons := make(map[string][]string)
	dupReasonSeen := make(map[string]map[string]bool)
	addDup := func(rel core.Release, reason string) {
		if ignoreDuplicateReleaseID != "" && rel.ID == ignoreDuplicateReleaseID {
			return
		}
		dupByID[rel.ID] = rel
		if dupReasonSeen[rel.ID] == nil {
			dupReasonSeen[rel.ID] = make(map[string]bool)
		}
		if !dupReasonSeen[rel.ID][reason] {
			dupReasonSeen[rel.ID][reason] = true
			dupReasons[rel.ID] = append(dupReasons[rel.ID], reason)
		}
	}

	if clean.DiscogsReleaseID > 0 {
		rels, rerr := s.readLedger.FindReleasesByExternalID(ctx, "discogs", strconv.FormatInt(clean.DiscogsReleaseID, 10))
		if rerr != nil {
			return IntakePreviewResult{}, rerr
		}
		for _, r := range rels {
			addDup(r, "discogs_release_id")
		}
	}
	if clean.MBID != "" {
		rels, rerr := s.readLedger.FindReleasesByExternalID(ctx, "musicbrainz", clean.MBID)
		if rerr != nil {
			return IntakePreviewResult{}, rerr
		}
		for _, r := range rels {
			addDup(r, "mbid")
		}
	}
	if normBC := intake.NormalizeBarcode(clean.Barcode); normBC != "" {
		rels, rerr := s.readLedger.FindReleasesByNormalizedBarcode(ctx, normBC)
		if rerr != nil {
			return IntakePreviewResult{}, rerr
		}
		for _, r := range rels {
			addDup(r, "barcode")
		}
	}

	// Existing work / same-title release detection (only when a unique exact artist matches).
	var workRows []storage.GalleryWorkRow
	workReleaseIDs := make(map[string][]string)
	var sameTitleRels []core.Release
	allRelByID := make(map[string]core.Release)
	for id, r := range dupByID {
		allRelByID[id] = r
	}

	if len(exactArtists) == 1 {
		artistID := exactArtists[0].ID
		if !clean.IsClassical {
			workRows, err = s.readGallery.FindAlbumWorksByArtistAndTitleCI(ctx, artistID, clean.Title)
			if err != nil {
				return IntakePreviewResult{}, err
			}
			for _, w := range workRows {
				rids, lerr := s.readGallery.ListReleaseIDsByWork(ctx, w.ID)
				if lerr != nil {
					return IntakePreviewResult{}, lerr
				}
				workReleaseIDs[w.ID] = rids
				for _, rid := range rids {
					if _, loaded := allRelByID[rid]; !loaded {
						rel, gerr := s.readLedger.GetRelease(ctx, rid)
						if errors.Is(gerr, core.ErrNotFound) {
							continue
						}
						if gerr != nil {
							return IntakePreviewResult{}, gerr
						}
						allRelByID[rid] = rel
					}
				}
			}
		}

		sameTitleRels, err = s.readLedger.FindReleasesByArtistAndTitleCI(ctx, artistID, clean.Title)
		if err != nil {
			return IntakePreviewResult{}, err
		}
		for _, r := range sameTitleRels {
			if ignoreDuplicateReleaseID != "" && r.ID == ignoreDuplicateReleaseID {
				continue
			}
			allRelByID[r.ID] = r
		}
	}

	// Batch load active collection_items & linked work_id for all candidate releases.
	allRelIDs := make([]string, 0, len(allRelByID))
	for id := range allRelByID {
		allRelIDs = append(allRelIDs, id)
	}
	sort.Strings(allRelIDs)

	itemsByRel, err := s.readLedger.FindActiveItemsByReleaseIDs(ctx, allRelIDs)
	if err != nil {
		return IntakePreviewResult{}, err
	}
	workIDByRel, err := s.readGallery.ListFirstWorkIDByReleaseIDs(ctx, allRelIDs)
	if err != nil {
		return IntakePreviewResult{}, err
	}

	buildSummary := func(rel core.Release, reasons []string) intake.ExistingReleaseSummary {
		items := itemsByRel[rel.ID]
		itemSummaries := make([]intake.ExistingItemSummary, 0, len(items))
		kindSeen := make(map[string]bool)
		kinds := make([]string, 0, 2)
		for _, it := range items {
			k := string(it.Kind)
			if !kindSeen[k] {
				kindSeen[k] = true
				kinds = append(kinds, k)
			}
			itemSummaries = append(itemSummaries, intake.ExistingItemSummary{
				ItemID:        it.ID,
				Kind:          k,
				Status:        string(it.Status),
				Condition:     it.Condition,
				ShelfLocation: it.ShelfLocation,
				AcquiredOn:    it.AcquiredOn,
			})
		}
		sort.Strings(kinds)
		if reasons == nil {
			reasons = []string{}
		}
		return intake.ExistingReleaseSummary{
			ReleaseID:     rel.ID,
			Title:         rel.Title,
			Format:        rel.Format,
			Label:         rel.Label,
			CatalogNumber: rel.CatalogNumber,
			Barcode:       rel.Barcode,
			Country:       rel.Country,
			ReleaseYear:   rel.ReleaseYear,
			Status:        string(rel.Status),
			WorkID:        workIDByRel[rel.ID],
			MatchReasons:  reasons,
			MediaKinds:    kinds,
			Items:         itemSummaries,
		}
	}

	dupIDs := make([]string, 0, len(dupByID))
	for id := range dupByID {
		dupIDs = append(dupIDs, id)
	}
	sort.Strings(dupIDs)
	dupSummaries := make([]intake.ExistingReleaseSummary, 0, len(dupIDs))
	for _, id := range dupIDs {
		dupSummaries = append(dupSummaries, buildSummary(dupByID[id], dupReasons[id]))
	}

	workSummaries := make([]intake.ExistingWorkSummary, 0, len(workRows))
	for _, w := range workRows {
		rels := make([]intake.ExistingReleaseSummary, 0, len(workReleaseIDs[w.ID]))
		for _, rid := range workReleaseIDs[w.ID] {
			if ignoreDuplicateReleaseID != "" && rid == ignoreDuplicateReleaseID {
				continue
			}
			rel, ok := allRelByID[rid]
			if !ok {
				continue
			}
			rels = append(rels, buildSummary(rel, []string{"work_match"}))
		}
		workSummaries = append(workSummaries, intake.ExistingWorkSummary{
			WorkID:           w.ID,
			Title:            w.Title,
			Kind:             w.Kind,
			ReleaseType:      w.ReleaseType,
			FirstReleaseYear: w.FirstReleaseYear,
			Releases:         rels,
		})
	}

	sameTitleSummaries := make([]intake.ExistingReleaseSummary, 0, len(sameTitleRels))
	for _, rel := range sameTitleRels {
		if ignoreDuplicateReleaseID != "" && rel.ID == ignoreDuplicateReleaseID {
			continue
		}
		sameTitleSummaries = append(sameTitleSummaries, buildSummary(rel, []string{"same_artist_title"}))
	}

	decision := intake.EvaluatePreview(clean, intake.PreviewContext{
		ExactArtists:      exactArtists,
		DuplicateReleases: dupSummaries,
		WorkMatches:       workSummaries,
		SameTitleReleases: sameTitleSummaries,
	})
	return IntakePreviewResult{
		Item:            summarizeIntakeItem(clean),
		PreviewDecision: decision,
	}, nil
}

func canonicalIntakePayload(in intake.IntakeItem) map[string]any {
	coverHash := ""
	if in.CoverDataBase64 != "" {
		sum := sha256.Sum256([]byte(in.CoverDataBase64))
		coverHash = hex.EncodeToString(sum[:])
	}
	return map[string]any{
		"schema":                in.Schema,
		"artist":                in.Artist,
		"title":                 in.Title,
		"release_year":          in.ReleaseYear,
		"label":                 in.Label,
		"catalog_no":            in.CatalogNo,
		"barcode":               in.Barcode,
		"country":               in.Country,
		"format":                in.Format,
		"release_type":          in.ReleaseType,
		"is_classical":          in.IsClassical,
		"discogs_release_id":    in.DiscogsReleaseID,
		"discogs_master_id":     in.DiscogsMasterID,
		"mbid":                  in.MBID,
		"raw_evidence_provider": in.RawEvidenceProvider,
		"raw_evidence_json":     string(in.RawEvidenceJSON),
		"acquired_on":           in.AcquiredOn,
		"acquisition_channel":   in.AcquisitionChannel,
		"price_cents":           in.PriceCents,
		"currency":              in.Currency,
		"condition":             in.Condition,
		"shelf_location":        in.ShelfLocation,
		"notes":                 in.Notes,
		"itunes_artwork_url":    in.ITunesArtworkURL,
		"discogs_cover_url":     in.DiscogsCoverURL,
		"cover_b64_sha256":      coverHash,
		"resolution":            in.Resolution,
		"target_release_id":     in.TargetReleaseID,
		"target_work_id":        in.TargetWorkID,
		"enrich":                in.Enrich,
		"decided_by":            in.DecidedBy,
		"reason":                in.Reason,
	}
}

// Commit validates, checks idempotency, runs preflight, writes Core facts
// exclusively through LedgerService, and performs best-effort Gallery linkage.
func (s *IntakeService) Commit(ctx context.Context, item intake.IntakeItem) (IntakeCommitResult, error) {
	if s.writeLedger == nil || s.writeGallery == nil {
		return IntakeCommitResult{}, errors.New("intake writes are disabled (read-only mode)")
	}
	clean, err := intake.ValidateAndNormalizeItem(item, true)
	if err != nil {
		return IntakeCommitResult{}, err
	}
	reqHash, err := core.CanonicalRequestHash(canonicalIntakePayload(clean))
	if err != nil {
		return IntakeCommitResult{}, err
	}

	key := clean.IdempotencyKey
	itemKey := "intake:" + key + ":item"

	// 1. Idempotent replay check MUST run before Preview duplicate blocking so a
	// retried commit with the same idempotency_key replays cleanly.
	if rec, found, err := s.readLedger.LookupIdempotencyRecord(ctx, "collection_item.add", itemKey); err != nil {
		return IntakeCommitResult{}, err
	} else if found {
		var addRes storage.AddItemResult
		if err := json.Unmarshal([]byte(rec.ResponseJSON), &addRes); err != nil {
			return IntakeCommitResult{}, fmt.Errorf("intake: decode replayed item result: %w", err)
		}
		var ev struct {
			IntakeRequestHash string `json:"intake_request_hash"`
		}
		_ = json.Unmarshal([]byte(addRes.Decision.EvidenceJSON), &ev)
		if ev.IntakeRequestHash != "" && ev.IntakeRequestHash != reqHash {
			return IntakeCommitResult{}, fmt.Errorf("%w: intake idempotency_key %q reused with different payload", storage.ErrIdempotencyConflict, key)
		}
		return s.buildReplayedResult(ctx, addRes.Item)
	}

	// 2. Partial-retry recovery: check if this exact key already created a release
	// before a previous failure prior to AddItem.
	ownedReleaseID := ""
	if relRec, found, err := s.readLedger.LookupIdempotencyRecord(ctx, "release.create", "intake:"+key+":release"); err != nil {
		return IntakeCommitResult{}, err
	} else if found && relRec.EntityID != nil {
		ownedReleaseID = *relRec.EntityID
	}

	// 3. Preflight reconciliation check.
	preview, err := s.previewNormalized(ctx, clean, ownedReleaseID)
	if err != nil {
		return IntakeCommitResult{}, err
	}
	if preview.ConflictKind == intake.ConflictDuplicateEdition && preview.Status != intake.StatusReady {
		return IntakeCommitResult{}, &IntakeBlockedError{
			Code:    "DUPLICATE_EDITION",
			Message: "duplicate edition found; pass resolution=add_copy (and target_release_id if multiple) to add another copy",
			Preview: preview,
		}
	}
	if preview.Status == intake.StatusNeedsDecision && preview.ConflictKind != intake.ConflictExistingWorkMatch {
		return IntakeCommitResult{}, &IntakeBlockedError{
			Code:    "NEEDS_DECISION",
			Message: "intake requires explicit decision parameters before commit",
			Preview: preview,
		}
	}

	effectiveRes := preview.EffectiveResolution
	targetReleaseID := preview.TargetReleaseID
	if effectiveRes == "" && preview.ConflictKind == intake.ConflictExistingWorkMatch {
		effectiveRes = intake.ResolutionLinkSameWork
	}

	// Validate explicit target references before writing any Core row.
	var targetRel core.Release
	hasTargetRel := false
	if effectiveRes == intake.ResolutionAddCopy || effectiveRes == intake.ResolutionAttachExistingRelease {
		if targetReleaseID == "" {
			return IntakeCommitResult{}, &IntakeBlockedError{
				Code:    "NEEDS_DECISION",
				Message: "target_release_id is required for " + string(effectiveRes),
				Preview: preview,
			}
		}
		targetRel, err = s.readLedger.GetRelease(ctx, targetReleaseID)
		if err != nil {
			return IntakeCommitResult{}, err
		}
		hasTargetRel = true
	}
	if clean.TargetWorkID != "" && effectiveRes != intake.ResolutionNewWork {
		if _, err := s.readGallery.GetWork(ctx, clean.TargetWorkID); err != nil {
			return IntakeCommitResult{}, err
		}
	}

	out := IntakeCommitResult{
		ExternalIdentityIDs: []string{},
		Repertoire:          string(gallery.RepertoirePop),
		Warnings:            append([]string{}, preview.Warnings...),
	}
	if clean.IsClassical {
		out.Repertoire = string(gallery.RepertoireClassical)
	}

	// 4. Core Ledger Writes (exclusively through LedgerService).
	var artistID string
	var release core.Release
	releaseCreated := false

	if hasTargetRel {
		release = targetRel
		if len(targetRel.Artists) > 0 {
			artistID = targetRel.Artists[0].ArtistID
		} else if preview.ArtistAction == intake.ArtistReuseExact {
			artistID = preview.MatchedArtistID
		}
	} else {
		if preview.ArtistAction == intake.ArtistReuseExact {
			artistID = preview.MatchedArtistID
		} else {
			artRes, aerr := s.writeLedger.CreateArtist(ctx, CreateArtistRequest{
				IdempotencyKey: "intake:" + key + ":artist",
				CanonicalName:  clean.Artist,
			})
			if aerr != nil {
				return IntakeCommitResult{}, aerr
			}
			artistID = artRes.Value.ID
			out.ArtistCreated = !artRes.Replayed
		}

		relRes, rerr := s.writeLedger.CreateRelease(ctx, CreateReleaseRequest{
			IdempotencyKey: "intake:" + key + ":release",
			Input: core.CreateReleaseInput{
				Title:         clean.Title,
				Label:         clean.Label,
				CatalogNumber: clean.CatalogNo,
				Barcode:       clean.Barcode,
				ReleaseYear:   clean.ReleaseYear,
				Country:       clean.Country,
				Format:        clean.Format,
				Artists: []core.CreateReleaseArtistInput{
					{
						ArtistID:     artistID,
						Position:     1,
						Role:         core.RoleMain,
						CreditedName: clean.Artist,
					},
				},
			},
		})
		if rerr != nil {
			return IntakeCommitResult{}, rerr
		}
		release = relRes.Value
		releaseCreated = true
		out.ReleaseCreated = !relRes.Replayed
	}

	// Record optional raw evidence.
	if clean.RawEvidenceJSON != "" {
		evRes, eerr := s.writeLedger.RecordEvidence(ctx, RecordEvidenceRequest{
			IdempotencyKey: "intake:" + key + ":evidence",
			EntityType:     "release",
			EntityID:       release.ID,
			Provider:       clean.RawEvidenceProvider,
			PayloadJSON:    string(clean.RawEvidenceJSON),
		})
		if eerr != nil {
			return IntakeCommitResult{}, eerr
		}
		out.EvidenceID = evRes.Value.ID
	}

	// Link external identities (never link discogs_master_id as provider="discogs").
	if clean.DiscogsReleaseID > 0 {
		idStr := strconv.FormatInt(clean.DiscogsReleaseID, 10)
		existing, eerr := s.readLedger.FindReleasesByExternalID(ctx, "discogs", idStr)
		if eerr != nil {
			return IntakeCommitResult{}, eerr
		}
		alreadyOnTarget := false
		for _, r := range existing {
			if r.ID == release.ID {
				alreadyOnTarget = true
				break
			}
		}
		if !alreadyOnTarget {
			extRes, lerr := s.writeLedger.LinkExternalIdentity(ctx, LinkExternalIdentityRequest{
				IdempotencyKey:   "intake:" + key + ":ext:discogs",
				Provider:         "discogs",
				EntityType:       "release",
				EntityID:         release.ID,
				ExternalID:       idStr,
				SourceMetadataID: out.EvidenceID,
				Reason:           "intake: linked discogs release",
				DecidedBy:        clean.DecidedBy,
			})
			if lerr != nil {
				return IntakeCommitResult{}, lerr
			}
			out.ExternalIdentityIDs = append(out.ExternalIdentityIDs, extRes.Value.ID)
		}
	}
	if clean.MBID != "" {
		existing, eerr := s.readLedger.FindReleasesByExternalID(ctx, "musicbrainz", clean.MBID)
		if eerr != nil {
			return IntakeCommitResult{}, eerr
		}
		alreadyOnTarget := false
		for _, r := range existing {
			if r.ID == release.ID {
				alreadyOnTarget = true
				break
			}
		}
		if !alreadyOnTarget {
			extRes, lerr := s.writeLedger.LinkExternalIdentity(ctx, LinkExternalIdentityRequest{
				IdempotencyKey:   "intake:" + key + ":ext:musicbrainz",
				Provider:         "musicbrainz",
				EntityType:       "release",
				EntityID:         release.ID,
				ExternalID:       clean.MBID,
				SourceMetadataID: out.EvidenceID,
				Reason:           "intake: linked musicbrainz release",
				DecidedBy:        clean.DecidedBy,
			})
			if lerr != nil {
				return IntakeCommitResult{}, lerr
			}
			out.ExternalIdentityIDs = append(out.ExternalIdentityIDs, extRes.Value.ID)
		}
	}

	// K3: New releases start as pending_confirmation; promote to confirmed only
	// when backed by a confirmed external edition ID (discogs_release_id / mbid).
	if releaseCreated && (clean.DiscogsReleaseID > 0 || clean.MBID != "") {
		curRel, gerr := s.readLedger.GetRelease(ctx, release.ID)
		if gerr != nil {
			return IntakeCommitResult{}, gerr
		}
		if curRel.Status == core.ReleasePendingConfirmation {
			confirmPayload := map[string]any{
				"source": "intake_item/v1",
			}
			if clean.DiscogsReleaseID > 0 {
				confirmPayload["discogs_release_id"] = clean.DiscogsReleaseID
			}
			if clean.DiscogsMasterID > 0 {
				confirmPayload["discogs_master_id"] = clean.DiscogsMasterID
			}
			if clean.MBID != "" {
				confirmPayload["mbid"] = clean.MBID
			}
			evBytes, _ := json.Marshal(confirmPayload)
			confRes, cerr := s.writeLedger.ConfirmRelease(ctx, ConfirmReleaseRequest{
				IdempotencyKey:   "intake:" + key + ":confirm",
				ReleaseID:        release.ID,
				Reason:           "intake: confirmed via external identity",
				EvidenceJSON:     string(evBytes),
				DecidedBy:        clean.DecidedBy,
				SourceMetadataID: out.EvidenceID,
			})
			if cerr != nil {
				return IntakeCommitResult{}, cerr
			}
			release = confRes.Value.Release
		} else {
			release = curRel
		}
	}

	// Count existing active physical items on target release so add_copy does not
	// fail ValidateAddItem when the existing duplicate edition is digital-only.
	itemsMap, err := s.readLedger.FindActiveItemsByReleaseIDs(ctx, []string{release.ID})
	if err != nil {
		return IntakeCommitResult{}, err
	}
	existingPhysical := 0
	for _, it := range itemsMap[release.ID] {
		if it.Kind == core.KindPhysical && it.Status == core.ItemActive {
			existingPhysical++
		}
	}
	additionalCopy := false
	if existingPhysical > 0 {
		if effectiveRes != intake.ResolutionAddCopy {
			return IntakeCommitResult{}, fmt.Errorf("%w: %d physical copy(s) already recorded for release %s",
				core.ErrAdditionalCopyRequired, existingPhysical, release.ID)
		}
		additionalCopy = true
	}

	claimEv := map[string]any{
		"source":              "intake_item/v1",
		"intake_request_hash": reqHash,
		"idempotency_key":     key,
		"resolution":          string(effectiveRes),
	}
	if clean.DiscogsReleaseID > 0 {
		claimEv["discogs_release_id"] = clean.DiscogsReleaseID
	}
	if clean.DiscogsMasterID > 0 {
		claimEv["discogs_master_id"] = clean.DiscogsMasterID
	}
	if clean.MBID != "" {
		claimEv["mbid"] = clean.MBID
	}
	claimEvBytes, _ := json.Marshal(claimEv)

	itemRes, err := s.writeLedger.AddItem(ctx, AddItemRequest{
		IdempotencyKey: itemKey,
		Input: core.AddItemInput{
			ReleaseID:          release.ID,
			Kind:               core.KindPhysical,
			AdditionalCopy:     additionalCopy,
			AcquiredOn:         clean.AcquiredOn,
			AcquisitionChannel: clean.AcquisitionChannel,
			PriceCents:         clean.PriceCents,
			Currency:           clean.Currency,
			Condition:          clean.Condition,
			ShelfLocation:      clean.ShelfLocation,
			Notes:              clean.Notes,
			Reason:             clean.Reason,
			EvidenceJSON:       string(claimEvBytes),
			DecidedBy:          clean.DecidedBy,
			SourceMetadataID:   out.EvidenceID,
		},
	})
	if err != nil {
		return IntakeCommitResult{}, err
	}

	out.ArtistID = artistID
	out.ReleaseID = release.ID
	out.ReleaseStatus = release.Status
	out.ItemID = itemRes.Value.Item.ID

	// 5. Best-effort Gallery immediate visibility linkage.
	s.linkGalleryBestEffort(ctx, clean, release, artistID, effectiveRes, preview, &out)

	// 6. Non-blocking async Post-Intake Enrichment Hook (new commits only).
	if s.deps.PostIntakeEnqueuer != nil {
		out.EnrichmentQueued = s.deps.PostIntakeEnqueuer.Enqueue(PostIntakeJob{
			ReleaseID:        release.ID,
			ArtistID:         artistID,
			Repertoire:       out.Repertoire,
			DiscogsReleaseID: clean.DiscogsReleaseID,
			MBID:             clean.MBID,
			CoverDir:         strings.TrimSpace(s.deps.CoverDir),
			CoverSource:      out.CoverSource,
			AlreadyEnriched:  out.EnrichedTracks > 0,
		})
	}
	return out, nil
}

func (s *IntakeService) buildReplayedResult(ctx context.Context, item core.CollectionItem) (IntakeCommitResult, error) {
	out := IntakeCommitResult{
		Replayed:            true,
		ReleaseID:           item.ReleaseID,
		ItemID:              item.ID,
		ExternalIdentityIDs: []string{},
		Repertoire:          string(gallery.RepertoirePop),
		Warnings:            []string{},
	}
	rel, err := s.readLedger.GetRelease(ctx, item.ReleaseID)
	if err == nil {
		out.ReleaseStatus = rel.Status
		if len(rel.Artists) > 0 {
			out.ArtistID = rel.Artists[0].ArtistID
		}
	}
	if prof, err := s.readGallery.GetReleaseProfile(ctx, item.ReleaseID); err == nil && prof.Repertoire != "" {
		out.Repertoire = prof.Repertoire
	}
	if contents, err := s.readGallery.ListContentsByRelease(ctx, item.ReleaseID); err == nil && len(contents) > 0 {
		out.WorkID = contents[0].Work.ID
		out.WorkAction = "already_linked"
	}
	if covers, err := s.readGallery.ListCoversByRelease(ctx, item.ReleaseID); err == nil && len(covers) > 0 {
		out.CoverID = covers[0].ID
		out.CoverRelPath = covers[0].RelPath
		out.DominantRGB = covers[0].DominantRGB
	}
	return out, nil
}

func (s *IntakeService) linkGalleryBestEffort(
	ctx context.Context,
	clean intake.IntakeItem,
	release core.Release,
	artistID string,
	effectiveRes intake.Resolution,
	preview IntakePreviewResult,
	out *IntakeCommitResult,
) {
	// 5a. Repertoire profile.
	if _, err := s.writeGallery.SetReleaseRepertoire(ctx, release.ID, out.Repertoire); err != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("gallery repertoire failed: %v", err))
	}

	// 5b. Work / recording / release_content binding.
	if clean.IsClassical {
		if clean.TargetWorkID != "" {
			res, err := s.writeGallery.LinkReleaseToSpecificWork(ctx, release.ID, clean.TargetWorkID)
			if err != nil {
				out.Warnings = append(out.Warnings, fmt.Sprintf("gallery link classical work failed: %v", err))
			} else {
				out.WorkID = res.Work.ID
				if res.AlreadyLinked {
					out.WorkAction = "already_linked"
				} else {
					out.WorkAction = "linked_specific"
				}
			}
		} else {
			out.WorkAction = "skipped_classical"
			out.Warnings = append(out.Warnings, "classical release created without composition work_id; link via classical seed or target_work_id")
		}
	} else {
		var (
			linked storage.LinkReleaseAlbumWorkResult
			lerr   error
		)
		params := storage.LinkReleaseAlbumWorkParams{
			ReleaseID:        release.ID,
			Title:            release.Title,
			PrimaryArtistID:  artistID,
			FirstReleaseYear: release.ReleaseYear,
			FirstReleaseDate: release.ReleaseDateText,
		}
		targetWorkID := strings.TrimSpace(clean.TargetWorkID)
		if targetWorkID == "" {
			targetWorkID = strings.TrimSpace(preview.ProposedWorkID)
		}
		switch {
		case effectiveRes == intake.ResolutionNewWork:
			linked, lerr = s.writeGallery.CreateAndLinkAlbumWork(ctx, params, clean.ReleaseType)
			if lerr == nil {
				if linked.AlreadyLinked {
					out.WorkAction = "already_linked"
				} else {
					out.WorkAction = "created_new"
				}
			}
		case targetWorkID != "":
			linked, lerr = s.writeGallery.LinkReleaseToSpecificWork(ctx, release.ID, targetWorkID)
			if lerr == nil {
				if linked.AlreadyLinked {
					out.WorkAction = "already_linked"
				} else {
					out.WorkAction = "linked_existing"
				}
				if clean.ReleaseType != "" {
					if err := s.writeGallery.SetWorkReleaseTypeIfEmpty(ctx, linked.Work.ID, clean.ReleaseType); err != nil {
						out.Warnings = append(out.Warnings, fmt.Sprintf("gallery set release_type failed: %v", err))
					}
				}
			}
		default:
			linked, lerr = s.writeGallery.LinkReleaseToAlbumWork(ctx, params)
			if lerr == nil {
				switch {
				case linked.AlreadyLinked:
					out.WorkAction = "already_linked"
				case linked.WorkCreated:
					out.WorkAction = "linked_new"
				default:
					out.WorkAction = "linked_reused"
				}
				if clean.ReleaseType != "" {
					if err := s.writeGallery.SetWorkReleaseTypeIfEmpty(ctx, linked.Work.ID, clean.ReleaseType); err != nil {
						out.Warnings = append(out.Warnings, fmt.Sprintf("gallery set release_type failed: %v", err))
					}
				}
			}
		}
		if lerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("gallery link work failed: %v", lerr))
		} else {
			out.WorkID = linked.Work.ID
			// If linking with an existing unlinked sibling (e.g. a digital edition
			// imported before gallery_works existed), bind it into the same booth.
			if preview.ConflictKind == intake.ConflictExistingWorkMatch && effectiveRes == intake.ResolutionLinkSameWork {
				for _, sib := range preview.MatchedReleases {
					if sib.ReleaseID == "" || sib.ReleaseID == release.ID || sib.WorkID != "" {
						continue
					}
					if _, serr := s.writeGallery.LinkReleaseToSpecificWork(ctx, sib.ReleaseID, linked.Work.ID); serr != nil {
						out.Warnings = append(out.Warnings, fmt.Sprintf("gallery link sibling release %s failed: %v", sib.ReleaseID, serr))
					}
				}
			}
		}
	}

	// 5c. 4-tier quality-first cover fetch & content-addressed cache.
	s.fetchAndStoreCoverBestEffort(ctx, clean, release.ID, out)

	// 5d. Optional B4 enrichment (tracklist_json + credits_json).
	if clean.Enrich && (clean.DiscogsReleaseID > 0 || clean.MBID != "") {
		s.enrichBestEffort(ctx, clean, release.ID, out)
	}

	// 5e. Best-effort FTS5 search index refresh (never fails intake commit).
	if _, err := s.writeGallery.RebuildSearchIndex(ctx); err != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("search index rebuild failed: %v", err))
	}
}

func (s *IntakeService) fetchAndStoreCoverBestEffort(ctx context.Context, clean intake.IntakeItem, releaseID string, out *IntakeCommitResult) {
	coverDir := strings.TrimSpace(s.deps.CoverDir)
	candidates := intake.BuildCoverCandidates(clean)
	if len(candidates) == 0 {
		return
	}
	if coverDir == "" {
		out.Warnings = append(out.Warnings, "cover_dir is not configured; skipping cover storage")
		return
	}

	for _, cand := range candidates {
		var (
			rawBytes []byte
			err      error
		)
		if cand.Inline {
			rawBytes, err = intake.DecodeCoverBase64(clean.CoverDataBase64, lookup.MaxCoverFetchBytes)
			if err != nil {
				out.Warnings = append(out.Warnings, fmt.Sprintf("cover %s decode failed: %v", cand.Source, err))
				continue
			}
		} else {
			res, ferr := s.coverFetcher.Fetch(ctx, cand.URL)
			if ferr != nil {
				out.Warnings = append(out.Warnings, fmt.Sprintf("cover %s fetch failed: %v", cand.Source, ferr))
				continue
			}
			rawBytes = res.Data
		}

		// Image decoding and dominant color extraction happen in app layer to keep
		// internal/adapters independent from internal/branches/gallery.
		meta, merr := gallery.AnalyzeCoverImage(rawBytes)
		if merr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("cover %s analyze failed: %v", cand.Source, merr))
			continue
		}
		relPath, cerr := gallery.CoverCacheRelPath(meta.SHA256, meta.MimeType)
		if cerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("cover %s cache path failed: %v", cand.Source, cerr))
			continue
		}
		if _, werr := writeCoverCacheAtomic(coverDir, relPath, rawBytes, meta.SHA256); werr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("cover %s cache write failed: %v", cand.Source, werr))
			continue
		}
		w, h := meta.Width, meta.Height
		saved, _, uerr := s.writeGallery.UpsertCoverByTargetAndSHA256(ctx, storage.GalleryCoverRow{
			ReleaseID:   releaseID,
			RelPath:     relPath,
			MimeType:    meta.MimeType,
			Width:       &w,
			Height:      &h,
			DominantRGB: meta.DominantRGB,
			SHA256:      meta.SHA256,
		})
		if uerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("cover %s db upsert failed: %v", cand.Source, uerr))
			continue
		}
		out.CoverID = saved.ID
		out.CoverSource = string(cand.Source)
		out.CoverRelPath = relPath
		out.DominantRGB = meta.DominantRGB
		return
	}
}

func (s *IntakeService) lookupOptions(baseURL string) lookup.Options {
	return lookup.Options{
		BaseURL:     baseURL,
		CacheDir:    strings.TrimSpace(s.deps.CacheDir),
		HTTPClient:  s.deps.HTTPClient,
		MinInterval: s.deps.MinInterval,
		Offline:     s.deps.Offline,
		RetryBase:   s.deps.RetryBase,
		Now:         s.deps.Now,
	}
}

func (s *IntakeService) discogsToken() string {
	if tok := strings.TrimSpace(s.deps.DiscogsToken); tok != "" {
		return tok
	}
	return strings.TrimSpace(os.Getenv(envDiscogsToken))
}

func (s *IntakeService) enrichBestEffort(ctx context.Context, clean intake.IntakeItem, releaseID string, out *IntakeCommitResult) {
	var (
		enriched gallery.EnrichedArchive
		got      bool
	)
	if clean.DiscogsReleaseID > 0 {
		client, cerr := lookup.NewDiscogsClient(s.lookupOptions(s.deps.DiscogsBaseURL), s.discogsToken())
		if cerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("enrich discogs init failed: %v", cerr))
		} else if drel, derr := client.GetRelease(ctx, clean.DiscogsReleaseID); derr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("enrich discogs failed: %v", derr))
		} else if enr, eerr := gallery.EnrichFromDiscogsRelease(drel); eerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("enrich discogs normalize failed: %v", eerr))
		} else {
			enriched = enr
			got = true
		}
	}
	if !got && clean.MBID != "" {
		client, cerr := lookup.NewMusicBrainzClient(s.lookupOptions(s.deps.MBBaseURL))
		if cerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("enrich musicbrainz init failed: %v", cerr))
		} else if graph, gerr := client.GetReleaseGraph(ctx, clean.MBID); gerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("enrich musicbrainz failed: %v", gerr))
		} else if enr, eerr := gallery.EnrichFromMusicBrainzGraph(graph); eerr != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("enrich musicbrainz normalize failed: %v", eerr))
		} else {
			enriched = enr
			got = true
		}
	}
	if !got {
		return
	}
	src := enriched.ArchiveSource
	patch := storage.GalleryReleaseArchiveCachePatch{
		ReleaseID:     releaseID,
		ArchiveSource: &src,
	}
	if enriched.TracklistJSON != "" {
		tl := enriched.TracklistJSON
		patch.TracklistJSON = &tl
	}
	if enriched.CreditsJSON != "" {
		cr := enriched.CreditsJSON
		patch.CreditsJSON = &cr
	}
	if _, err := s.writeGallery.UpsertReleaseArchiveCache(ctx, patch); err != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("enrich db upsert failed: %v", err))
		return
	}
	out.EnrichedSource = enriched.ArchiveSource
	out.EnrichedTracks = len(enriched.Tracks)
	out.EnrichedCredits = len(enriched.Credits)
}

// Search performs manual fallback lookup across Discogs (all 3 query modes) and
// MusicBrainz (artist + title mode), returning intake_item/v1-compatible candidates.
func (s *IntakeService) Search(ctx context.Context, q IntakeSearchQuery) (IntakeSearchResult, error) {
	barcode := strings.TrimSpace(q.Barcode)
	catno := strings.TrimSpace(q.CatNo)
	label := strings.TrimSpace(q.Label)
	artist := strings.TrimSpace(q.Artist)
	title := strings.TrimSpace(q.Title)
	if q.Page < 0 {
		return IntakeSearchResult{}, fmt.Errorf("%w: page must be >= 0", core.ErrInvalidInput)
	}

	isBarcode := barcode != "" && catno == "" && label == "" && artist == "" && title == ""
	isCatLabel := catno != "" && label != "" && barcode == "" && artist == "" && title == ""
	isArtistTitle := artist != "" && title != "" && barcode == "" && catno == "" && label == ""
	if !isBarcode && !isCatLabel && !isArtistTitle {
		return IntakeSearchResult{}, fmt.Errorf("%w: supply exactly one of barcode, catno+label, or artist+title", core.ErrInvalidInput)
	}

	res := IntakeSearchResult{
		Candidates: []IntakeSearchCandidate{},
		Page:       max(1, q.Page),
		Warnings:   []string{},
	}

	attempted := 0
	succeeded := 0
	var lastOfflineErr error

	// Discogs supports all 3 search modes.
	attempted++
	dcClient, cerr := lookup.NewDiscogsClient(s.lookupOptions(s.deps.DiscogsBaseURL), s.discogsToken())
	if cerr != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("discogs init failed: %v", cerr))
	} else {
		page, derr := dcClient.SearchReleases(ctx, lookup.DiscogsQuery{
			Barcode: barcode,
			CatNo:   catno,
			Label:   label,
			Artist:  artist,
			Title:   title,
			Page:    q.Page,
		})
		if derr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("discogs search failed: %v", derr))
			if errors.Is(derr, lookup.ErrOfflineOrUnavailable) {
				lastOfflineErr = derr
			}
		} else {
			succeeded++
			res.Page = page.Page
			res.Pages = page.Pages
			for _, c := range page.Candidates {
				candArtist, candTitle := splitDiscogsTitle(c.Title)
				var yr *int
				if y, yerr := strconv.Atoi(strings.TrimSpace(c.Year)); yerr == nil && y >= 1000 && y <= 2100 {
					yr = &y
				}
				lbl := ""
				if len(c.Labels) > 0 {
					lbl = c.Labels[0]
				}
				bc := ""
				if len(c.Barcodes) > 0 {
					bc = c.Barcodes[0]
				}
				fmts := strings.Join(c.Formats, ", ")
				res.Candidates = append(res.Candidates, IntakeSearchCandidate{
					Provider:         lookup.ProviderDiscogs,
					Artist:           candArtist,
					Title:            candTitle,
					ReleaseYear:      yr,
					Label:            lbl,
					CatalogNo:        c.CatNo,
					Barcode:          bc,
					Country:          c.Country,
					Format:           fmts,
					DiscogsReleaseID: c.ID,
					DiscogsMasterID:  c.MasterID,
					DiscogsCoverURL:  c.CoverURL,
				})
			}
		}
	}

	// MusicBrainz fallback for artist + title (ideal for barcodeless indie releases like Lamp).
	if isArtistTitle {
		attempted++
		mbClient, merr := lookup.NewMusicBrainzClient(s.lookupOptions(s.deps.MBBaseURL))
		if merr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("musicbrainz init failed: %v", merr))
		} else {
			cands, _, serr := mbClient.SearchReleaseCandidates(ctx, lookup.Query{
				Artist: artist,
				Album:  title,
			})
			if serr != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("musicbrainz search failed: %v", serr))
				if errors.Is(serr, lookup.ErrOfflineOrUnavailable) {
					lastOfflineErr = serr
				}
			} else {
				succeeded++
				for _, c := range cands {
					var yr *int
					if c.ReleaseYear >= 1000 && c.ReleaseYear <= 2100 {
						y := c.ReleaseYear
						yr = &y
					}
					res.Candidates = append(res.Candidates, IntakeSearchCandidate{
						Provider:    lookup.ProviderMusicBrainz,
						Artist:      c.ArtistName,
						Title:       c.CollectionName,
						ReleaseYear: yr,
						Country:     strings.ToUpper(c.Country),
						MBID:        c.MBID,
					})
				}
			}
		}
	}

	if succeeded == 0 && attempted > 0 && lastOfflineErr != nil {
		return IntakeSearchResult{}, lastOfflineErr
	}
	return res, nil
}

func splitDiscogsTitle(raw string) (artist, title string) {
	if idx := strings.Index(raw, " - "); idx > 0 {
		return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+3:])
	}
	return "", strings.TrimSpace(raw)
}
