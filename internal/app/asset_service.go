package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// AssetService implements MusicLib branch B2 orchestration over storage.AssetStore
// and LedgerService. It never creates or modifies core collection_items.
type AssetService struct {
	ledger *LedgerService
	store  *storage.AssetStore
}

// NewAssetService constructs an AssetService over an open schema >= v4 database.
func NewAssetService(db *sql.DB) *AssetService {
	return &AssetService{
		ledger: NewLedgerService(db),
		store:  storage.NewAssetStore(db),
	}
}

type AddLocationRequest struct {
	IdempotencyKey string             `json:"-"`
	RootID         string             `json:"root_id"`
	Name           string             `json:"name"`
	Kind           asset.LocationKind `json:"kind"`
	MountHint      string             `json:"mount_hint,omitempty"`
	Notes          string             `json:"notes,omitempty"`
}

func (s *AssetService) AddLocation(ctx context.Context, req AddLocationRequest) (storage.WriteResult[storage.AssetStorageLocationRow], error) {
	rootID, name, err := asset.ValidateStorageLocation(req.RootID, req.Name, req.Kind)
	if err != nil {
		return storage.WriteResult[storage.AssetStorageLocationRow]{}, fmt.Errorf("%w: %v", core.ErrInvalidInput, err)
	}
	req.RootID = rootID
	req.Name = name
	req.MountHint = strings.TrimSpace(req.MountHint)
	req.Notes = strings.TrimSpace(req.Notes)
	idem, err := makeIdempotency("asset.location.add", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[storage.AssetStorageLocationRow]{}, err
	}
	id, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.AssetStorageLocationRow]{}, err
	}
	return s.store.CreateStorageLocation(ctx, idem, storage.AssetStorageLocationRow{
		ID:        id,
		RootID:    req.RootID,
		Name:      req.Name,
		Kind:      string(req.Kind),
		MountHint: req.MountHint,
		Notes:     req.Notes,
	})
}

func (s *AssetService) EnsureLocation(ctx context.Context, rootID, name string, kind asset.LocationKind, idemKey string) (storage.AssetStorageLocationRow, error) {
	if loc, err := s.store.GetStorageLocationByRootID(ctx, rootID); err == nil {
		return loc, nil
	}
	res, err := s.AddLocation(ctx, AddLocationRequest{
		IdempotencyKey: idemKey,
		RootID:         rootID,
		Name:           name,
		Kind:           kind,
	})
	if err != nil {
		// In case of race/conflict, try fetching again once.
		if loc, gerr := s.store.GetStorageLocationByRootID(ctx, rootID); gerr == nil {
			return loc, nil
		}
		return storage.AssetStorageLocationRow{}, err
	}
	return res.Value, nil
}

func (s *AssetService) ListLocations(ctx context.Context) ([]storage.AssetStorageLocationRow, error) {
	return s.store.ListStorageLocations(ctx)
}

func (s *AssetService) GetLocationByRootID(ctx context.Context, rootID string) (storage.AssetStorageLocationRow, error) {
	return s.store.GetStorageLocationByRootID(ctx, strings.TrimSpace(rootID))
}

type RegisterCopyRequest struct {
	IdempotencyKey   string             `json:"-"`
	CollectionItemID string             `json:"collection_item_id"`
	Provenance       asset.Provenance   `json:"provenance"`
	FormatSummary    string             `json:"format_summary,omitempty"`
	AlbumFingerprint string             `json:"album_fingerprint,omitempty"`
	CoverRelPath     string             `json:"cover_rel_path,omitempty"`
	SourceNotes      string             `json:"source_notes,omitempty"`
	RootID           string             `json:"root_id"`
	RelDir           string             `json:"rel_dir"`
	Role             asset.FileSetRole  `json:"role"`
	ManifestSHA256   string             `json:"manifest_sha256,omitempty"`
	VerifyStatus     asset.VerifyStatus `json:"verify_status"`
	VerifyDetail     string             `json:"verify_detail,omitempty"`
	PhysicalIdentity string             `json:"physical_identity,omitempty"`
	Files            []asset.AssetFile  `json:"files"`
	VerifyLogDetail  map[string]any     `json:"verify_log_detail,omitempty"`
}

