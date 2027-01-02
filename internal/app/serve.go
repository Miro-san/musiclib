package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/intakequeue"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/branches/intake"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
	webassets "github.com/Miro-san/musiclib/web"
)

const (
	defaultServeAddr   = "127.0.0.1:8080"
	defaultAppName     = "MusicLib"
	defaultAppVer      = "dev"
	maxIntakeBodyBytes = 15 << 20 // 15 MiB (supports inline base64 fallback cover)
)

// ServeOptions configures the HTTP API handler and optional SPA static asset
// hosting. By default the server is strictly read-only; GalleryWritable opts in
// to the 4 gallery_* lightweight state write endpoints without ever opening
// write access to Core ledger tables; IntakeEnabled independently opts in to
// the physical intake endpoints (/api/v1/intake/*).
type ServeOptions struct {
	StaticFS          fs.FS
	AppVersion        string
	CoverDir          string
	GalleryWritable   bool
	GalleryWriteDB    *sql.DB
	IntakeEnabled     bool
	IntakeWriteDB     *sql.DB
	IntakeDeps        IntakeServiceDeps
	IntakeQueueURL    string
	IntakeQueueToken  string
	IntakeQueueClient *intakequeue.Client
	PostIntakeWorker  *PostIntakeWorker
	CORSOrigins       []string
	Logger            *ServerLogger
	Now               func() time.Time
}

// API DTOs — snake_case JSON, non-nil slices, honest B2 status passthrough.

type apiMetaResponse struct {
	Mode                  string `json:"mode"`
	ReadOnly              bool   `json:"readonly"`
	GalleryWritable       bool   `json:"gallery_writable"`
	IntakeEnabled         bool   `json:"intake_enabled"`
	IntakeQueueConfigured bool   `json:"intake_queue_configured"`
	App                   string `json:"app"`
	Version               string `json:"version"`
	SchemaVersion         int    `json:"schema_version"`
}

type apiErrorEnvelope struct {
	Error CLIError `json:"error"`
}

type apiReleaseArtistDTO struct {
	ArtistID      string          `json:"artist_id"`
	Position      int             `json:"position"`
	Role          core.ArtistRole `json:"role"`
	CreditedName  string          `json:"credited_name"`
	CanonicalName string          `json:"canonical_name,omitempty"`
	DisplayName   string          `json:"display_name,omitempty"`
}

type apiReleaseDTO struct {
	ID              string                `json:"id"`
	Title           string                `json:"title"`
	Label           string                `json:"label"`
	CatalogNumber   string                `json:"catalog_number"`
	Barcode         string                `json:"barcode"`
	ReleaseYear     *int                  `json:"release_year"`
	YearPrecision   core.YearPrecision    `json:"year_precision"`
	ReleaseDateText string                `json:"release_date_text"`
	Country         string                `json:"country"`
	Format          string                `json:"format"`
	Status          core.ReleaseStatus    `json:"status"`
	Notes           string                `json:"notes"`
	ArtistDisplay   string                `json:"artist_display"`
	Artists         []apiReleaseArtistDTO `json:"artists"`
	Version         int                   `json:"version"`
	CreatedAt       string                `json:"created_at"`
	UpdatedAt       string                `json:"updated_at"`
}

type apiAssetStatusDTO struct {
	DigitizationStatus  asset.DigitizationStatus `json:"digitization_status"`
	BackupStatus        asset.BackupStatus       `json:"backup_status"`
	ConsistencyVerified bool                     `json:"consistency_verified"`
	StorageIndependence string                   `json:"storage_independence"`
	LastVerifiedAt      *string                  `json:"last_verified_at"`
	Playable            bool                     `json:"playable"`
	CopyCount           int                      `json:"copy_count"`
	FileSetCount        int                      `json:"file_set_count"`
	DistinctLocations   int                      `json:"distinct_locations"`
	VerifiedLocations   int                      `json:"verified_locations"`
	FileSets            []asset.FileSetSummary   `json:"file_sets"`
}

type apiCopySummaryDTO struct {
	Item           core.CollectionItem `json:"item"`
	Release        apiReleaseDTO       `json:"release"`
	DuplicateCount int                 `json:"duplicate_count"`
	DuplicateIndex int                 `json:"duplicate_index"`
	AssetStatus    apiAssetStatusDTO   `json:"asset_status"`
}

type apiCopyListResponse struct {
	Copies []apiCopySummaryDTO `json:"copies"`
	Total  int                 `json:"total"`
}

type apiRelatedReleaseDTO struct {
	Release     apiReleaseDTO         `json:"release"`
	OwnedCopies []core.CollectionItem `json:"owned_copies"`
}

type apiCopyDetailResponse struct {
	Item            core.CollectionItem    `json:"item"`
	Release         apiReleaseDTO          `json:"release"`
	DuplicateCount  int                    `json:"duplicate_count"`
	DuplicateIndex  int                    `json:"duplicate_index"`
	SiblingCopies   []core.CollectionItem  `json:"sibling_copies"`
	RelatedReleases []apiRelatedReleaseDTO `json:"related_releases"`
	AssetStatus     apiAssetStatusDTO      `json:"asset_status"`
}

func defaultAssetStatusDTO() apiAssetStatusDTO {
	return apiAssetStatusDTO{
		DigitizationStatus:  asset.DigitizationNotRecorded,
		BackupStatus:        asset.BackupNoFiles,
		ConsistencyVerified: false,
		StorageIndependence: asset.StorageIndependenceUnknown,
		LastVerifiedAt:      nil,
		Playable:            false,
		FileSets:            []asset.FileSetSummary{},
	}
}

func toAssetStatusDTO(st asset.ItemAssetStatus, ok bool) apiAssetStatusDTO {
	if !ok {
		return defaultAssetStatusDTO()
	}
	var lastVerified *string
	if strings.TrimSpace(st.LastVerifiedAt) != "" {
		v := st.LastVerifiedAt
		lastVerified = &v
	}
	fileSets := st.FileSets
	if fileSets == nil {
		fileSets = []asset.FileSetSummary{}
	}
	independence := st.StorageIndependence
	if independence == "" {
		independence = asset.StorageIndependenceUnknown
	}
	digStatus := st.DigitizationStatus
	if digStatus == "" {
		digStatus = asset.DigitizationNotRecorded
	}
	backupStatus := st.BackupStatus
	if backupStatus == "" {
		backupStatus = asset.BackupNoFiles
	}
	return apiAssetStatusDTO{
		DigitizationStatus:  digStatus,
		BackupStatus:        backupStatus,
		ConsistencyVerified: st.ConsistencyVerified,
		StorageIndependence: independence,
		LastVerifiedAt:      lastVerified,
		Playable:            st.Playable,
		CopyCount:           st.CopyCount,
		FileSetCount:        st.FileSetCount,
		DistinctLocations:   st.DistinctLocations,
		VerifiedLocations:   st.VerifiedLocations,
		FileSets:            fileSets,
	}
}

func writeHTTPJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func writeHTTPError(w http.ResponseWriter, status int, code, message, hint string) {
	setResponseErrorCode(w, code)
	writeHTTPJSON(w, status, apiErrorEnvelope{
		Error: CLIError{
			Code:    code,
			Message: message,
			Hint:    hint,
		},
	})
}

func writeReadError(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) {
		markResponseClientCanceled(w)
		return
	}
	if storage.IsBusyError(err) {
		w.Header().Set("Retry-After", "1")
		writeHTTPError(w, http.StatusServiceUnavailable, "DATABASE_BUSY",
			err.Error(), "database is busy; please retry shortly")
		return
	}
	writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
}

