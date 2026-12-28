package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Miro-san/musiclib/internal/core"
)

// AssetStorageLocationRow mirrors one row of asset_storage_locations.
type AssetStorageLocationRow struct {
	ID        string `json:"id"`
	RootID    string `json:"root_id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	MountHint string `json:"mount_hint,omitempty"`
	Notes     string `json:"notes,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// AssetDigitalCopyRow mirrors one row of asset_digital_copies.
type AssetDigitalCopyRow struct {
	ID               string `json:"id"`
	CollectionItemID string `json:"collection_item_id"`
	Provenance       string `json:"provenance"`
	FormatSummary    string `json:"format_summary,omitempty"`
	AlbumFingerprint string `json:"album_fingerprint,omitempty"`
	CoverRelPath     string `json:"cover_rel_path,omitempty"`
	SourceNotes      string `json:"source_notes,omitempty"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// AssetFileSetRow mirrors one row of asset_file_sets.
type AssetFileSetRow struct {
	ID                string `json:"id"`
	DigitalCopyID     string `json:"digital_copy_id"`
	StorageLocationID string `json:"storage_location_id"`
	RelDir            string `json:"rel_dir"`
	Role              string `json:"role"`
	ManifestSHA256    string `json:"manifest_sha256,omitempty"`
	VerifyStatus      string `json:"verify_status"`
	LastVerifiedAt    string `json:"last_verified_at,omitempty"`
	VerifyDetail      string `json:"verify_detail,omitempty"`
	PhysicalIdentity  string `json:"physical_identity,omitempty"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

// AssetFileRow mirrors one row of asset_files.
type AssetFileRow struct {
	ID            string `json:"id"`
	FileSetID     string `json:"file_set_id"`
	RelPath       string `json:"rel_path"`
	FileRole      string `json:"file_role"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256"`
	PCMSHA256     string `json:"pcm_sha256,omitempty"`
	StreamInfoMD5 string `json:"streaminfo_md5,omitempty"`
	DiscNumber    *int   `json:"disc_number,omitempty"`
	TrackNumber   *int   `json:"track_number,omitempty"`
	TrackTitle    string `json:"track_title,omitempty"`
	CreatedAt     string `json:"created_at"`
}

// AssetVerifyLogRow mirrors one row of asset_verify_logs.
type AssetVerifyLogRow struct {
	ID           string `json:"id"`
	FileSetID    string `json:"file_set_id"`
	Result       string `json:"result"`
	CheckedFiles int    `json:"checked_files"`
	FailedFiles  int    `json:"failed_files"`
	DetailJSON   string `json:"detail_json"`
	VerifiedAt   string `json:"verified_at"`
}

// AssetSnapshot holds all asset_* rows needed to derive R-01 statuses.
type AssetSnapshot struct {
	Locations []AssetStorageLocationRow
	Copies    []AssetDigitalCopyRow
	FileSets  []AssetFileSetRow
	Files     []AssetFileRow
}

// RegisterCopyResult bundles the newly created copy, file set, and file count.
type RegisterCopyResult struct {
	Copy      AssetDigitalCopyRow `json:"copy"`
	FileSet   AssetFileSetRow     `json:"file_set"`
	FileCount int                 `json:"file_count"`
}

// AssetStore provides transactional, idempotent read/write access to the B2
// branch tables (asset_*). It never writes to core ledger tables.
type AssetStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewAssetStore wraps an open migrated *sql.DB (schema >= v4).
func NewAssetStore(db *sql.DB) *AssetStore {
	return &AssetStore{db: db, now: time.Now}
}

func (s *AssetStore) nowRFC3339() string {
	return formatTimestamp(s.now())
}

func (s *AssetStore) CreateStorageLocation(ctx context.Context, idem IdempotencyRequest, row AssetStorageLocationRow) (WriteResult[AssetStorageLocationRow], error) {
	res, err := RunIdempotent(ctx, s.db, idem, func(ctx context.Context, tx DBTX) (string, *string, error) {
		now := s.nowRFC3339()
		row.CreatedAt = now
		row.UpdatedAt = now
		_, err := tx.ExecContext(ctx,
			`INSERT INTO asset_storage_locations (id, root_id, name, kind, mount_hint, notes, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			row.ID, row.RootID, row.Name, row.Kind, nullString(row.MountHint), nullString(row.Notes), row.CreatedAt, row.UpdatedAt)
		if err != nil {
			if isUniqueViolation(err) {
				return "", nil, fmt.Errorf("%w: storage location root_id %q already exists", core.ErrConflict, row.RootID)
			}
			return "", nil, err
		}
		j, err := marshalResult(row)
		if err != nil {
			return "", nil, err
		}
		id := row.ID
		return j, &id, nil
	})
	if err != nil {
		return WriteResult[AssetStorageLocationRow]{}, err
	}
	out, err := unmarshalResult[AssetStorageLocationRow](res.ResponseJSON)
	return WriteResult[AssetStorageLocationRow]{Value: out, Replayed: res.Replayed}, err
}

func (s *AssetStore) GetStorageLocationByRootID(ctx context.Context, rootID string) (AssetStorageLocationRow, error) {
	var row AssetStorageLocationRow
	var mountHint, notes sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, root_id, name, kind, mount_hint, notes, created_at, updated_at
		   FROM asset_storage_locations WHERE root_id = ?`, rootID).
		Scan(&row.ID, &row.RootID, &row.Name, &row.Kind, &mountHint, &notes, &row.CreatedAt, &row.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return row, fmt.Errorf("%w: storage location root_id %q", core.ErrNotFound, rootID)
	}
	if err != nil {
		return row, fmt.Errorf("storage: get storage location %q: %w", rootID, err)
	}
	row.MountHint = mountHint.String
	row.Notes = notes.String
	return row, nil
}

func (s *AssetStore) ListStorageLocations(ctx context.Context) ([]AssetStorageLocationRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, root_id, name, kind, mount_hint, notes, created_at, updated_at
		   FROM asset_storage_locations ORDER BY root_id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list storage locations: %w", err)
	}
	defer rows.Close()
	var out []AssetStorageLocationRow
	for rows.Next() {
		var r AssetStorageLocationRow
		var mountHint, notes sql.NullString
		if err := rows.Scan(&r.ID, &r.RootID, &r.Name, &r.Kind, &mountHint, &notes, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan storage location: %w", err)
		}
		r.MountHint = mountHint.String
		r.Notes = notes.String
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *AssetStore) RegisterDigitalCopy(
	ctx context.Context,
	idem IdempotencyRequest,
	copyRow AssetDigitalCopyRow,
	setRow AssetFileSetRow,
	files []AssetFileRow,
	initialVerify *AssetVerifyLogRow,
) (WriteResult[RegisterCopyResult], error) {
	res, err := RunIdempotent(ctx, s.db, idem, func(ctx context.Context, tx DBTX) (string, *string, error) {
		var itemStatus string
		err := tx.QueryRowContext(ctx,
			`SELECT status FROM collection_items WHERE id = ?`, copyRow.CollectionItemID).Scan(&itemStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, fmt.Errorf("%w: collection_item %q", core.ErrNotFound, copyRow.CollectionItemID)
		}
		if err != nil {
			return "", nil, err
		}
		if itemStatus == string(core.ItemRevoked) {
			return "", nil, fmt.Errorf("%w: cannot attach digital copy to revoked item %q", core.ErrItemAlreadyRevoked, copyRow.CollectionItemID)
		}

		now := s.nowRFC3339()
		copyRow.CreatedAt = now
		copyRow.UpdatedAt = now
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO asset_digital_copies (id, collection_item_id, provenance, format_summary, album_fingerprint, cover_rel_path, source_notes, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			copyRow.ID, copyRow.CollectionItemID, copyRow.Provenance,
			nullString(copyRow.FormatSummary), nullString(copyRow.AlbumFingerprint),
			nullString(copyRow.CoverRelPath), nullString(copyRow.SourceNotes),
			copyRow.CreatedAt, copyRow.UpdatedAt); err != nil {
			return "", nil, err
		}

		setRow.DigitalCopyID = copyRow.ID
		setRow.CreatedAt = now
		setRow.UpdatedAt = now
		if setRow.VerifyStatus == "verified" && setRow.LastVerifiedAt == "" {
			setRow.LastVerifiedAt = now
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, manifest_sha256, verify_status, last_verified_at, verify_detail, physical_identity, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			setRow.ID, setRow.DigitalCopyID, setRow.StorageLocationID, setRow.RelDir, setRow.Role,
			nullString(setRow.ManifestSHA256), setRow.VerifyStatus, nullString(setRow.LastVerifiedAt),
			nullString(setRow.VerifyDetail), nullString(setRow.PhysicalIdentity), setRow.CreatedAt, setRow.UpdatedAt); err != nil {
			if isUniqueViolation(err) {
				return "", nil, fmt.Errorf("%w: file set already registered at rel_dir %q on this storage location", core.ErrConflict, setRow.RelDir)
			}
			return "", nil, err
		}

		for i := range files {
			f := files[i]
			f.FileSetID = setRow.ID
			f.CreatedAt = now
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO asset_files (id, file_set_id, rel_path, file_role, size_bytes, sha256, pcm_sha256, streaminfo_md5, disc_number, track_number, track_title, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				f.ID, f.FileSetID, f.RelPath, f.FileRole, f.SizeBytes, f.SHA256,
				nullString(f.PCMSHA256), nullString(f.StreamInfoMD5),
				nullInt(f.DiscNumber), nullInt(f.TrackNumber), nullString(f.TrackTitle), f.CreatedAt); err != nil {
				return "", nil, err
			}
		}

		if initialVerify != nil {
			initialVerify.FileSetID = setRow.ID
			initialVerify.VerifiedAt = now
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO asset_verify_logs (id, file_set_id, result, checked_files, failed_files, detail_json, verified_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				initialVerify.ID, initialVerify.FileSetID, initialVerify.Result,
				initialVerify.CheckedFiles, initialVerify.FailedFiles, initialVerify.DetailJSON, initialVerify.VerifiedAt); err != nil {
				return "", nil, err
			}
		}

		payload := RegisterCopyResult{Copy: copyRow, FileSet: setRow, FileCount: len(files)}
		j, err := marshalResult(payload)
		if err != nil {
			return "", nil, err
		}
		id := copyRow.ID
		return j, &id, nil
	})
	if err != nil {
		return WriteResult[RegisterCopyResult]{}, err
	}
	out, err := unmarshalResult[RegisterCopyResult](res.ResponseJSON)
	return WriteResult[RegisterCopyResult]{Value: out, Replayed: res.Replayed}, err
}

func (s *AssetStore) RegisterBackupFileSet(
	ctx context.Context,
	idem IdempotencyRequest,
	setRow AssetFileSetRow,
	files []AssetFileRow,
	verifyLog *AssetVerifyLogRow,
) (WriteResult[AssetFileSetRow], error) {
	res, err := RunIdempotent(ctx, s.db, idem, func(ctx context.Context, tx DBTX) (string, *string, error) {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_digital_copies WHERE id = ?`, setRow.DigitalCopyID).Scan(&exists); err != nil {
			return "", nil, err
		}
		if exists == 0 {
			return "", nil, fmt.Errorf("%w: digital_copy %q", core.ErrNotFound, setRow.DigitalCopyID)
		}

		now := s.nowRFC3339()
		setRow.CreatedAt = now
		setRow.UpdatedAt = now
		if setRow.VerifyStatus == "verified" && setRow.LastVerifiedAt == "" {
			setRow.LastVerifiedAt = now
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, manifest_sha256, verify_status, last_verified_at, verify_detail, physical_identity, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			setRow.ID, setRow.DigitalCopyID, setRow.StorageLocationID, setRow.RelDir, setRow.Role,
			nullString(setRow.ManifestSHA256), setRow.VerifyStatus, nullString(setRow.LastVerifiedAt),
			nullString(setRow.VerifyDetail), nullString(setRow.PhysicalIdentity), setRow.CreatedAt, setRow.UpdatedAt); err != nil {
			if isUniqueViolation(err) {
				return "", nil, fmt.Errorf("%w: file set already registered at rel_dir %q on this storage location", core.ErrConflict, setRow.RelDir)
			}
			return "", nil, err
		}
		for i := range files {
			f := files[i]
			f.FileSetID = setRow.ID
			f.CreatedAt = now
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO asset_files (id, file_set_id, rel_path, file_role, size_bytes, sha256, pcm_sha256, streaminfo_md5, disc_number, track_number, track_title, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				f.ID, f.FileSetID, f.RelPath, f.FileRole, f.SizeBytes, f.SHA256,
				nullString(f.PCMSHA256), nullString(f.StreamInfoMD5),
				nullInt(f.DiscNumber), nullInt(f.TrackNumber), nullString(f.TrackTitle), f.CreatedAt); err != nil {
				return "", nil, err
			}
		}
		if verifyLog != nil {
			verifyLog.FileSetID = setRow.ID
			verifyLog.VerifiedAt = now
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO asset_verify_logs (id, file_set_id, result, checked_files, failed_files, detail_json, verified_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				verifyLog.ID, verifyLog.FileSetID, verifyLog.Result,
				verifyLog.CheckedFiles, verifyLog.FailedFiles, verifyLog.DetailJSON, verifyLog.VerifiedAt); err != nil {
				return "", nil, err
			}
		}
		j, err := marshalResult(setRow)
		if err != nil {
			return "", nil, err
		}
		id := setRow.ID
		return j, &id, nil
	})
	if err != nil {
		return WriteResult[AssetFileSetRow]{}, err
	}
	out, err := unmarshalResult[AssetFileSetRow](res.ResponseJSON)
	return WriteResult[AssetFileSetRow]{Value: out, Replayed: res.Replayed}, err
}

func (s *AssetStore) RecordVerifyResult(ctx context.Context, idem IdempotencyRequest, logRow AssetVerifyLogRow, newStatus, verifyDetail string) (WriteResult[AssetVerifyLogRow], error) {
	res, err := RunIdempotent(ctx, s.db, idem, func(ctx context.Context, tx DBTX) (string, *string, error) {
		now := s.nowRFC3339()
		logRow.VerifiedAt = now
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO asset_verify_logs (id, file_set_id, result, checked_files, failed_files, detail_json, verified_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			logRow.ID, logRow.FileSetID, logRow.Result,
			logRow.CheckedFiles, logRow.FailedFiles, logRow.DetailJSON, logRow.VerifiedAt); err != nil {
			return "", nil, err
		}
		upd, err := tx.ExecContext(ctx,
			`UPDATE asset_file_sets
			    SET verify_status = ?, last_verified_at = ?, verify_detail = ?, updated_at = ?
			  WHERE id = ?`,
			newStatus, now, nullString(verifyDetail), now, logRow.FileSetID)
		if err != nil {
			return "", nil, err
		}
		if n, _ := upd.RowsAffected(); n == 0 {
			return "", nil, fmt.Errorf("%w: file_set %q", core.ErrNotFound, logRow.FileSetID)
		}
		j, err := marshalResult(logRow)
		if err != nil {
			return "", nil, err
		}
		id := logRow.ID
		return j, &id, nil
	})
	if err != nil {
		return WriteResult[AssetVerifyLogRow]{}, err
	}
	out, err := unmarshalResult[AssetVerifyLogRow](res.ResponseJSON)
	return WriteResult[AssetVerifyLogRow]{Value: out, Replayed: res.Replayed}, err
}

func (s *AssetStore) GetFileSet(ctx context.Context, id string) (AssetFileSetRow, error) {
	var r AssetFileSetRow
	var manifest, lastVer, detail, phys sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, digital_copy_id, storage_location_id, rel_dir, role, manifest_sha256, verify_status, last_verified_at, verify_detail, physical_identity, created_at, updated_at
		   FROM asset_file_sets WHERE id = ?`, id).
		Scan(&r.ID, &r.DigitalCopyID, &r.StorageLocationID, &r.RelDir, &r.Role, &manifest, &r.VerifyStatus, &lastVer, &detail, &phys, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: file_set %q", core.ErrNotFound, id)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get file_set %q: %w", id, err)
	}
	r.ManifestSHA256 = manifest.String
	r.LastVerifiedAt = lastVer.String
	r.VerifyDetail = detail.String
	r.PhysicalIdentity = phys.String
	return r, nil
}

func (s *AssetStore) ListFilesByFileSet(ctx context.Context, fileSetID string) ([]AssetFileRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, file_set_id, rel_path, file_role, size_bytes, sha256, pcm_sha256, streaminfo_md5, disc_number, track_number, track_title, created_at
		   FROM asset_files WHERE file_set_id = ? ORDER BY rel_path`, fileSetID)
	if err != nil {
		return nil, fmt.Errorf("storage: list asset_files: %w", err)
	}
	defer rows.Close()
	return scanAssetFiles(rows)
}

func (s *AssetStore) ListPrimaryFilesByCopy(ctx context.Context, copyID string) (AssetFileSetRow, []AssetFileRow, error) {
	var r AssetFileSetRow
	var manifest, lastVer, detail, phys sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, digital_copy_id, storage_location_id, rel_dir, role, manifest_sha256, verify_status, last_verified_at, verify_detail, physical_identity, created_at, updated_at
		   FROM asset_file_sets WHERE digital_copy_id = ? AND role = 'primary' ORDER BY created_at LIMIT 1`, copyID).
		Scan(&r.ID, &r.DigitalCopyID, &r.StorageLocationID, &r.RelDir, &r.Role, &manifest, &r.VerifyStatus, &lastVer, &detail, &phys, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil, fmt.Errorf("%w: primary file_set for digital_copy %q", core.ErrNotFound, copyID)
	}
	if err != nil {
		return r, nil, fmt.Errorf("storage: get primary file_set for copy %q: %w", copyID, err)
	}
	r.ManifestSHA256 = manifest.String
	r.LastVerifiedAt = lastVer.String
	r.VerifyDetail = detail.String
	r.PhysicalIdentity = phys.String
	files, err := s.ListFilesByFileSet(ctx, r.ID)
	return r, files, err
}

func (s *AssetStore) LoadSnapshot(ctx context.Context) (AssetSnapshot, error) {
	var snap AssetSnapshot
	var err error
	if snap.Locations, err = s.ListStorageLocations(ctx); err != nil {
		return snap, err
	}
	cRows, err := s.db.QueryContext(ctx,
		`SELECT id, collection_item_id, provenance, format_summary, album_fingerprint, cover_rel_path, source_notes, created_at, updated_at
		   FROM asset_digital_copies ORDER BY created_at`)
	if err != nil {
		return snap, fmt.Errorf("storage: list asset_digital_copies: %w", err)
	}
	defer cRows.Close()
	for cRows.Next() {
		var c AssetDigitalCopyRow
		var fs, fp, cov, notes sql.NullString
		if err := cRows.Scan(&c.ID, &c.CollectionItemID, &c.Provenance, &fs, &fp, &cov, &notes, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return snap, err
		}
		c.FormatSummary = fs.String
		c.AlbumFingerprint = fp.String
		c.CoverRelPath = cov.String
		c.SourceNotes = notes.String
		snap.Copies = append(snap.Copies, c)
	}
	if err := cRows.Err(); err != nil {
		return snap, err
	}

	sRows, err := s.db.QueryContext(ctx,
		`SELECT id, digital_copy_id, storage_location_id, rel_dir, role, manifest_sha256, verify_status, last_verified_at, verify_detail, physical_identity, created_at, updated_at
		   FROM asset_file_sets ORDER BY created_at`)
	if err != nil {
		return snap, fmt.Errorf("storage: list asset_file_sets: %w", err)
	}
	defer sRows.Close()
	for sRows.Next() {
		var r AssetFileSetRow
		var manifest, lastVer, detail, phys sql.NullString
		if err := sRows.Scan(&r.ID, &r.DigitalCopyID, &r.StorageLocationID, &r.RelDir, &r.Role, &manifest, &r.VerifyStatus, &lastVer, &detail, &phys, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return snap, err
		}
		r.ManifestSHA256 = manifest.String
		r.LastVerifiedAt = lastVer.String
		r.VerifyDetail = detail.String
		r.PhysicalIdentity = phys.String
		snap.FileSets = append(snap.FileSets, r)
	}
	if err := sRows.Err(); err != nil {
		return snap, err
	}

	fRows, err := s.db.QueryContext(ctx,
		`SELECT id, file_set_id, rel_path, file_role, size_bytes, sha256, pcm_sha256, streaminfo_md5, disc_number, track_number, track_title, created_at
		   FROM asset_files ORDER BY file_set_id, rel_path`)
	if err != nil {
		return snap, fmt.Errorf("storage: list all asset_files: %w", err)
	}
	defer fRows.Close()
	snap.Files, err = scanAssetFiles(fRows)
	return snap, err
}

// LoadSnapshotForItem loads only the asset_* rows belonging to a single
// collection_item so single-item status lookups never scan the whole library.
func (s *AssetStore) LoadSnapshotForItem(ctx context.Context, itemID string) (AssetSnapshot, error) {
	var snap AssetSnapshot
	cRows, err := s.db.QueryContext(ctx,
		`SELECT id, collection_item_id, provenance, format_summary, album_fingerprint, cover_rel_path, source_notes, created_at, updated_at
		   FROM asset_digital_copies WHERE collection_item_id = ? ORDER BY created_at`, itemID)
	if err != nil {
		return snap, fmt.Errorf("storage: list asset_digital_copies for item: %w", err)
	}
	defer cRows.Close()
	for cRows.Next() {
		var c AssetDigitalCopyRow
		var fs, fp, cov, notes sql.NullString
		if err := cRows.Scan(&c.ID, &c.CollectionItemID, &c.Provenance, &fs, &fp, &cov, &notes, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return snap, err
		}
		c.FormatSummary = fs.String
		c.AlbumFingerprint = fp.String
		c.CoverRelPath = cov.String
		c.SourceNotes = notes.String
		snap.Copies = append(snap.Copies, c)
	}
	if err := cRows.Err(); err != nil {
		return snap, err
	}
	if len(snap.Copies) == 0 {
		return snap, nil
	}

	sRows, err := s.db.QueryContext(ctx,
		`SELECT fs.id, fs.digital_copy_id, fs.storage_location_id, fs.rel_dir, fs.role, fs.manifest_sha256, fs.verify_status, fs.last_verified_at, fs.verify_detail, fs.physical_identity, fs.created_at, fs.updated_at
		   FROM asset_file_sets fs
		   JOIN asset_digital_copies c ON c.id = fs.digital_copy_id
		  WHERE c.collection_item_id = ?
		  ORDER BY fs.created_at`, itemID)
	if err != nil {
		return snap, fmt.Errorf("storage: list asset_file_sets for item: %w", err)
	}
	defer sRows.Close()
	for sRows.Next() {
		var r AssetFileSetRow
		var manifest, lastVer, detail, phys sql.NullString
		if err := sRows.Scan(&r.ID, &r.DigitalCopyID, &r.StorageLocationID, &r.RelDir, &r.Role, &manifest, &r.VerifyStatus, &lastVer, &detail, &phys, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return snap, err
		}
		r.ManifestSHA256 = manifest.String
		r.LastVerifiedAt = lastVer.String
		r.VerifyDetail = detail.String
		r.PhysicalIdentity = phys.String
		snap.FileSets = append(snap.FileSets, r)
	}
	if err := sRows.Err(); err != nil {
		return snap, err
	}

	fRows, err := s.db.QueryContext(ctx,
		`SELECT f.id, f.file_set_id, f.rel_path, f.file_role, f.size_bytes, f.sha256, f.pcm_sha256, f.streaminfo_md5, f.disc_number, f.track_number, f.track_title, f.created_at
		   FROM asset_files f
		   JOIN asset_file_sets fs ON fs.id = f.file_set_id
		   JOIN asset_digital_copies c ON c.id = fs.digital_copy_id
		  WHERE c.collection_item_id = ?
		  ORDER BY f.file_set_id, f.rel_path`, itemID)
	if err != nil {
		return snap, fmt.Errorf("storage: list asset_files for item: %w", err)
	}
	defer fRows.Close()
	if snap.Files, err = scanAssetFiles(fRows); err != nil {
		return snap, err
	}

	lRows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT l.id, l.root_id, l.name, l.kind, l.mount_hint, l.notes, l.created_at, l.updated_at
		   FROM asset_storage_locations l
		   JOIN asset_file_sets fs ON fs.storage_location_id = l.id
		   JOIN asset_digital_copies c ON c.id = fs.digital_copy_id
		  WHERE c.collection_item_id = ?
		  ORDER BY l.root_id`, itemID)
	if err != nil {
		return snap, fmt.Errorf("storage: list asset_storage_locations for item: %w", err)
	}
	defer lRows.Close()
	for lRows.Next() {
		var r AssetStorageLocationRow
		var mountHint, notes sql.NullString
		if err := lRows.Scan(&r.ID, &r.RootID, &r.Name, &r.Kind, &mountHint, &notes, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return snap, err
		}
		r.MountHint = mountHint.String
		r.Notes = notes.String
		snap.Locations = append(snap.Locations, r)
	}
	return snap, lRows.Err()
}

func scanAssetFiles(rows *sql.Rows) ([]AssetFileRow, error) {
	var out []AssetFileRow
	for rows.Next() {
		var f AssetFileRow
		var pcm, md5, title sql.NullString
		var disc, trk sql.NullInt64
		if err := rows.Scan(&f.ID, &f.FileSetID, &f.RelPath, &f.FileRole, &f.SizeBytes, &f.SHA256, &pcm, &md5, &disc, &trk, &title, &f.CreatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan asset_file: %w", err)
		}
		f.PCMSHA256 = pcm.String
		f.StreamInfoMD5 = md5.String
		f.DiscNumber = intPtrFromNull(disc)
		f.TrackNumber = intPtrFromNull(trk)
		f.TrackTitle = title.String
		out = append(out, f)
	}
	return out, rows.Err()
}