func (s *AssetService) RegisterCopy(ctx context.Context, req RegisterCopyRequest) (storage.WriteResult[storage.RegisterCopyResult], error) {
	itemID, err := asset.ValidateDigitalCopy(req.CollectionItemID, req.Provenance)
	if err != nil {
		return storage.WriteResult[storage.RegisterCopyResult]{}, fmt.Errorf("%w: %v", core.ErrInvalidInput, err)
	}
	if req.Role == "" {
		req.Role = asset.RolePrimary
	}
	if req.VerifyStatus == "" {
		req.VerifyStatus = asset.VerifyUnverified
	}
	relDir, err := asset.ValidateFileSet(req.RelDir, req.Role, req.VerifyStatus)
	if err != nil {
		return storage.WriteResult[storage.RegisterCopyResult]{}, fmt.Errorf("%w: %v", core.ErrInvalidInput, err)
	}
	req.CollectionItemID = itemID
	req.RelDir = relDir
	req.RootID = strings.TrimSpace(req.RootID)
	loc, err := s.store.GetStorageLocationByRootID(ctx, req.RootID)
	if err != nil {
		return storage.WriteResult[storage.RegisterCopyResult]{}, err
	}

	fileRows := make([]storage.AssetFileRow, 0, len(req.Files))
	for _, f := range req.Files {
		clean, ferr := asset.ValidateAssetFile(f)
		if ferr != nil {
			return storage.WriteResult[storage.RegisterCopyResult]{}, fmt.Errorf("%w: %v", core.ErrInvalidInput, ferr)
		}
		fid, ferr := core.NewUUIDv4()
		if ferr != nil {
			return storage.WriteResult[storage.RegisterCopyResult]{}, ferr
		}
		fileRows = append(fileRows, storage.AssetFileRow{
			ID:            fid,
			RelPath:       clean.RelPath,
			FileRole:      string(clean.FileRole),
			SizeBytes:     clean.SizeBytes,
			SHA256:        clean.SHA256,
			PCMSHA256:     clean.PCMSHA256,
			StreamInfoMD5: clean.StreamInfoMD5,
			DiscNumber:    clean.DiscNumber,
			TrackNumber:   clean.TrackNumber,
			TrackTitle:    clean.TrackTitle,
		})
	}

	idem, err := makeIdempotency("asset.copy.register", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[storage.RegisterCopyResult]{}, err
	}
	copyID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.RegisterCopyResult]{}, err
	}
	setID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.RegisterCopyResult]{}, err
	}

	var initLog *storage.AssetVerifyLogRow
	if req.VerifyStatus != asset.VerifyUnverified {
		lid, err := core.NewUUIDv4()
		if err != nil {
			return storage.WriteResult[storage.RegisterCopyResult]{}, err
		}
		detailMap := req.VerifyLogDetail
		if detailMap == nil {
			detailMap = map[string]any{"source": "register"}
		}
		dj, _ := json.Marshal(detailMap)
		result := "passed"
		failed := 0
		if req.VerifyStatus == asset.VerifyFailed {
			result = "failed"
			failed = 1
		}
		initLog = &storage.AssetVerifyLogRow{
			ID:           lid,
			Result:       result,
			CheckedFiles: len(fileRows),
			FailedFiles:  failed,
			DetailJSON:   string(dj),
		}
	}

	return s.store.RegisterDigitalCopy(ctx, idem,
		storage.AssetDigitalCopyRow{
			ID:               copyID,
			CollectionItemID: req.CollectionItemID,
			Provenance:       string(req.Provenance),
			FormatSummary:    req.FormatSummary,
			AlbumFingerprint: req.AlbumFingerprint,
			CoverRelPath:     req.CoverRelPath,
			SourceNotes:      req.SourceNotes,
		},
		storage.AssetFileSetRow{
			ID:                setID,
			StorageLocationID: loc.ID,
			RelDir:            req.RelDir,
			Role:              string(req.Role),
			ManifestSHA256:    req.ManifestSHA256,
			VerifyStatus:      string(req.VerifyStatus),
			VerifyDetail:      req.VerifyDetail,
			PhysicalIdentity:  req.PhysicalIdentity,
		},
		fileRows,
		initLog,
	)
}