func listAllActiveItems(ctx context.Context, ledger *LedgerService, f storage.ItemFilter) ([]core.CollectionItem, error) {
	// Issue #27 gate: strictly restrict to active items regardless of caller input.
	f.Status = core.ItemActive
	f.IncludeRevoked = false
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 500
	}
	out := []core.CollectionItem{}
	cursor := ""
	for {
		f.Cursor = cursor
		page, err := ledger.ListItems(ctx, f)
		if err != nil {
			return nil, err
		}
		for _, it := range page.Items {
			if it.Status != core.ItemActive {
				continue
			}
			out = append(out, it)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return out, nil
}

func enrichReleaseDTO(ctx context.Context, ledger *LedgerService, rel core.Release, artistCache map[string]core.Artist) (apiReleaseDTO, error) {
	artists := make([]apiReleaseArtistDTO, 0, len(rel.Artists))
	displayParts := make([]string, 0, len(rel.Artists))
	for _, ra := range rel.Artists {
		dto := apiReleaseArtistDTO{
			ArtistID:     ra.ArtistID,
			Position:     ra.Position,
			Role:         ra.Role,
			CreditedName: ra.CreditedName,
		}
		if a, ok := artistCache[ra.ArtistID]; ok {
			dto.CanonicalName = a.CanonicalName
			dto.DisplayName = a.DisplayName
		} else {
			a, err := ledger.GetArtist(ctx, ra.ArtistID)
			if err != nil && !errors.Is(err, core.ErrNotFound) {
				return apiReleaseDTO{}, err
			}
			if err == nil {
				artistCache[ra.ArtistID] = a
				dto.CanonicalName = a.CanonicalName
				dto.DisplayName = a.DisplayName
			}
		}
		switch {
		case dto.DisplayName != "":
			displayParts = append(displayParts, dto.DisplayName)
		case dto.CreditedName != "":
			displayParts = append(displayParts, dto.CreditedName)
		case dto.CanonicalName != "":
			displayParts = append(displayParts, dto.CanonicalName)
		}
		artists = append(artists, dto)
	}
	return apiReleaseDTO{
		ID:              rel.ID,
		Title:           rel.Title,
		Label:           rel.Label,
		CatalogNumber:   rel.CatalogNumber,
		Barcode:         rel.Barcode,
		ReleaseYear:     rel.ReleaseYear,
		YearPrecision:   rel.YearPrecision,
		ReleaseDateText: rel.ReleaseDateText,
		Country:         rel.Country,
		Format:          rel.Format,
		Status:          rel.Status,
		Notes:           rel.Notes,
		ArtistDisplay:   strings.Join(displayParts, " / "),
		Artists:         artists,
		Version:         rel.Version,
		CreatedAt:       rel.CreatedAt,
		UpdatedAt:       rel.UpdatedAt,
	}, nil
}

func enrichReleaseDTOFromMap(rel core.Release, artistMap map[string]storage.ArtistDisplayRow) apiReleaseDTO {
	artists := make([]apiReleaseArtistDTO, 0, len(rel.Artists))
	displayParts := make([]string, 0, len(rel.Artists))
	for _, ra := range rel.Artists {
		dto := apiReleaseArtistDTO{
			ArtistID:     ra.ArtistID,
			Position:     ra.Position,
			Role:         ra.Role,
			CreditedName: ra.CreditedName,
		}
		if a, ok := artistMap[ra.ArtistID]; ok {
			dto.CanonicalName = a.CanonicalName
			dto.DisplayName = a.DisplayName
		}
		switch {
		case dto.DisplayName != "":
			displayParts = append(displayParts, dto.DisplayName)
		case dto.CreditedName != "":
			displayParts = append(displayParts, dto.CreditedName)
		case dto.CanonicalName != "":
			displayParts = append(displayParts, dto.CanonicalName)
		}
		artists = append(artists, dto)
	}
	return apiReleaseDTO{
		ID:              rel.ID,
		Title:           rel.Title,
		Label:           rel.Label,
		CatalogNumber:   rel.CatalogNumber,
		Barcode:         rel.Barcode,
		ReleaseYear:     rel.ReleaseYear,
		YearPrecision:   rel.YearPrecision,
		ReleaseDateText: rel.ReleaseDateText,
		Country:         rel.Country,
		Format:          rel.Format,
		Status:          rel.Status,
		Notes:           rel.Notes,
		ArtistDisplay:   strings.Join(displayParts, " / "),
		Artists:         artists,
		Version:         rel.Version,
		CreatedAt:       rel.CreatedAt,
		UpdatedAt:       rel.UpdatedAt,
	}
}

func releaseArtistDisplayFromMap(ras []core.ReleaseArtist, artistMap map[string]storage.ArtistDisplayRow) string {
	displayParts := make([]string, 0, len(ras))
	for _, ra := range ras {
		var displayName, canonicalName string
		if a, ok := artistMap[ra.ArtistID]; ok {
			displayName = a.DisplayName
			canonicalName = a.CanonicalName
		}
		switch {
		case displayName != "":
			displayParts = append(displayParts, displayName)
		case ra.CreditedName != "":
			displayParts = append(displayParts, ra.CreditedName)
		case canonicalName != "":
			displayParts = append(displayParts, canonicalName)
		}
	}
	return strings.Join(displayParts, " / ")
}

func computeDuplicateIndex(items []core.CollectionItem) (counts map[string]int, indices map[string]int) {
	counts = make(map[string]int)
	indices = make(map[string]int, len(items))
	for _, it := range items {
		counts[it.ReleaseID]++
		indices[it.ID] = counts[it.ReleaseID]
	}
	return counts, indices
}

// NewReadOnlyAPIHandler builds the read-only HTTP handler exposing /api/v1/*
// and optional static frontend assets. Non-GET/HEAD requests always return 405.
func NewReadOnlyAPIHandler(ledger *LedgerService, assets *AssetService, opts ServeOptions) http.Handler {
	appVer := strings.TrimSpace(opts.AppVersion)
	if appVer == "" {
		appVer = defaultAppVer
	}

	var galleryWriteDB *sql.DB
	if opts.GalleryWritable {
		galleryWriteDB = opts.GalleryWriteDB
		if galleryWriteDB == nil {
			// Single-DB fallback for unit tests that construct the handler with
			// one writable *sql.DB. RunServe always supplies a dedicated writer pool.
			galleryWriteDB = ledger.db
		}
	}
	gallerySvc := NewGalleryServiceWithWriter(ledger.db, galleryWriteDB, ledger, assets)
	if opts.Now != nil {
		gallerySvc.SetClock(opts.Now)
	}
	classicalSvc := NewClassicalService(ledger.db, ledger, assets)
	searchSvc := NewSearchService(storage.NewGalleryStore(ledger.db))
	thumbCache := newThumbCache(defaultThumbCacheBytes)
	allowedCORS := buildAllowedCORSOriginSet(opts.CORSOrigins)

	var intakeSvc *IntakeService
	if opts.IntakeEnabled {
		intakeWriteDB := opts.IntakeWriteDB
		if intakeWriteDB == nil {
			intakeWriteDB = ledger.db
		}
		intakeDeps := opts.IntakeDeps
		if strings.TrimSpace(intakeDeps.CoverDir) == "" {
			intakeDeps.CoverDir = opts.CoverDir
		}
		if intakeDeps.Now == nil {
			intakeDeps.Now = opts.Now
		}
		if opts.PostIntakeWorker != nil && intakeDeps.PostIntakeEnqueuer == nil {
			intakeDeps.PostIntakeEnqueuer = opts.PostIntakeWorker
		}
		intakeSvc = NewIntakeServiceWithWriter(ledger.db, intakeWriteDB, intakeDeps)
	}

	queueURL := strings.TrimSpace(opts.IntakeQueueURL)
	queueToken := strings.TrimSpace(opts.IntakeQueueToken)
	queueConfigured := queueURL != "" && queueToken != ""
	queueClient := opts.IntakeQueueClient
	if queueClient == nil {
		queueClient = intakequeue.NewClient(intakequeue.ClientOptions{})
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/meta", func(w http.ResponseWriter, r *http.Request) {
		schemaVer, err := ledger.SchemaVersion(r.Context())
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, apiMetaResponse{
			Mode:                  "live",
			ReadOnly:              !opts.IntakeEnabled,
			GalleryWritable:       opts.GalleryWritable,
			IntakeEnabled:         opts.IntakeEnabled,
			IntakeQueueConfigured: queueConfigured,
			App:                   defaultAppName,
			Version:               appVer,
			SchemaVersion:         schemaVer,
		})
	})

	mux.HandleFunc("/api/v1/stats", func(w http.ResponseWriter, r *http.Request) {
		stats, err := ledger.Stats(r.Context())
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, stats)
	})

	mux.HandleFunc("/api/v1/copies", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		q := r.URL.Query()
		filter := storage.ItemFilter{
			Query: strings.TrimSpace(q.Get("q")),
		}
		if kindStr := strings.TrimSpace(q.Get("kind")); kindStr != "" {
			k := core.CollectionKind(kindStr)
			if !core.ValidCollectionKind(k) {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", fmt.Sprintf("invalid kind %q", kindStr), "use physical or digital")
				return
			}
			filter.Kind = k
		}
		if rsStr := strings.TrimSpace(q.Get("release_status")); rsStr != "" {
			rs := core.ReleaseStatus(rsStr)
			if !core.ValidReleaseStatus(rs) {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", fmt.Sprintf("invalid release_status %q", rsStr), "use confirmed or pending_confirmation")
				return
			}
			filter.ReleaseStatus = rs
		}

		batch, err := ledger.LoadActiveCollectionBatch(ctx)
		if err != nil {
			writeReadError(w, err)
			return
		}
		items := batch.Items
		if filter.Query != "" || filter.Kind != "" || filter.ReleaseStatus != "" {
			filtered, ferr := listAllActiveItems(ctx, ledger, filter)
			if ferr != nil {
				writeReadError(w, ferr)
				return
			}
			items = filtered
		}
		dupCounts, dupIndices := computeDuplicateIndex(batch.Items)

		statusMap := map[string]asset.ItemAssetStatus{}
		if assets != nil {
			statuses, _, serr := assets.ComputeListStatusesFromBatch(ctx, items, batch.Releases)
			if serr != nil {
				writeReadError(w, serr)
				return
			}
			for _, st := range statuses {
				statusMap[st.ItemID] = st
			}
		}

		releaseCache := make(map[string]apiReleaseDTO, len(batch.Releases))
		copies := make([]apiCopySummaryDTO, 0, len(items))
		for _, it := range items {
			if it.Status != core.ItemActive {
				continue
			}
			relDTO, ok := releaseCache[it.ReleaseID]
			if !ok {
				rel, found := batch.Releases[it.ReleaseID]
				if !found {
					writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
						fmt.Sprintf("release %s referenced by active item missing from batch", it.ReleaseID), "")
					return
				}
				relDTO = enrichReleaseDTOFromMap(rel, batch.Artists)
				releaseCache[it.ReleaseID] = relDTO
			}
			st, hasSt := statusMap[it.ID]
			copies = append(copies, apiCopySummaryDTO{
				Item:           it,
				Release:        relDTO,
				DuplicateCount: dupCounts[it.ReleaseID],
				DuplicateIndex: dupIndices[it.ID],
				AssetStatus:    toAssetStatusDTO(st, hasSt),
			})
		}

		writeHTTPJSON(w, http.StatusOK, apiCopyListResponse{
			Copies: copies,
			Total:  len(copies),
		})
	})

	mux.HandleFunc("/api/v1/copies/", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/copies/"))
		if id == "" || strings.Contains(id, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "copy not found", "")
			return
		}

		detail, err := ledger.GetItem(ctx, id)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "copy not found", "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		// Issue #27 gate: revoked copies must return 404.
		if detail.Item.Status != core.ItemActive {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "copy not found", "")
			return
		}

		artistCache := map[string]core.Artist{}
		relDTO, err := enrichReleaseDTO(ctx, ledger, detail.Release, artistCache)
		if err != nil {
			writeReadError(w, err)
			return
		}

		sameReleaseActive, err := listAllActiveItems(ctx, ledger, storage.ItemFilter{ReleaseID: detail.Item.ReleaseID})
		if err != nil {
			writeReadError(w, err)
			return
		}
		dupCounts, dupIndices := computeDuplicateIndex(sameReleaseActive)
		siblings := make([]core.CollectionItem, 0)
		for _, it := range sameReleaseActive {
			if it.ID != detail.Item.ID && it.Status == core.ItemActive {
				siblings = append(siblings, it)
			}
		}

		// Collect related releases sharing any artist, keeping only those with active copies.
		seenRel := map[string]bool{detail.Release.ID: true}
		var relatedCandidates []core.Release
		for _, ra := range detail.Release.Artists {
			if ra.ArtistID == "" {
				continue
			}
			rels, rerr := ledger.FindReleaseCandidates(ctx, storage.ReleaseFilter{ArtistID: ra.ArtistID})
			if rerr != nil {
				writeReadError(w, rerr)
				return
			}
			for _, rel := range rels {
				if seenRel[rel.ID] {
					continue
				}
				seenRel[rel.ID] = true
				relatedCandidates = append(relatedCandidates, rel)
			}
		}
		sort.Slice(relatedCandidates, func(i, j int) bool {
			if relatedCandidates[i].Title != relatedCandidates[j].Title {
				return relatedCandidates[i].Title < relatedCandidates[j].Title
			}
			return relatedCandidates[i].ID < relatedCandidates[j].ID
		})
		relatedIDs := make([]string, 0, len(relatedCandidates))
		for _, rel := range relatedCandidates {
			relatedIDs = append(relatedIDs, rel.ID)
		}
		ownedByRel, oerr := ledger.FindActiveItemsByReleaseIDs(ctx, relatedIDs)
		if oerr != nil {
			writeReadError(w, oerr)
			return
		}
		related := make([]apiRelatedReleaseDTO, 0)
		for _, rel := range relatedCandidates {
			owned := ownedByRel[rel.ID]
			if len(owned) == 0 {
				continue
			}
			relItemDTO, err := enrichReleaseDTO(ctx, ledger, rel, artistCache)
			if err != nil {
				writeReadError(w, err)
				return
			}
			related = append(related, apiRelatedReleaseDTO{
				Release:     relItemDTO,
				OwnedCopies: owned,
			})
		}

		var st asset.ItemAssetStatus
		hasSt := false
		if assets != nil {
			statuses, _, serr := assets.ComputeStatuses(ctx, detail.Item.ID)
			if serr != nil {
				writeReadError(w, serr)
				return
			}
			if len(statuses) > 0 {
				st = statuses[0]
				hasSt = true
			}
		}

		writeHTTPJSON(w, http.StatusOK, apiCopyDetailResponse{
			Item:            detail.Item,
			Release:         relDTO,
			DuplicateCount:  dupCounts[detail.Item.ReleaseID],
			DuplicateIndex:  dupIndices[detail.Item.ID],
			SiblingCopies:   siblings,
			RelatedReleases: related,
			AssetStatus:     toAssetStatusDTO(st, hasSt),
		})
	})

	// --- Pop Gallery read-only endpoints ---

	mux.HandleFunc("/api/v1/pop/albums", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		opts := PopAlbumsQueryOptions{
			View:   q.Get("view"),
			Decade: q.Get("decade"),
			Sort:   q.Get("sort"),
		}
		if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
			n, err := strconv.Atoi(rawLimit)
			if err != nil || n < 0 {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "limit must be a non-negative integer", "")
				return
			}
			opts.Limit = n
		}
		if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
			n, err := strconv.Atoi(rawOffset)
			if err != nil || n < 0 {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "offset must be a non-negative integer", "")
				return
			}
			opts.Offset = n
		}
		res, err := gallerySvc.ListPopAlbumsWithOptions(r.Context(), opts)
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/pop/albums/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/pop/albums/"))
		if id == "" || strings.Contains(id, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "album not found", "")
			return
		}
		res, err := gallerySvc.GetPopAlbum(r.Context(), id)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "album not found", "")
			return
		}
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/pop/today", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		if opts.Now != nil {
			now = opts.Now()
		}
		res, err := gallerySvc.GetPopToday(r.Context(), now)
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/pop/artists", func(w http.ResponseWriter, r *http.Request) {
		res, err := gallerySvc.ListPopArtists(r.Context())
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/pop/artists/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/pop/artists/"))
		if id == "" || strings.Contains(id, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist not found", "")
			return
		}
		res, err := gallerySvc.GetPopArtist(r.Context(), id)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist not found", "")
			return
		}
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/pop/lyrics", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		releaseID := strings.TrimSpace(q.Get("release_id"))
		if releaseID == "" {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "release_id is required", "")
			return
		}
		disc := 1
		if rawDisc := strings.TrimSpace(q.Get("disc")); rawDisc != "" {
			n, err := strconv.Atoi(rawDisc)
			if err != nil || n < 1 {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "disc must be a positive integer", "")
				return
			}
			disc = n
		}
		rawTrack := strings.TrimSpace(q.Get("track"))
		track, err := strconv.Atoi(rawTrack)
		if err != nil || track < 1 {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "track must be a positive integer", "")
			return
		}
		lang := strings.TrimSpace(q.Get("lang"))
		row, err := gallerySvc.GetTrackLyricsWithTranslations(r.Context(), releaseID, disc, track, lang)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "lyrics not found", "")
			return
		}
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, row)
	})

	mux.HandleFunc("/api/v1/gallery/covers/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/gallery/covers/"))
		if id == "" || strings.Contains(id, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "cover not found", "")
			return
		}
		thumbW, hasW, err := parseOptionalThumbWidth(r)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "w must be one of: 300, 600", "pass ?w=300 or ?w=600")
			return
		}
		coverDir := strings.TrimSpace(opts.CoverDir)
		if coverDir == "" {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "cover directory is not configured", "")
			return
		}
		cov, err := gallerySvc.GetCover(r.Context(), id)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "cover not found", "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		fullPath, code, msg := resolveSafeCoverPath(coverDir, cov.RelPath)
		if code != 0 {
			errCode := "NOT_FOUND"
			if code == http.StatusForbidden {
				errCode = "FORBIDDEN"
			}
			writeHTTPError(w, code, errCode, msg, "")
			return
		}
		if !hasW {
			serveImageFile(w, r, fullPath, cov.MimeType, "public, max-age=86400, immutable", `"`+cov.SHA256+`"`, "cover file not found")
			return
		}
		etag := fmt.Sprintf(`"%s-w%d"`, cov.SHA256, thumbW)
		cacheControl := "public, max-age=86400, immutable"
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", cacheControl)
		w.Header().Set("ETag", etag)
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		cacheKey := "cover:" + cov.SHA256 + ":w" + strconv.Itoa(thumbW)
		entry, err := thumbCache.getOrCompute(r.Context(), cacheKey, func() ([]byte, string, string, error) {
			raw, rerr := readThumbSourceFile(fullPath, gallery.MaxThumbSourceBytes)
			if rerr != nil {
				return nil, "", "", rerr
			}
			out, mime, _, gerr := gallery.GenerateThumbnail(raw, cov.MimeType, thumbW)
			if gerr != nil {
				return nil, "", "", gerr
			}
			return out, mime, etag, nil
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				markResponseClientCanceled(w)
				return
			}
			if errors.Is(err, os.ErrNotExist) {
				writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "cover file not found", "")
				return
			}
			if errors.Is(err, gallery.ErrUnsupportedThumbFormat) || errors.Is(err, gallery.ErrThumbSourceTooLarge) {
				serveImageFile(w, r, fullPath, cov.MimeType, cacheControl, `"`+cov.SHA256+`"`, "cover file not found")
				return
			}
			writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
			return
		}
		writeThumbBytes(w, r, entry.data, entry.contentType, cacheControl, entry.etag)
	})

	mux.HandleFunc("/api/v1/gallery/artists/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/gallery/artists/")
		if !strings.HasSuffix(rest, "/hero") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist asset not found", "")
			return
		}
		artistID := strings.TrimSpace(strings.TrimSuffix(rest, "/hero"))
		if artistID == "" || strings.Contains(artistID, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist asset not found", "")
			return
		}
		thumbW, hasW, err := parseOptionalThumbWidth(r)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "w must be one of: 300, 600", "pass ?w=300 or ?w=600")
			return
		}
		coverDir := strings.TrimSpace(opts.CoverDir)
		if coverDir == "" {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "cover directory is not configured", "")
			return
		}
		prof, err := gallerySvc.GetArtistProfile(r.Context(), artistID)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist hero image not found", "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		if strings.TrimSpace(prof.HeroImageRelPath) == "" {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist hero image not found", "")
			return
		}
		fullPath, code, msg := resolveSafeCoverPath(coverDir, prof.HeroImageRelPath)
		if code != 0 {
			errCode := "NOT_FOUND"
			if code == http.StatusForbidden {
				errCode = "FORBIDDEN"
			}
			writeHTTPError(w, code, errCode, msg, "")
			return
		}
		if !hasW {
			serveImageFile(w, r, fullPath, "", "public, max-age=86400", "", "artist hero image not found")
			return
		}
		info, err := os.Stat(fullPath)
		if err != nil || !info.Mode().IsRegular() {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist hero image not found", "")
			return
		}
		cacheKey := fmt.Sprintf("hero:%s:%d:%d:w%d", prof.HeroImageRelPath, info.Size(), info.ModTime().UnixNano(), thumbW)
		cacheControl := "public, max-age=86400"
		entry, err := thumbCache.getOrCompute(r.Context(), cacheKey, func() ([]byte, string, string, error) {
			raw, rerr := readThumbSourceFile(fullPath, gallery.MaxThumbSourceBytes)
			if rerr != nil {
				return nil, "", "", rerr
			}
			out, mime, _, gerr := gallery.GenerateThumbnail(raw, "", thumbW)
			if gerr != nil {
				return nil, "", "", gerr
			}
			sum := sha256.Sum256(out)
			return out, mime, `"` + hex.EncodeToString(sum[:]) + `"`, nil
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				markResponseClientCanceled(w)
				return
			}
			if errors.Is(err, os.ErrNotExist) {
				writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "artist hero image not found", "")
				return
			}
			if errors.Is(err, gallery.ErrUnsupportedThumbFormat) || errors.Is(err, gallery.ErrThumbSourceTooLarge) {
				serveImageFile(w, r, fullPath, "", cacheControl, "", "artist hero image not found")
				return
			}
			writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", cacheControl)
		w.Header().Set("ETag", entry.etag)
		if etagMatches(r.Header.Get("If-None-Match"), entry.etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		writeThumbBytes(w, r, entry.data, entry.contentType, cacheControl, entry.etag)
	})

	// --- Classical Hall read-only endpoints ---

	mux.HandleFunc("/api/v1/classical/composers", func(w http.ResponseWriter, r *http.Request) {
		res, err := classicalSvc.ListComposers(r.Context())
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/classical/composers/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/classical/composers/")
		if !strings.HasSuffix(rest, "/works") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "classical composer endpoint not found", "")
			return
		}
		artistID := strings.TrimSpace(strings.TrimSuffix(rest, "/works"))
		if artistID == "" || strings.Contains(artistID, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "composer not found", "")
			return
		}
		res, err := classicalSvc.GetComposerWorks(r.Context(), artistID)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "composer not found", "")
			return
		}
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/classical/works", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		filter := ClassicalWorksFilter{
			Era:        q.Get("era"),
			WorkForm:   q.Get("form"),
			ComposerID: q.Get("composer_id"),
		}
		if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
			n, err := strconv.Atoi(rawLimit)
			if err != nil || n < 0 {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "limit must be a non-negative integer", "")
				return
			}
			filter.Limit = n
		}
		if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
			n, err := strconv.Atoi(rawOffset)
			if err != nil || n < 0 {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "offset must be a non-negative integer", "")
				return
			}
			filter.Offset = n
		}
		res, err := classicalSvc.ListWorks(r.Context(), filter)
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/classical/works/", func(w http.ResponseWriter, r *http.Request) {
		workID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/classical/works/"))
		if workID == "" || strings.Contains(workID, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "classical work not found", "")
			return
		}
		res, err := classicalSvc.GetWorkDetail(r.Context(), workID)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "classical work not found", "")
			return
		}
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/classical/performers", func(w http.ResponseWriter, r *http.Request) {
		res, err := classicalSvc.ListPerformers(r.Context())
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/classical/performers/", func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/classical/performers/"))
		if key == "" || strings.Contains(key, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "classical performer not found", "")
			return
		}
		res, err := classicalSvc.GetPerformerDetail(r.Context(), key)
		if errors.Is(err, core.ErrNotFound) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "classical performer not found", "")
			return
		}
		if errors.Is(err, core.ErrInvalidInput) {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/classical/search-index", func(w http.ResponseWriter, r *http.Request) {
		res, err := classicalSvc.GetSearchIndex(r.Context())
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/classical/uncatalogued", func(w http.ResponseWriter, r *http.Request) {
		res, err := classicalSvc.ListUncatalogued(r.Context())
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		limit := defaultSearchLimit
		if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
			parsed, err := strconv.Atoi(rawLimit)
			if err != nil || parsed < 1 {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "limit must be a positive integer", "pass ?limit=1..50")
				return
			}
			limit = parsed
		}
		res, err := searchSvc.Search(r.Context(), q, limit)
		if err != nil {
			writeReadError(w, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, res)
	})

	// --- Opt-in lightweight gallery_* write endpoints (--gallery-state only) ---

	mux.HandleFunc("/api/v1/pop/views", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST", "")
			return
		}
		var body struct {
			WorkID string `json:"work_id"`
		}
		if err := decodeJSONBody(r, &body); err != nil {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		act, err := gallerySvc.RecordWorkView(r.Context(), body.WorkID)
		writeGalleryWriteResult(w, http.StatusOK, act, err)
	})

	mux.HandleFunc("/api/v1/pop/wishlist", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			w.Header().Set("Allow", "PUT")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use PUT", "")
			return
		}
		var req UpsertWishlistRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		row, err := gallerySvc.UpsertWishlistItem(r.Context(), req)
		writeGalleryWriteResult(w, http.StatusOK, row, err)
	})

	mux.HandleFunc("/api/v1/pop/wishlist/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.Header().Set("Allow", "DELETE")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use DELETE", "")
			return
		}
		id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/pop/wishlist/"))
		if id == "" || strings.Contains(id, "/") {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "wishlist item not found", "")
			return
		}
		if err := gallerySvc.DeleteWishlistItem(r.Context(), id); err != nil {
			writeGalleryWriteResult(w, http.StatusOK, nil, err)
			return
		}
		writeHTTPJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
	})

	mux.HandleFunc("/api/v1/pop/celebrations", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST", "")
			return
		}
		var body struct {
			ArtistID string `json:"artist_id"`
			Badge    string `json:"badge"`
		}
		if err := decodeJSONBody(r, &body); err != nil {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		res, err := gallerySvc.RecordArtistCelebration(r.Context(), body.ArtistID, body.Badge)
		writeGalleryWriteResult(w, http.StatusOK, res, err)
	})

	// --- Opt-in physical intake endpoints (--enable-intake only) ---

	mux.HandleFunc("/api/v1/intake/preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST", "")
			return
		}
		raw, status, code, msg := readBodyWithLimit(r, maxIntakeBodyBytes)
		if status != 0 {
			writeHTTPError(w, status, code, msg, "")
			return
		}
		items, isBatch, err := intake.ParseIntakeItems(raw)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if !isBatch {
			res, err := intakeSvc.Preview(r.Context(), items[0])
			writeIntakeResult(w, http.StatusOK, res, err)
			return
		}
		type batchPreviewItem struct {
			Index   int                  `json:"index"`
			Status  string               `json:"status"`
			Preview *IntakePreviewResult `json:"preview,omitempty"`
			Error   *CLIError            `json:"error,omitempty"`
		}
		out := make([]batchPreviewItem, 0, len(items))
		for i, it := range items {
			res, err := intakeSvc.Preview(r.Context(), it)
			if err != nil {
				_, errCode := intakeHTTPErrorStatus(err)
				out = append(out, batchPreviewItem{
					Index:  i,
					Status: "error",
					Error:  &CLIError{Code: errCode, Message: err.Error()},
				})
				continue
			}
			cp := res
			out = append(out, batchPreviewItem{
				Index:   i,
				Status:  string(res.Status),
				Preview: &cp,
			})
		}
		writeHTTPJSON(w, http.StatusOK, map[string]any{
			"items": out,
			"total": len(out),
		})
	})

	mux.HandleFunc("/api/v1/intake/commit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST", "")
			return
		}
		raw, status, code, msg := readBodyWithLimit(r, maxIntakeBodyBytes)
		if status != 0 {
			writeHTTPError(w, status, code, msg, "")
			return
		}
		items, isBatch, err := intake.ParseIntakeItems(raw)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
			return
		}
		if !isBatch {
			res, err := intakeSvc.Commit(r.Context(), items[0])
			writeIntakeResult(w, http.StatusOK, res, err)
			return
		}
		type batchCommitItem struct {
			Index   int                  `json:"index"`
			Status  string               `json:"status"`
			Result  *IntakeCommitResult  `json:"result,omitempty"`
			Preview *IntakePreviewResult `json:"preview,omitempty"`
			Error   *CLIError            `json:"error,omitempty"`
		}
		out := make([]batchCommitItem, 0, len(items))
		committed, replayed, blocked, failed := 0, 0, 0, 0
		for i, it := range items {
			res, err := intakeSvc.Commit(r.Context(), it)
			if err != nil {
				var blk *IntakeBlockedError
				if errors.As(err, &blk) {
					blocked++
					pv := blk.Preview
					out = append(out, batchCommitItem{
						Index:   i,
						Status:  "blocked",
						Preview: &pv,
						Error:   &CLIError{Code: blk.Code, Message: blk.Message},
					})
					continue
				}
				failed++
				_, errCode := intakeHTTPErrorStatus(err)
				out = append(out, batchCommitItem{
					Index:  i,
					Status: "error",
					Error:  &CLIError{Code: errCode, Message: err.Error()},
				})
				continue
			}
			cp := res
			st := "committed"
			if res.Replayed {
				st = "replayed"
				replayed++
			} else {
				committed++
			}
			out = append(out, batchCommitItem{
				Index:  i,
				Status: st,
				Result: &cp,
			})
		}
		writeHTTPJSON(w, http.StatusOK, map[string]any{
			"items":     out,
			"total":     len(out),
			"committed": committed,
			"replayed":  replayed,
			"blocked":   blocked,
			"failed":    failed,
		})
	})

	mux.HandleFunc("/api/v1/intake/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET", "")
			return
		}
		q := r.URL.Query()
		page := 0
		if rawPage := strings.TrimSpace(q.Get("page")); rawPage != "" {
			n, err := strconv.Atoi(rawPage)
			if err != nil || n < 0 {
				writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "page must be a non-negative integer", "")
				return
			}
			page = n
		}
		res, err := intakeSvc.Search(r.Context(), IntakeSearchQuery{
			Barcode: q.Get("barcode"),
			CatNo:   q.Get("catno"),
			Label:   q.Get("label"),
			Artist:  q.Get("artist"),
			Title:   q.Get("title"),
			Page:    page,
		})
		writeIntakeResult(w, http.StatusOK, res, err)
	})

	mux.HandleFunc("/api/v1/intake/pull-preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST", "")
			return
		}
		if !queueConfigured {
			writeHTTPError(w, http.StatusBadRequest, "QUEUE_NOT_CONFIGURED",
				"云端待入库队列未配置",
				"请配置 --queue-url/MUSICLIB_INTAKE_QUEUE_URL 与 --queue-token/MUSICLIB_INTAKE_QUEUE_TOKEN")
			return
		}
		pending, err := queueClient.FetchPending(r.Context(), queueURL, queueToken)
		if err != nil {
			writeQueueHTTPError(w, err)
			return
		}
		pv := previewPendingRawItems(r.Context(), intakeSvc, pending.Items)
		writeHTTPJSON(w, http.StatusOK, pv)
	})

	mux.HandleFunc("/api/v1/intake/pull-commit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST", "")
			return
		}
		if !queueConfigured {
			writeHTTPError(w, http.StatusBadRequest, "QUEUE_NOT_CONFIGURED",
				"云端待入库队列未配置",
				"请配置 --queue-url/MUSICLIB_INTAKE_QUEUE_URL 与 --queue-token/MUSICLIB_INTAKE_QUEUE_TOKEN")
			return
		}
		pending, err := queueClient.FetchPending(r.Context(), queueURL, queueToken)
		if err != nil {
			writeQueueHTTPError(w, err)
			return
		}
		cr := commitPendingRawItems(r.Context(), intakeSvc, pending.Items, false)
		resp := struct {
			Total      int                     `json:"total"`
			Committed  int                     `json:"committed"`
			Replayed   int                     `json:"replayed"`
			Blocked    int                     `json:"blocked"`
			Failed     int                     `json:"failed"`
			Acked      int                     `json:"acked"`
			AckWarning string                  `json:"ack_warning,omitempty"`
			Results    []IntakeBatchCommitItem `json:"results"`
		}{
			Total:     cr.Total,
			Committed: cr.Committed,
			Replayed:  cr.Replayed,
			Blocked:   cr.Blocked,
			Failed:    cr.Failed,
			Results:   cr.Results,
		}
		if len(cr.AckableKeys) > 0 {
			ackStart := time.Now()
			ackRes, aerr := queueClient.Ack(r.Context(), queueURL, queueToken, cr.AckableKeys)
			if aerr != nil {
				resp.AckWarning = fmt.Sprintf("云端队列 ack 失败（本地账本已提交，不会回滚；下次拉取将幂等重放后再 ack）: %v", aerr)
				opts.Logger.LogBackgroundEvent("warn", "intake_pull_ack", "", "", "QUEUE_ACK_FAILED", aerr.Error(), time.Since(ackStart))
			} else {
				resp.Acked = ackRes.Acked
			}
		}
		writeHTTPJSON(w, http.StatusOK, resp)
	})

	// Unknown /api/* routes always return JSON 404 (never SPA index.html).
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "endpoint not found", "")
	})

	var fileServer http.Handler
	if opts.StaticFS != nil {
		fileServer = http.FileServer(http.FS(opts.StaticFS))
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if opts.StaticFS == nil {
			writeHTTPError(w, http.StatusNotFound, "STATIC_NOT_EMBEDDED",
				"web frontend static assets are not bundled in this build",
				"pass --static-dir web/dist, use Vite dev server, or rebuild with -tags embedweb")
			return
		}
		clean := path.Clean("/" + r.URL.Path)
		rel := strings.TrimPrefix(clean, "/")
		if rel == "" {
			serveSPAIndex(w, r, opts.StaticFS)
			return
		}
		if info, err := fs.Stat(opts.StaticFS, rel); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		// Client-side SPA routes have no file extension in the final segment.
		if path.Ext(path.Base(clean)) == "" {
			serveSPAIndex(w, r, opts.StaticFS)
			return
		}
		http.NotFound(w, r)
	})

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isIntakeRoute(r.URL.Path) {
			if !opts.IntakeEnabled {
				writeHTTPError(w, http.StatusForbidden, "FORBIDDEN",
					"physical intake API is disabled",
					"start server with --enable-intake")
				return
			}
			matchedOrigin, corsAllowed := matchAllowedCORSOrigin(r.Header.Get("Origin"), allowedCORS)
			if r.Method == http.MethodOptions {
				if corsAllowed {
					writeIntakeCORSHeaders(w, matchedOrigin)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if errMsg := checkSameOriginWrite(r, nil); errMsg != "" {
					writeHTTPError(w, http.StatusForbidden, "FORBIDDEN", errMsg, "send write requests from the same origin or an allowed --cors-origin")
					return
				}
				mux.ServeHTTP(w, r)
				return
			}
			if corsAllowed {
				writeIntakeCORSHeaders(w, matchedOrigin)
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				if errMsg := checkSameOriginWrite(r, allowedCORS); errMsg != "" {
					writeHTTPError(w, http.StatusForbidden, "FORBIDDEN", errMsg, "send write requests from the same origin")
					return
				}
			}
			mux.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !opts.GalleryWritable || !isGalleryWriteRoute(r.Method, r.URL.Path) {
				w.Header().Set("Allow", "GET, HEAD")
				writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED",
					fmt.Sprintf("method %s is not allowed; server is read-only", r.Method),
					"use GET or HEAD")
				return
			}
			if errMsg := checkSameOriginWrite(r, nil); errMsg != "" {
				writeHTTPError(w, http.StatusForbidden, "FORBIDDEN", errMsg, "send write requests from the same origin")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
	return opts.Logger.Wrap(inner)
}

func parseSingleCORSOrigin(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("empty origin in --cors-origin")
	}
	if strings.Contains(s, "*") {
		return "", fmt.Errorf("wildcard '*' is not allowed in --cors-origin: %q", s)
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("invalid origin %q: %w", s, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("invalid origin scheme in %q (only http:// and https:// allowed)", s)
	}
	if u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return "", fmt.Errorf("invalid origin host in %q", s)
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("origin %q must not contain path, query, or fragment", s)
	}
	return scheme + "://" + strings.ToLower(u.Host), nil
}

