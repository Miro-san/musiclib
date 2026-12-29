package storage

import (
	"context"
	"database/sql"
	"fmt"
)

// AssetLocationBrief carries the minimal location fields needed by list views.
type AssetLocationBrief struct {
	ID     string
	RootID string
	Name   string
	Kind   string
}

// AssetCopyBrief carries the minimal digital copy mapping needed by list views.
type AssetCopyBrief struct {
	ID               string
	CollectionItemID string
}

// AssetFileSetAggregateRow carries one file set together with aggregated
// asset_files counts and total bytes so list queries never pull every file row.
type AssetFileSetAggregateRow struct {
	ID                string
	DigitalCopyID     string
	StorageLocationID string
	RelDir            string
	Role              string
	VerifyStatus      string
	LastVerifiedAt    string
	PhysicalIdentity  string
	AudioFiles        int
	TotalFiles        int
	TotalBytes        int64
}

// AssetBackupMatchPair identifies a (primary, verified backup) pair on distinct
// storage locations where every primary file matches in rel_path, size_bytes,
// and case-insensitive non-empty sha256.
type AssetBackupMatchPair struct {
	PrimaryFileSetID string
	BackupFileSetID  string
}

// AssetListStatusBatch bundles all narrow B2 fields needed to derive R-01 list
// statuses for active collection items in a single read-only transaction.
type AssetListStatusBatch struct {
	Locations    []AssetLocationBrief
	Copies       []AssetCopyBrief
	FileSets     []AssetFileSetAggregateRow
	MatchedPairs []AssetBackupMatchPair
}