type RegisterBackupRequest struct {
	IdempotencyKey   string             `json:"-"`
	DigitalCopyID    string             `json:"digital_copy_id"`
	RootID           string             `json:"root_id"`
	RelDir           string             `json:"rel_dir"`
	VerifyStatus     asset.VerifyStatus `json:"verify_status"`
	VerifyDetail     string             `json:"verify_detail,omitempty"`
	PhysicalIdentity string             `json:"physical_identity,omitempty"`
	Files            []asset.AssetFile  `json:"files"`
	VerifyLogDetail  map[string]any     `json:"verify_log_detail,omitempty"`
}

func (s *AssetService) RegisterBackup(ctx context.Context, req RegisterBackupRequest) (storage.WriteResult[storage.AssetFileSetRow], error) {
	req.DigitalCopyID = strings.TrimSpace(req.DigitalCopyID)
	req.RootID = strings.TrimSpace(req.RootID)
	if req.DigitalCopyID == "" {
		return storage.WriteResult[storage.AssetFileSetRow]{}, fmt.Errorf("%w: digital_copy_id is required", core.ErrInvalidInput)
	}
	relDir, err := asset.ValidateFileSet(req.RelDir, asset.RoleBackup, req.VerifyStatus)
	if err != nil {
		return storage.WriteResult[storage.AssetFileSetRow]{}, fmt.Errorf("%w: %v", core.ErrInvalidInput, err)
	}
	req.RelDir = relDir
	loc, err := s.store.GetStorageLocationByRootID(ctx, req.RootID)
	if err != nil {
		return storage.WriteResult[storage.AssetFileSetRow]{}, err
	}
	fileRows := make([]storage.AssetFileRow, 0, len(req.Files))
	for _, f := range req.Files {
		clean, ferr := asset.ValidateAssetFile(f)
		if ferr != nil {
			return storage.WriteResult[storage.AssetFileSetRow]{}, fmt.Errorf("%w: %v", core.ErrInvalidInput, ferr)
		}
		fid, ferr := core.NewUUIDv4()
		if ferr != nil {
			return storage.WriteResult[storage.AssetFileSetRow]{}, ferr
		}
		fileRows = append(fileRows, storage.AssetFileRow{
			ID:            fid,
			RelPath:       clean.RelPath,
			FileRole:      string(clean.FileRole),
			SizeBytes:     clean.SizeBytes,
			SHA256:        clean.SHA256,
			PCMSHA256:     clean.PCMSHA256,
			StreamInfoMD5: clean.StreamInfoMD5,
			DiscNumber:    clean.DiscNumber,
			TrackNumber:   clean.TrackNumber,
			TrackTitle:    clean.TrackTitle,
		})
	}
	idem, err := makeIdempotency("asset.backup.register", req.IdempotencyKey, req)
	if err != nil {
		return storage.WriteResult[storage.AssetFileSetRow]{}, err
	}
	setID, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.AssetFileSetRow]{}, err
	}
	lid, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.AssetFileSetRow]{}, err
	}
	detailMap := req.VerifyLogDetail
	if detailMap == nil {
		detailMap = map[string]any{"source": "backup_register"}
	}
	dj, _ := json.Marshal(detailMap)
	result := "passed"
	failed := 0
	if req.VerifyStatus == asset.VerifyFailed {
		result = "failed"
		failed = 1
	}
	return s.store.RegisterBackupFileSet(ctx, idem,
		storage.AssetFileSetRow{
			ID:                setID,
			DigitalCopyID:     req.DigitalCopyID,
			StorageLocationID: loc.ID,
			RelDir:            req.RelDir,
			Role:              string(asset.RoleBackup),
			VerifyStatus:      string(req.VerifyStatus),
			VerifyDetail:      req.VerifyDetail,
			PhysicalIdentity:  req.PhysicalIdentity,
		},
		fileRows,
		&storage.AssetVerifyLogRow{
			ID:           lid,
			Result:       result,
			CheckedFiles: len(fileRows),
			FailedFiles:  failed,
			DetailJSON:   string(dj),
		},
	)
}