func parseCORSOrigins(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, ",")
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		canonical, err := parseSingleCORSOrigin(p)
		if err != nil {
			return nil, err
		}
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		out = append(out, canonical)
	}
	return out, nil
}

func buildAllowedCORSOriginSet(origins []string) map[string]bool {
	if len(origins) == 0 {
		return nil
	}
	set := make(map[string]bool, len(origins))
	for _, o := range origins {
		if canonical, err := parseSingleCORSOrigin(o); err == nil {
			set[canonical] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func matchAllowedCORSOrigin(originHeader string, allowed map[string]bool) (string, bool) {
	if len(allowed) == 0 {
		return "", false
	}
	trimmed := strings.TrimSpace(originHeader)
	if trimmed == "" || strings.EqualFold(trimmed, "null") || strings.Contains(trimmed, "*") {
		return "", false
	}
	canonical, err := parseSingleCORSOrigin(trimmed)
	if err != nil || !allowed[canonical] {
		return "", false
	}
	return canonical, true
}

func writeIntakeCORSHeaders(w http.ResponseWriter, origin string) {
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackListenAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	return isLoopbackHost(host)
}

// checkSameOriginWrite guards browser-originated write requests against CSRF
// using Fetch Metadata (Sec-Fetch-Site) and Origin headers. Non-browser clients
// (CLI, curl, unit tests) that omit both headers are permitted. When allowedCORS
// is non-empty (intake routes only), an exact Origin match bypasses the check.
func checkSameOriginWrite(r *http.Request, allowedCORS map[string]bool) string {
	if len(allowedCORS) > 0 {
		if _, ok := matchAllowedCORSOrigin(r.Header.Get("Origin"), allowedCORS); ok {
			return ""
		}
	}
	if sfs := strings.TrimSpace(strings.ToLower(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		switch sfs {
		case "same-origin", "same-site", "none":
		default:
			return fmt.Sprintf("cross-site write request rejected (Sec-Fetch-Site=%s)", sfs)
		}
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if strings.EqualFold(origin, "null") {
			return "write request with null Origin rejected"
		}
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" {
			return "write request with invalid Origin rejected"
		}
		if !strings.EqualFold(u.Host, r.Host) {
			reqHost := r.Host
			if h, _, splitErr := net.SplitHostPort(r.Host); splitErr == nil {
				reqHost = h
			}
			// Allow local dev proxies (e.g. Vite on localhost -> Go on 127.0.0.1)
			// only when both Origin and target Host are loopback.
			if !isLoopbackHost(u.Hostname()) || !isLoopbackHost(reqHost) {
				return fmt.Sprintf("cross-origin write request rejected (Origin=%s)", u.Host)
			}
		}
	}
	return ""
}

func serveImageFile(w http.ResponseWriter, r *http.Request, fullPath, mimeType, cacheControl, etag, notFoundMsg string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	f, err := os.Open(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", notFoundMsg, "")
			return
		}
		writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", notFoundMsg, "")
		return
	}
	if strings.TrimSpace(mimeType) != "" {
		w.Header().Set("Content-Type", mimeType)
	}
	http.ServeContent(w, r, filepath.Base(fullPath), info.ModTime(), f)
}

func parseOptionalThumbWidth(r *http.Request) (width int, hasW bool, err error) {
	if !r.URL.Query().Has("w") {
		return 0, false, nil
	}
	w, err := gallery.ParseThumbWidth(strings.TrimSpace(r.URL.Query().Get("w")))
	if err != nil {
		return 0, true, err
	}
	return w, true, nil
}

func readThumbSourceFile(fullPath string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(fullPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	if info.Size() > maxBytes {
		return nil, gallery.ErrThumbSourceTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, gallery.ErrThumbSourceTooLarge
	}
	return data, nil
}

func writeThumbBytes(w http.ResponseWriter, r *http.Request, data []byte, contentType, cacheControl, etag string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func isIntakeRoute(urlPath string) bool {
	return urlPath == "/api/v1/intake/preview" ||
		urlPath == "/api/v1/intake/commit" ||
		urlPath == "/api/v1/intake/search" ||
		urlPath == "/api/v1/intake/pull-preview" ||
		urlPath == "/api/v1/intake/pull-commit"
}

func writeQueueHTTPError(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) {
		markResponseClientCanceled(w)
		return
	}
	switch {
	case errors.Is(err, intakequeue.ErrInvalidConfig):
		writeHTTPError(w, http.StatusBadRequest, "INVALID_QUEUE_CONFIG", err.Error(), "检查 --queue-url（须为 https://）与 --queue-token")
	case errors.Is(err, intakequeue.ErrUnauthorized):
		writeHTTPError(w, http.StatusBadGateway, "QUEUE_AUTH_FAILED", err.Error(), "检查 --queue-token / MUSICLIB_INTAKE_QUEUE_TOKEN")
	case errors.Is(err, intakequeue.ErrUnavailable):
		writeHTTPError(w, http.StatusServiceUnavailable, "QUEUE_UNAVAILABLE", err.Error(), "稍后重试或检查云端队列服务")
	case errors.Is(err, intakequeue.ErrResponseTooLarge):
		writeHTTPError(w, http.StatusBadGateway, "QUEUE_RESPONSE_TOO_LARGE", err.Error(), "云端队列响应超过 15 MiB 上限")
	default:
		writeHTTPError(w, http.StatusBadGateway, "QUEUE_BAD_RESPONSE", err.Error(), "确认 --queue-url 指向正确的队列服务")
	}
}

func readBodyWithLimit(r *http.Request, maxBytes int64) (data []byte, errStatus int, errCode, errMsg string) {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return nil, http.StatusBadRequest, "INVALID_INPUT", fmt.Sprintf("read request body: %v", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE",
			fmt.Sprintf("request body exceeds maximum allowed size (%d bytes)", maxBytes)
	}
	return data, 0, "", ""
}

func intakeHTTPErrorStatus(err error) (int, string) {
	switch {
	case errors.Is(err, intake.ErrInvalidIntakeInput), errors.Is(err, core.ErrInvalidInput):
		return http.StatusBadRequest, "INVALID_INPUT"
	case errors.Is(err, core.ErrNotFound):
		return http.StatusNotFound, "NOT_FOUND"
	case errors.Is(err, storage.ErrIdempotencyConflict):
		return http.StatusConflict, "IDEMPOTENCY_CONFLICT"
	case errors.Is(err, core.ErrAdditionalCopyRequired):
		return http.StatusConflict, "ADDITIONAL_COPY_REQUIRED"
	case errors.Is(err, core.ErrConflict):
		return http.StatusConflict, "CONFLICT"
	case errors.Is(err, lookup.ErrOfflineOrUnavailable):
		return http.StatusServiceUnavailable, "LOOKUP_UNAVAILABLE"
	case storage.IsBusyError(err):
		return http.StatusServiceUnavailable, "DATABASE_BUSY"
	default:
		return http.StatusInternalServerError, "INTERNAL_ERROR"
	}
}

func writeIntakeResult(w http.ResponseWriter, okStatus int, payload any, err error) {
	if err == nil {
		writeHTTPJSON(w, okStatus, payload)
		return
	}
	if errors.Is(err, context.Canceled) {
		markResponseClientCanceled(w)
		return
	}
	var blk *IntakeBlockedError
	if errors.As(err, &blk) {
		setResponseErrorCode(w, blk.Code)
		writeHTTPJSON(w, http.StatusConflict, map[string]any{
			"error": CLIError{
				Code:    blk.Code,
				Message: blk.Message,
			},
			"preview": blk.Preview,
		})
		return
	}
	status, code := intakeHTTPErrorStatus(err)
	hint := ""
	if status == http.StatusServiceUnavailable && code == "DATABASE_BUSY" {
		w.Header().Set("Retry-After", "1")
		hint = "database is busy; please retry shortly"
	}
	writeHTTPError(w, status, code, err.Error(), hint)
}

func isGalleryWriteRoute(method, urlPath string) bool {
	switch method {
	case http.MethodPost:
		return urlPath == "/api/v1/pop/views" || urlPath == "/api/v1/pop/celebrations"
	case http.MethodPut:
		return urlPath == "/api/v1/pop/wishlist"
	case http.MethodDelete:
		if !strings.HasPrefix(urlPath, "/api/v1/pop/wishlist/") {
			return false
		}
		id := strings.TrimSpace(strings.TrimPrefix(urlPath, "/api/v1/pop/wishlist/"))
		return id != "" && !strings.Contains(id, "/")
	default:
		return false
	}
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeGalleryWriteResult(w http.ResponseWriter, okStatus int, payload any, err error) {
	if err == nil {
		writeHTTPJSON(w, okStatus, payload)
		return
	}
	if errors.Is(err, context.Canceled) {
		markResponseClientCanceled(w)
		return
	}
	switch {
	case errors.Is(err, core.ErrInvalidInput), errors.Is(err, gallery.ErrInvalidGalleryInput):
		writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error(), "")
	case errors.Is(err, core.ErrNotFound):
		writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), "")
	case errors.Is(err, core.ErrConflict):
		writeHTTPError(w, http.StatusConflict, "CONFLICT", err.Error(), "")
	case storage.IsBusyError(err):
		w.Header().Set("Retry-After", "1")
		writeHTTPError(w, http.StatusServiceUnavailable, "DATABASE_BUSY",
			err.Error(), "database is busy; please retry shortly")
	default:
		writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
	}
}

// resolveSafeCoverPath ensures relPath stays strictly inside coverDir both
// lexically and after resolving symlinks on both root and target.
func resolveSafeCoverPath(coverDir, relPath string) (resolved string, errStatus int, errMsg string) {
	if strings.ContainsRune(relPath, 0) {
		return "", http.StatusForbidden, "invalid cover path"
	}
	cleanedRel := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	if cleanedRel == "" || strings.HasPrefix(cleanedRel, "/") || filepath.IsAbs(relPath) {
		return "", http.StatusForbidden, "invalid cover path"
	}
	for _, seg := range strings.Split(cleanedRel, "/") {
		if seg == ".." {
			return "", http.StatusForbidden, "cover path traversal forbidden"
		}
	}
	relClean := filepath.Clean(filepath.FromSlash(cleanedRel))
	if relClean == "." || relClean == ".." || strings.HasPrefix(relClean, ".."+string(filepath.Separator)) || filepath.IsAbs(relClean) {
		return "", http.StatusForbidden, "cover path traversal forbidden"
	}

	realRoot, err := filepath.EvalSymlinks(coverDir)
	if err != nil {
		return "", http.StatusNotFound, "cover directory unavailable"
	}
	realRoot = filepath.Clean(realRoot)

	candidate := filepath.Join(realRoot, relClean)
	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", http.StatusNotFound, "cover file not found"
		}
		return "", http.StatusForbidden, "cover path cannot be resolved safely"
	}
	realTarget = filepath.Clean(realTarget)

	relCheck, err := filepath.Rel(realRoot, realTarget)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", http.StatusForbidden, "cover path escapes cover directory"
	}
	info, err := os.Lstat(realTarget)
	if err != nil || !info.Mode().IsRegular() {
		return "", http.StatusNotFound, "cover file not found"
	}
	return realTarget, 0, ""
}