// LoadListStatusBatch reads narrow B2 asset metadata, pre-aggregated file
// counts/sizes, and primary-to-backup coverage matches for active items in one
// short read-only transaction without loading asset_files paths or hashes.
func (s *AssetStore) LoadListStatusBatch(ctx context.Context) (AssetListStatusBatch, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: begin read-only tx for asset list batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var batch AssetListStatusBatch

	lRows, err := tx.QueryContext(ctx,
		`SELECT id, root_id, name, kind FROM asset_storage_locations ORDER BY root_id`)
	if err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: load asset locations batch: %w", err)
	}
	for lRows.Next() {
		var r AssetLocationBrief
		if err := lRows.Scan(&r.ID, &r.RootID, &r.Name, &r.Kind); err != nil {
			_ = lRows.Close()
			return AssetListStatusBatch{}, fmt.Errorf("storage: scan asset location batch: %w", err)
		}
		batch.Locations = append(batch.Locations, r)
	}
	if err := lRows.Err(); err != nil {
		_ = lRows.Close()
		return AssetListStatusBatch{}, fmt.Errorf("storage: iterate asset locations batch: %w", err)
	}
	if err := lRows.Close(); err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: close asset locations batch: %w", err)
	}

	cRows, err := tx.QueryContext(ctx,
		`SELECT c.id, c.collection_item_id
		   FROM asset_digital_copies c
		   JOIN collection_items ci ON ci.id = c.collection_item_id
		  WHERE ci.status = 'active'
		  ORDER BY c.created_at`)
	if err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: load asset copies batch: %w", err)
	}
	for cRows.Next() {
		var r AssetCopyBrief
		if err := cRows.Scan(&r.ID, &r.CollectionItemID); err != nil {
			_ = cRows.Close()
			return AssetListStatusBatch{}, fmt.Errorf("storage: scan asset copy batch: %w", err)
		}
		batch.Copies = append(batch.Copies, r)
	}
	if err := cRows.Err(); err != nil {
		_ = cRows.Close()
		return AssetListStatusBatch{}, fmt.Errorf("storage: iterate asset copies batch: %w", err)
	}
	if err := cRows.Close(); err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: close asset copies batch: %w", err)
	}

	if len(batch.Copies) == 0 {
		return batch, nil
	}

	sRows, err := tx.QueryContext(ctx,
		`SELECT fs.id, fs.digital_copy_id, fs.storage_location_id, fs.rel_dir, fs.role,
		        fs.verify_status, COALESCE(fs.last_verified_at, ''), COALESCE(fs.physical_identity, ''),
		        COALESCE(agg.audio_files, 0), COALESCE(agg.total_files, 0), COALESCE(agg.total_bytes, 0)
		   FROM asset_file_sets fs
		   JOIN asset_digital_copies c ON c.id = fs.digital_copy_id
		   JOIN collection_items ci ON ci.id = c.collection_item_id AND ci.status = 'active'
		   LEFT JOIN (
		       SELECT file_set_id,
		              SUM(CASE WHEN file_role = 'audio' THEN 1 ELSE 0 END) AS audio_files,
		              COUNT(*) AS total_files,
		              COALESCE(SUM(size_bytes), 0) AS total_bytes
		         FROM asset_files
		        GROUP BY file_set_id
		   ) agg ON agg.file_set_id = fs.id
		  ORDER BY fs.created_at`)
	if err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: load asset file sets aggregate batch: %w", err)
	}
	for sRows.Next() {
		var r AssetFileSetAggregateRow
		if err := sRows.Scan(
			&r.ID, &r.DigitalCopyID, &r.StorageLocationID, &r.RelDir, &r.Role,
			&r.VerifyStatus, &r.LastVerifiedAt, &r.PhysicalIdentity,
			&r.AudioFiles, &r.TotalFiles, &r.TotalBytes,
		); err != nil {
			_ = sRows.Close()
			return AssetListStatusBatch{}, fmt.Errorf("storage: scan asset file set aggregate batch: %w", err)
		}
		batch.FileSets = append(batch.FileSets, r)
	}
	if err := sRows.Err(); err != nil {
		_ = sRows.Close()
		return AssetListStatusBatch{}, fmt.Errorf("storage: iterate asset file sets aggregate batch: %w", err)
	}
	if err := sRows.Close(); err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: close asset file sets aggregate batch: %w", err)
	}

	mRows, err := tx.QueryContext(ctx,
		`SELECT p.id, b.id
		   FROM asset_file_sets p
		   JOIN asset_file_sets b
		     ON b.digital_copy_id = p.digital_copy_id
		    AND b.role = 'backup'
		    AND b.storage_location_id <> p.storage_location_id
		    AND b.verify_status = 'verified'
		   JOIN asset_digital_copies c ON c.id = p.digital_copy_id
		   JOIN collection_items ci ON ci.id = c.collection_item_id AND ci.status = 'active'
		  WHERE p.role = 'primary'
		    AND EXISTS (SELECT 1 FROM asset_files pf WHERE pf.file_set_id = p.id)
		    AND NOT EXISTS (
		        SELECT 1
		          FROM asset_files pf
		          LEFT JOIN asset_files bf
		            ON bf.file_set_id = b.id
		           AND bf.rel_path = pf.rel_path
		           AND bf.size_bytes = pf.size_bytes
		           AND lower(bf.sha256) = lower(pf.sha256)
		         WHERE pf.file_set_id = p.id
		           AND (pf.sha256 = '' OR bf.id IS NULL)
		    )`)
	if err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: load asset backup match pairs: %w", err)
	}
	for mRows.Next() {
		var pair AssetBackupMatchPair
		if err := mRows.Scan(&pair.PrimaryFileSetID, &pair.BackupFileSetID); err != nil {
			_ = mRows.Close()
			return AssetListStatusBatch{}, fmt.Errorf("storage: scan asset backup match pair: %w", err)
		}
		batch.MatchedPairs = append(batch.MatchedPairs, pair)
	}
	if err := mRows.Err(); err != nil {
		_ = mRows.Close()
		return AssetListStatusBatch{}, fmt.Errorf("storage: iterate asset backup match pairs: %w", err)
	}
	if err := mRows.Close(); err != nil {
		return AssetListStatusBatch{}, fmt.Errorf("storage: close asset backup match pairs: %w", err)
	}

	return batch, nil
}