func (s *AssetService) GetFileSet(ctx context.Context, id string) (storage.AssetFileSetRow, error) {
	return s.store.GetFileSet(ctx, strings.TrimSpace(id))
}

func (s *AssetService) ListFilesByFileSet(ctx context.Context, id string) ([]storage.AssetFileRow, error) {
	return s.store.ListFilesByFileSet(ctx, strings.TrimSpace(id))
}

func (s *AssetService) ListPrimaryFilesByCopy(ctx context.Context, copyID string) (storage.AssetFileSetRow, []storage.AssetFileRow, error) {
	return s.store.ListPrimaryFilesByCopy(ctx, strings.TrimSpace(copyID))
}

func (s *AssetService) RecordVerifyResult(ctx context.Context, idemKey, fileSetID string, passed bool, checked, failed int, detail map[string]any, summary string) (storage.WriteResult[storage.AssetVerifyLogRow], error) {
	fileSetID = strings.TrimSpace(fileSetID)
	if fileSetID == "" {
		return storage.WriteResult[storage.AssetVerifyLogRow]{}, fmt.Errorf("%w: file_set_id is required", core.ErrInvalidInput)
	}
	result := "passed"
	status := string(asset.VerifyVerified)
	if !passed {
		result = "failed"
		status = string(asset.VerifyFailed)
	}
	if detail == nil {
		detail = map[string]any{}
	}
	dj, _ := json.Marshal(detail)
	idem, err := makeIdempotency("asset.verify", idemKey, map[string]any{
		"file_set_id":   fileSetID,
		"result":        result,
		"checked_files": checked,
		"failed_files":  failed,
		"detail":        detail,
	})
	if err != nil {
		return storage.WriteResult[storage.AssetVerifyLogRow]{}, err
	}
	lid, err := core.NewUUIDv4()
	if err != nil {
		return storage.WriteResult[storage.AssetVerifyLogRow]{}, err
	}
	return s.store.RecordVerifyResult(ctx, idem, storage.AssetVerifyLogRow{
		ID:           lid,
		FileSetID:    fileSetID,
		Result:       result,
		CheckedFiles: checked,
		FailedFiles:  failed,
		DetailJSON:   string(dj),
	}, status, summary)
}