func etagMatches(header, etag string) bool {
	h := strings.TrimSpace(header)
	if h == "" {
		return false
	}
	target := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(h, ",") {
		p := strings.TrimSpace(part)
		if p == "*" {
			return true
		}
		if strings.TrimPrefix(p, "W/") == target {
			return true
		}
	}
	return false
}

func serveSPAIndex(w http.ResponseWriter, r *http.Request, staticFS fs.FS) {
	data, err := fs.ReadFile(staticFS, "index.html")
	if err != nil {
		writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "index.html not found in static directory", "")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

// RunServe implements `musiclib serve [--data-dir <dir>] [--db <ledger.db>] [--addr 127.0.0.1:8080] [--static-dir <dir>] [--cover-dir <dir>] [--log-file <path|off>] [--gallery-state] [--enable-intake] [--cors-origin <origins>] [--queue-url <url>] [--queue-token <tok>] [--discogs-token <tok>] [--cache-dir <dir>] [--offline]`.
func RunServe(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fsFlags := newFlagSet("serve", stderr)
	var dataDir, dbPath, addr, staticDir, coverDir, logFile, corsOrigin, queueURL, queueToken, discogsToken, cacheDir string
	var galleryState, enableIntake, offline bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path (defaults to <data-dir>/ledger.db)")
	fsFlags.StringVar(&addr, "addr", defaultServeAddr, "HTTP listen address (default 127.0.0.1:8080)")
	fsFlags.StringVar(&staticDir, "static-dir", "", "optional directory containing built web/dist assets")
	fsFlags.StringVar(&coverDir, "cover-dir", "", "optional directory containing cached gallery cover images (defaults to <data-dir>/covers if present)")
	fsFlags.StringVar(&logFile, "log-file", "", "optional rotating JSONL error/slow-request log path (default <data-dir>/logs/server.log; use 'off' to disable)")
	fsFlags.BoolVar(&galleryState, "gallery-state", false, "enable the 4 lightweight gallery_* state write endpoints (Core ledger stays read-only)")
	fsFlags.BoolVar(&enableIntake, "enable-intake", false, "enable physical intake endpoints (/api/v1/intake/*); Core writes go through LedgerService")
	fsFlags.StringVar(&corsOrigin, "cors-origin", "", "optional comma-separated exact http(s) Origin allowlist for /api/v1/intake/* (default disabled; '*' forbidden)")
	fsFlags.StringVar(&queueURL, "queue-url", "", "optional cloud intake queue base URL (defaults to MUSICLIB_INTAKE_QUEUE_URL)")
	fsFlags.StringVar(&queueToken, "queue-token", "", "optional cloud intake queue X-Scout-Token (defaults to MUSICLIB_INTAKE_QUEUE_TOKEN)")
	fsFlags.StringVar(&discogsToken, "discogs-token", "", "optional Discogs personal token for intake search/enrich (defaults to MUSICLIB_DISCOGS_TOKEN)")
	fsFlags.StringVar(&cacheDir, "cache-dir", "", "optional B4 lookup cache directory override")
	fsFlags.BoolVar(&offline, "offline", false, "skip external network calls during intake cover fetch/search/enrich")
	const serveUsage = "用法: musiclib serve [--data-dir <dir>] [--db <ledger.db>] [--addr 127.0.0.1:8080] [--static-dir <dir>] [--cover-dir <dir>] [--log-file <path|off>] [--gallery-state] [--enable-intake] [--cors-origin <origins>] [--queue-url <url>] [--queue-token <tok>] [--discogs-token <tok>] [--cache-dir <dir>] [--offline]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, false, "USAGE_ERROR", err.Error(), serveUsage, ExitUsage)
	}
	parsedCORS, err := parseCORSOrigins(corsOrigin)
	if err != nil {
		return writeCLIError(stderr, false, "USAGE_ERROR", err.Error(), serveUsage, ExitUsage)
	}
	resolvedDB, layout, hasDataDir, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, false, "INVALID_INPUT", err.Error(), serveUsage, ExitUsage)
	}
	dbPath = resolvedDB
	if dbPath == "" {
		return writeCLIError(stderr, false, "USAGE_ERROR", "--db or --data-dir is required", serveUsage, ExitUsage)
	}
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = defaultServeAddr
	}
	resolvedCover, coverFromDataDir, _, _, err := resolveCoverDir(coverDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, false, "INVALID_INPUT", err.Error(), serveUsage, ExitUsage)
	}
	if resolvedCover != "" {
		info, serr := os.Stat(resolvedCover)
		if serr != nil || !info.IsDir() {
			if !coverFromDataDir {
				return writeCLIError(stderr, false, "INVALID_INPUT",
					fmt.Sprintf("--cover-dir %q does not exist or is not a directory", resolvedCover),
					"请传入正确的封面缓存目录", ExitUsage)
			}
			// Implicit <data-dir>/covers does not block read-only startup before covers are created.
			resolvedCover = ""
		}
	}
	coverDir = resolvedCover

	resolvedCacheDir, err := resolveLookupCacheDir(cacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, false, "INVALID_INPUT", err.Error(), serveUsage, ExitUsage)
	}

	var logWriter *RotatingFileWriter
	var serverLogger *ServerLogger
	resolvedLogPath := resolveServerLogFile(logFile, layout, hasDataDir)
	if resolvedLogPath != "" {
		lw, lerr := NewRotatingFileWriter(resolvedLogPath, defaultServerLogMaxBytes, defaultServerLogMaxBackups)
		if lerr != nil {
			return writeCLIError(stderr, false, "LOG_FILE_ERROR", lerr.Error(),
				"确认日志目录可写，或使用 --log-file off 显式关闭日志文件写入", ExitRuntime)
		}
		logWriter = lw
		defer logWriter.Close()
		serverLogger = NewServerLogger(logWriter, defaultSlowRequestThreshold)
	}

	var staticFS fs.FS
	staticSource := "disabled"
	if trimmed := strings.TrimSpace(staticDir); trimmed != "" {
		info, err := os.Stat(trimmed)
		if err != nil || !info.IsDir() {
			return writeCLIError(stderr, false, "INVALID_INPUT",
				fmt.Sprintf("--static-dir %q does not exist or is not a directory", trimmed),
				"请先构建前端或传入正确的静态资源目录", ExitUsage)
		}
		staticFS = os.DirFS(trimmed)
		staticSource = trimmed
	} else if embedded := webassets.Dist(); embedded != nil {
		staticFS = embedded
		staticSource = "embedded"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Read side always opens a strictly read-only pool so Core tables are
	// read-only at the DB connection layer and long write locks never block reads.
	readDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, false, err)
	}
	defer readDB.Close()

	// Share a single MaxOpenConns(1) writer pool when either --gallery-state or
	// --enable-intake is enabled to prevent in-process SQLITE_BUSY, while keeping
	// the two capabilities strictly gated independently.
	var writeDB *sql.DB
	if galleryState || enableIntake {
		writeDB, err = storage.OpenGalleryWriter(ctx, dbPath)
		if err != nil {
			return mapLedgerError(stderr, false, err)
		}
		defer writeDB.Close()
	}

	ledger := NewLedgerService(readDB)
	assets := NewAssetService(readDB)
	schemaVer, err := ledger.SchemaVersion(ctx)
	if err != nil {
		return mapLedgerError(stderr, false, err)
	}

	var galleryWriteDB, intakeWriteDB *sql.DB
	if galleryState {
		galleryWriteDB = writeDB
	}
	var postIntakeWorker *PostIntakeWorker
	if enableIntake {
		intakeWriteDB = writeDB
		postIntakeWorker = NewPostIntakeWorker(readDB, writeDB, PostIntakeWorkerOptions{
			Offline:      offline,
			DiscogsToken: strings.TrimSpace(discogsToken),
			CacheDir:     resolvedCacheDir,
			Logger:       serverLogger,
		})
		postIntakeWorker.Start(ctx)
		// Registered AFTER writeDB.Close() and readDB.Close() so LIFO defer stops
		// the background worker before closing SQLite pools.
		defer postIntakeWorker.Stop()
	}

	qCfg := resolveIntakeQueueConfig(queueURL, queueToken)

	srv := &http.Server{
		Addr: addr,
		Handler: NewReadOnlyAPIHandler(ledger, assets, ServeOptions{
			StaticFS:         staticFS,
			AppVersion:       defaultAppVer,
			CoverDir:         coverDir,
			GalleryWritable:  galleryState,
			GalleryWriteDB:   galleryWriteDB,
			IntakeEnabled:    enableIntake,
			IntakeWriteDB:    intakeWriteDB,
			IntakeQueueURL:   qCfg.URL,
			IntakeQueueToken: qCfg.Token,
			PostIntakeWorker: postIntakeWorker,
			CORSOrigins:      parsedCORS,
			IntakeDeps: IntakeServiceDeps{
				CoverDir:     coverDir,
				Offline:      offline,
				DiscogsToken: strings.TrimSpace(discogsToken),
				CacheDir:     resolvedCacheDir,
			},
			Logger: serverLogger,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	if (galleryState || enableIntake) && !isLoopbackListenAddr(addr) {
		fmt.Fprintf(stderr, "警告: 当前写接口已开启且监听在非回环地址 %s（无鉴权），请仅在受信任的局域网内使用\n", addr)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	modeLabel := "只读"
	switch {
	case galleryState && enableIntake:
		modeLabel = "Gallery轻量写+实体入库"
	case enableIntake:
		modeLabel = "实体入库写"
	case galleryState:
		modeLabel = "Core只读+Gallery轻量写"
	}
	fmt.Fprintf(stdout, "MusicLib %s服务已启动: http://%s （db=%s，schema_version=%d，static=%s）\n",
		modeLabel, addr, dbPath, schemaVer, staticSource)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return writeCLIError(stderr, false, "RUNTIME_ERROR", err.Error(), "", ExitRuntime)
		}
		return ExitOK
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		if postIntakeWorker != nil {
			postIntakeWorker.Stop()
		}
		return ExitOK
	}
}
