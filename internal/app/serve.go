package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
	webassets "github.com/Miro-san/musiclib/web"
)

const (
	defaultServeAddr = "127.0.0.1:8080"
	defaultAppName   = "MusicLib"
	defaultAppVer    = "dev"
)

// ServeOptions configures the read-only HTTP API handler and optional SPA
// static asset hosting.
type ServeOptions struct {
	StaticFS   fs.FS
	AppVersion string
}

// API DTOs — snake_case JSON, non-nil slices, honest B2 status passthrough.

type apiMetaResponse struct {
	Mode          string `json:"mode"`
	ReadOnly      bool   `json:"readonly"`
	App           string `json:"app"`
	Version       string `json:"version"`
	SchemaVersion int    `json:"schema_version"`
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
	writeHTTPJSON(w, status, apiErrorEnvelope{
		Error: CLIError{
			Code:    code,
			Message: message,
			Hint:    hint,
		},
	})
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

func enrichReleaseDTO(ctx context.Context, ledger *LedgerService, rel core.Release, artistCache map[string]core.Artist) apiReleaseDTO {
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
		} else if a, err := ledger.GetArtist(ctx, ra.ArtistID); err == nil {
			artistCache[ra.ArtistID] = a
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

	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/meta", func(w http.ResponseWriter, r *http.Request) {
		schemaVer, err := ledger.SchemaVersion(r.Context())
		if err != nil {
			writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
			return
		}
		writeHTTPJSON(w, http.StatusOK, apiMetaResponse{
			Mode:          "live",
			ReadOnly:      true,
			App:           defaultAppName,
			Version:       appVer,
			SchemaVersion: schemaVer,
		})
	})

	mux.HandleFunc("/api/v1/stats", func(w http.ResponseWriter, r *http.Request) {
		stats, err := ledger.Stats(r.Context())
		if err != nil {
			writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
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

		items, err := listAllActiveItems(ctx, ledger, filter)
		if err != nil {
			writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
			return
		}

		// Compute duplicate counts across all active items in the ledger so
		// filtered queries still report true active duplicate counts.
		dupItems := items
		if filter.Query != "" || filter.Kind != "" || filter.ReleaseStatus != "" {
			allActive, aerr := listAllActiveItems(ctx, ledger, storage.ItemFilter{})
			if aerr != nil {
				writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", aerr.Error(), "")
				return
			}
			dupItems = allActive
		}
		dupCounts, dupIndices := computeDuplicateIndex(dupItems)

		statusMap := map[string]asset.ItemAssetStatus{}
		if assets != nil {
			statuses, _, serr := assets.ComputeStatuses(ctx, "")
			if serr != nil {
				writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", serr.Error(), "")
				return
			}
			for _, st := range statuses {
				statusMap[st.ItemID] = st
			}
		}

		releaseCache := map[string]apiReleaseDTO{}
		artistCache := map[string]core.Artist{}
		copies := make([]apiCopySummaryDTO, 0, len(items))
		for _, it := range items {
			if it.Status != core.ItemActive {
				continue
			}
			relDTO, ok := releaseCache[it.ReleaseID]
			if !ok {
				rel, rerr := ledger.GetRelease(ctx, it.ReleaseID)
				if rerr != nil {
					writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", rerr.Error(), "")
					return
				}
				relDTO = enrichReleaseDTO(ctx, ledger, rel, artistCache)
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
			writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
			return
		}
		// Issue #27 gate: revoked copies must return 404.
		if detail.Item.Status != core.ItemActive {
			writeHTTPError(w, http.StatusNotFound, "NOT_FOUND", "copy not found", "")
			return
		}

		artistCache := map[string]core.Artist{}
		relDTO := enrichReleaseDTO(ctx, ledger, detail.Release, artistCache)

		sameReleaseActive, err := listAllActiveItems(ctx, ledger, storage.ItemFilter{ReleaseID: detail.Item.ReleaseID})
		if err != nil {
			writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), "")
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
				writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", rerr.Error(), "")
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
		related := make([]apiRelatedReleaseDTO, 0)
		for _, rel := range relatedCandidates {
			owned, oerr := listAllActiveItems(ctx, ledger, storage.ItemFilter{ReleaseID: rel.ID})
			if oerr != nil {
				writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", oerr.Error(), "")
				return
			}
			if len(owned) == 0 {
				continue
			}
			related = append(related, apiRelatedReleaseDTO{
				Release:     enrichReleaseDTO(ctx, ledger, rel, artistCache),
				OwnedCopies: owned,
			})
		}

		var st asset.ItemAssetStatus
		hasSt := false
		if assets != nil {
			statuses, _, serr := assets.ComputeStatuses(ctx, detail.Item.ID)
			if serr != nil {
				writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", serr.Error(), "")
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

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeHTTPError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED",
				fmt.Sprintf("method %s is not allowed; server is read-only", r.Method),
				"use GET or HEAD")
			return
		}
		mux.ServeHTTP(w, r)
	})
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

// RunServe implements `musiclib serve --db <ledger.db> [--addr 127.0.0.1:8080] [--static-dir <dir>]`.
func RunServe(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fsFlags := newFlagSet("serve", stderr)
	var dbPath, addr, staticDir string
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path (opened read-only)")
	fsFlags.StringVar(&addr, "addr", defaultServeAddr, "HTTP listen address (default 127.0.0.1:8080)")
	fsFlags.StringVar(&staticDir, "static-dir", "", "optional directory containing built web/dist assets")
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, false, "USAGE_ERROR", err.Error(),
			"用法: musiclib serve --db <ledger.db> [--addr 127.0.0.1:8080] [--static-dir <dir>]", ExitUsage)
	}
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return writeCLIError(stderr, false, "USAGE_ERROR", "--db is required",
			"用法: musiclib serve --db <ledger.db> [--addr 127.0.0.1:8080] [--static-dir <dir>]", ExitUsage)
	}
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = defaultServeAddr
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

	db, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, false, err)
	}
	defer db.Close()

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)
	schemaVer, err := ledger.SchemaVersion(ctx)
	if err != nil {
		return mapLedgerError(stderr, false, err)
	}

	srv := &http.Server{
		Addr: addr,
		Handler: NewReadOnlyAPIHandler(ledger, assets, ServeOptions{
			StaticFS:   staticFS,
			AppVersion: defaultAppVer,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	fmt.Fprintf(stdout, "MusicLib 只读服务已启动: http://%s （db=%s，schema_version=%d，static=%s）\n",
		addr, dbPath, schemaVer, staticSource)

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
		return ExitOK
	}
}