// ComputeListStatusesFromBatch derives R-01 statuses for the supplied active
// collection items using pre-loaded releases and a narrow B2 aggregate batch
// (4 SELECTs max), avoiding duplicate item/release reads and avoiding loading
// every asset_files path/hash row.
func (s *AssetService) ComputeListStatusesFromBatch(
	ctx context.Context,
	items []core.CollectionItem,
	releases map[string]core.Release,
) ([]asset.ItemAssetStatus, asset.LibraryAssetSummary, error) {
	batch, err := s.store.LoadListStatusBatch(ctx)
	if err != nil {
		return nil, asset.LibraryAssetSummary{}, err
	}

	locs := make(map[string]asset.StorageLocation, len(batch.Locations))
	for _, l := range batch.Locations {
		locs[l.ID] = asset.StorageLocation{
			ID:     l.ID,
			RootID: l.RootID,
			Name:   l.Name,
			Kind:   asset.LocationKind(l.Kind),
		}
	}

	copiesByItem := make(map[string][]asset.DigitalCopy, len(batch.Copies))
	copyIDToItem := make(map[string]string, len(batch.Copies))
	for _, c := range batch.Copies {
		copiesByItem[c.CollectionItemID] = append(copiesByItem[c.CollectionItemID], asset.DigitalCopy{
			ID:               c.ID,
			CollectionItemID: c.CollectionItemID,
		})
		copyIDToItem[c.ID] = c.CollectionItemID
	}

	setsByItem := make(map[string][]asset.FileSetAggregate, len(batch.Copies))
	for _, fs := range batch.FileSets {
		itemID := copyIDToItem[fs.DigitalCopyID]
		if itemID == "" {
			continue
		}
		setsByItem[itemID] = append(setsByItem[itemID], asset.FileSetAggregate{
			FileSet: asset.FileSet{
				ID:                fs.ID,
				DigitalCopyID:     fs.DigitalCopyID,
				StorageLocationID: fs.StorageLocationID,
				RelDir:            fs.RelDir,
				Role:              asset.FileSetRole(fs.Role),
				VerifyStatus:      asset.VerifyStatus(fs.VerifyStatus),
				LastVerifiedAt:    fs.LastVerifiedAt,
				PhysicalIdentity:  fs.PhysicalIdentity,
			},
			AudioFiles: fs.AudioFiles,
			TotalFiles: fs.TotalFiles,
			TotalBytes: fs.TotalBytes,
		})
	}

	var matchedBackups map[string]map[string]bool
	if len(batch.MatchedPairs) > 0 {
		matchedBackups = make(map[string]map[string]bool)
		for _, pair := range batch.MatchedPairs {
			if matchedBackups[pair.PrimaryFileSetID] == nil {
				matchedBackups[pair.PrimaryFileSetID] = make(map[string]bool)
			}
			matchedBackups[pair.PrimaryFileSetID][pair.BackupFileSetID] = true
		}
	}

	statuses := make([]asset.ItemAssetStatus, 0, len(items))
	for _, it := range items {
		rel := releases[it.ReleaseID]
		var artistNames []string
		for _, a := range rel.Artists {
			if a.CreditedName != "" {
				artistNames = append(artistNames, a.CreditedName)
			}
		}
		artistDisplay := strings.Join(artistNames, " / ")
		st := asset.DeriveItemStatusFromAggregates(
			it,
			rel.Title,
			artistDisplay,
			copiesByItem[it.ID],
			setsByItem[it.ID],
			matchedBackups,
			locs,
		)
		statuses = append(statuses, st)
	}
	return statuses, asset.SummarizeLibraryStatus(statuses), nil
}

// ComputeStatuses loads active ledger items plus asset_* rows and derives
// R-01 statuses purely via internal/branches/asset. When filterItemID is set,
// queries are pushed down to SQL so only that item is loaded.
func (s *AssetService) ComputeStatuses(ctx context.Context, filterItemID string) ([]asset.ItemAssetStatus, asset.LibraryAssetSummary, error) {
	filterItemID = strings.TrimSpace(filterItemID)
	if filterItemID == "" {
		batch, err := s.ledger.LoadActiveCollectionBatch(ctx)
		if err != nil {
			return nil, asset.LibraryAssetSummary{}, err
		}
		return s.ComputeListStatusesFromBatch(ctx, batch.Items, batch.Releases)
	}

	detail, gerr := s.ledger.GetItem(ctx, filterItemID)
	if errors.Is(gerr, core.ErrNotFound) {
		return []asset.ItemAssetStatus{}, asset.LibraryAssetSummary{}, nil
	}
	if gerr != nil {
		return nil, asset.LibraryAssetSummary{}, gerr
	}
	if detail.Item.Status != core.ItemActive {
		return []asset.ItemAssetStatus{}, asset.LibraryAssetSummary{}, nil
	}
	snap, err := s.store.LoadSnapshotForItem(ctx, filterItemID)
	if err != nil {
		return nil, asset.LibraryAssetSummary{}, err
	}

	locs := make(map[string]asset.StorageLocation, len(snap.Locations))
	for _, l := range snap.Locations {
		locs[l.ID] = asset.StorageLocation{
			ID:        l.ID,
			RootID:    l.RootID,
			Name:      l.Name,
			Kind:      asset.LocationKind(l.Kind),
			MountHint: l.MountHint,
			Notes:     l.Notes,
			CreatedAt: l.CreatedAt,
			UpdatedAt: l.UpdatedAt,
		}
	}
	copiesByItem := map[string][]asset.DigitalCopy{}
	copyIDToItem := map[string]string{}
	for _, c := range snap.Copies {
		dc := asset.DigitalCopy{
			ID:               c.ID,
			CollectionItemID: c.CollectionItemID,
			Provenance:       asset.Provenance(c.Provenance),
			FormatSummary:    c.FormatSummary,
			AlbumFingerprint: c.AlbumFingerprint,
			CoverRelPath:     c.CoverRelPath,
			SourceNotes:      c.SourceNotes,
			CreatedAt:        c.CreatedAt,
			UpdatedAt:        c.UpdatedAt,
		}
		copiesByItem[c.CollectionItemID] = append(copiesByItem[c.CollectionItemID], dc)
		copyIDToItem[c.ID] = c.CollectionItemID
	}
	setsByItem := map[string][]asset.FileSet{}
	for _, fs := range snap.FileSets {
		itemID := copyIDToItem[fs.DigitalCopyID]
		if itemID == "" {
			continue
		}
		setsByItem[itemID] = append(setsByItem[itemID], asset.FileSet{
			ID:                fs.ID,
			DigitalCopyID:     fs.DigitalCopyID,
			StorageLocationID: fs.StorageLocationID,
			RelDir:            fs.RelDir,
			Role:              asset.FileSetRole(fs.Role),
			ManifestSHA256:    fs.ManifestSHA256,
			VerifyStatus:      asset.VerifyStatus(fs.VerifyStatus),
			LastVerifiedAt:    fs.LastVerifiedAt,
			VerifyDetail:      fs.VerifyDetail,
			PhysicalIdentity:  fs.PhysicalIdentity,
			CreatedAt:         fs.CreatedAt,
			UpdatedAt:         fs.UpdatedAt,
		})
	}
	filesBySet := map[string][]asset.AssetFile{}
	for _, f := range snap.Files {
		filesBySet[f.FileSetID] = append(filesBySet[f.FileSetID], asset.AssetFile{
			ID:            f.ID,
			FileSetID:     f.FileSetID,
			RelPath:       f.RelPath,
			FileRole:      asset.FileRole(f.FileRole),
			SizeBytes:     f.SizeBytes,
			SHA256:        f.SHA256,
			PCMSHA256:     f.PCMSHA256,
			StreamInfoMD5: f.StreamInfoMD5,
			DiscNumber:    f.DiscNumber,
			TrackNumber:   f.TrackNumber,
			TrackTitle:    f.TrackTitle,
			CreatedAt:     f.CreatedAt,
		})
	}

	var artistNames []string
	for _, a := range detail.Release.Artists {
		if a.CreditedName != "" {
			artistNames = append(artistNames, a.CreditedName)
		}
	}
	st := asset.DeriveItemStatus(
		detail.Item,
		detail.Release.Title,
		strings.Join(artistNames, " / "),
		copiesByItem[detail.Item.ID],
		setsByItem[detail.Item.ID],
		filesBySet,
		locs,
	)
	statuses := []asset.ItemAssetStatus{st}
	return statuses, asset.SummarizeLibraryStatus(statuses), nil
}

func classifyAssetFileRole(relPath string) asset.FileRole {
	clean := path.Clean(filepath.ToSlash(relPath))
	base := strings.ToLower(path.Base(clean))
	if base == "tidy-manifest.json" {
		return asset.FileRoleManifest
	}
	if strings.HasPrefix(strings.ToLower(clean), "booklet/") {
		return asset.FileRoleBooklet
	}
	ext := strings.ToLower(path.Ext(base))
	if doctorAudioExts[ext] {
		return asset.FileRoleAudio
	}
	if doctorCoverNames[base] {
		return asset.FileRoleCover
	}
	if ext == ".lrc" {
		return asset.FileRoleLyrics
	}
	return asset.FileRoleOther
}
