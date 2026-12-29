package asset

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
)

// ValidateStorageLocation trims and checks a storage location registration.
func ValidateStorageLocation(rootID, name string, kind LocationKind) (string, string, error) {
	rootID = strings.TrimSpace(rootID)
	name = strings.TrimSpace(name)
	if rootID == "" {
		return "", "", fmt.Errorf("%w: root_id is required", ErrInvalidAssetInput)
	}
	if strings.ContainsAny(rootID, `/\`) || rootID == "." || rootID == ".." {
		return "", "", fmt.Errorf("%w: root_id must be a simple identifier", ErrInvalidAssetInput)
	}
	if name == "" {
		return "", "", fmt.Errorf("%w: location name is required", ErrInvalidAssetInput)
	}
	if !ValidLocationKind(kind) {
		return "", "", fmt.Errorf("%w: invalid location kind %q", ErrInvalidAssetInput, kind)
	}
	return rootID, name, nil
}

// ValidateDigitalCopy checks a digital copy registration request.
func ValidateDigitalCopy(itemID string, prov Provenance) (string, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return "", fmt.Errorf("%w: collection_item_id is required", ErrInvalidAssetInput)
	}
	if !ValidProvenance(prov) {
		return "", fmt.Errorf("%w: invalid provenance %q", ErrInvalidAssetInput, prov)
	}
	return itemID, nil
}

// ValidateFileSet checks a file set registration request.
func ValidateFileSet(relDir string, role FileSetRole, verifyStatus VerifyStatus) (string, error) {
	relDir = strings.ReplaceAll(strings.TrimSpace(relDir), "\\", "/")
	relDir = path.Clean(relDir)
	if relDir == "" || relDir == "." || relDir == ".." || strings.HasPrefix(relDir, "/") || strings.HasPrefix(relDir, "../") {
		return "", fmt.Errorf("%w: rel_dir must be a safe relative directory path", ErrInvalidAssetInput)
	}
	if !ValidFileSetRole(role) {
		return "", fmt.Errorf("%w: invalid file set role %q", ErrInvalidAssetInput, role)
	}
	if !ValidVerifyStatus(verifyStatus) {
		return "", fmt.Errorf("%w: invalid verify status %q", ErrInvalidAssetInput, verifyStatus)
	}
	return relDir, nil
}

// ValidateAssetFile validates a single file entry belonging to a FileSet.
func ValidateAssetFile(f AssetFile) (AssetFile, error) {
	f.RelPath = strings.ReplaceAll(strings.TrimSpace(f.RelPath), "\\", "/")
	f.RelPath = path.Clean(f.RelPath)
	if f.RelPath == "" || f.RelPath == "." || f.RelPath == ".." || strings.HasPrefix(f.RelPath, "/") || strings.HasPrefix(f.RelPath, "../") {
		return f, fmt.Errorf("%w: file rel_path must be a safe relative path", ErrInvalidAssetInput)
	}
	if !ValidFileRole(f.FileRole) {
		return f, fmt.Errorf("%w: invalid file role %q", ErrInvalidAssetInput, f.FileRole)
	}
	if f.SizeBytes < 0 {
		return f, fmt.Errorf("%w: negative size_bytes for %q", ErrInvalidAssetInput, f.RelPath)
	}
	f.SHA256 = strings.ToLower(strings.TrimSpace(f.SHA256))
	if f.SHA256 == "" {
		return f, fmt.Errorf("%w: sha256 is required for %q", ErrInvalidAssetInput, f.RelPath)
	}
	return f, nil
}

// DeriveItemStatus derives digitization, backup, and playability strictly from
// recorded asset rows (R-01):
//   - "Not scanned / no files" is reported as not_recorded (never assumed unripped).
//   - A single FLAC file set is single_copy_only (never treated as backed up).
//   - Verified backup requires >= 2 distinct storage locations, at least one
//     matching backup-role set per digital copy and all participating sets verified.
func DeriveItemStatus(
	item core.CollectionItem,
	releaseTitle string,
	artistDisplay string,
	copies []DigitalCopy,
	sets []FileSet,
	filesBySet map[string][]AssetFile,
	locs map[string]StorageLocation,
) ItemAssetStatus {
	setAggs := make([]FileSetAggregate, 0, len(sets))
	primaries := make([]FileSet, 0)
	backups := make([]FileSet, 0)
	for _, fs := range sets {
		files := filesBySet[fs.ID]
		audioCount := 0
		var totalBytes int64
		for _, f := range files {
			totalBytes += f.SizeBytes
			if f.FileRole == FileRoleAudio {
				audioCount++
			}
		}
		setAggs = append(setAggs, FileSetAggregate{
			FileSet:    fs,
			AudioFiles: audioCount,
			TotalFiles: len(files),
			TotalBytes: totalBytes,
		})
		if fs.Role == RolePrimary && len(files) > 0 {
			primaries = append(primaries, fs)
		} else if fs.Role == RoleBackup && fs.VerifyStatus == VerifyVerified {
			backups = append(backups, fs)
		}
	}

	var matchedBackups map[string]map[string]bool
	if len(primaries) > 0 && len(backups) > 0 {
		for _, primary := range primaries {
			pFiles := filesBySet[primary.ID]
			for _, backup := range backups {
				if backup.DigitalCopyID != primary.DigitalCopyID || backup.StorageLocationID == primary.StorageLocationID {
					continue
				}
				bFiles := filesBySet[backup.ID]
				indexed := make(map[string]AssetFile, len(bFiles))
				for _, f := range bFiles {
					indexed[f.RelPath] = f
				}
				match := true
				for _, f := range pFiles {
					b, ok := indexed[f.RelPath]
					if !ok || f.SHA256 == "" || f.SizeBytes != b.SizeBytes || !strings.EqualFold(f.SHA256, b.SHA256) {
						match = false
						break
					}
				}
				if match {
					if matchedBackups == nil {
						matchedBackups = make(map[string]map[string]bool)
					}
					if matchedBackups[primary.ID] == nil {
						matchedBackups[primary.ID] = make(map[string]bool)
					}
					matchedBackups[primary.ID][backup.ID] = true
				}
			}
		}
	}

	return deriveItemStatusCore(item, releaseTitle, artistDisplay, copies, setAggs, matchedBackups, locs)
}

// DeriveItemStatusFromAggregates derives the exact same R-01 ItemAssetStatus as
// DeriveItemStatus using pre-aggregated file counts/sizes and SQL-computed
// primary-to-backup coverage matches, avoiding loading every asset_files row.
func DeriveItemStatusFromAggregates(
	item core.CollectionItem,
	releaseTitle string,
	artistDisplay string,
	copies []DigitalCopy,
	setAggs []FileSetAggregate,
	matchedBackups map[string]map[string]bool,
	locs map[string]StorageLocation,
) ItemAssetStatus {
	return deriveItemStatusCore(item, releaseTitle, artistDisplay, copies, setAggs, matchedBackups, locs)
}

func deriveItemStatusCore(
	item core.CollectionItem,
	releaseTitle string,
	artistDisplay string,
	copies []DigitalCopy,
	setAggs []FileSetAggregate,
	matchedBackups map[string]map[string]bool,
	locs map[string]StorageLocation,
) ItemAssetStatus {
	st := ItemAssetStatus{
		ItemID:              item.ID,
		ReleaseID:           item.ReleaseID,
		ReleaseTitle:        releaseTitle,
		ArtistDisplay:       artistDisplay,
		Kind:                string(item.Kind),
		DigitizationStatus:  DigitizationNotRecorded,
		BackupStatus:        BackupNoFiles,
		StorageIndependence: StorageIndependenceUnknown,
		CopyCount:           len(copies),
		FileSetCount:        len(setAggs),
	}

	if len(setAggs) == 0 {
		return st
	}

	distinctLocs := map[string]bool{}
	verifiedLocs := map[string]bool{}
	byCopy := make(map[string][]FileSet)
	totalFilesBySet := make(map[string]int, len(setAggs))
	hasFailed := false
	hasAudio := false
	hasPrimaryPlayable := false

	summaries := make([]FileSetSummary, 0, len(setAggs))
	for _, agg := range setAggs {
		fs := agg.FileSet
		loc := locs[fs.StorageLocationID]
		totalFilesBySet[fs.ID] = agg.TotalFiles
		if agg.AudioFiles > 0 {
			hasAudio = true
		}
		if fs.VerifyStatus == VerifyFailed {
			hasFailed = true
		}
		if fs.Role != RoleStaging {
			distinctLocs[fs.StorageLocationID] = true
			if fs.VerifyStatus == VerifyVerified {
				verifiedLocs[fs.StorageLocationID] = true
			}
			byCopy[fs.DigitalCopyID] = append(byCopy[fs.DigitalCopyID], fs)
			if fs.Role == RolePrimary && fs.VerifyStatus != VerifyFailed && agg.AudioFiles > 0 {
				hasPrimaryPlayable = true
			}
		}
		summaries = append(summaries, FileSetSummary{
			FileSetID:      fs.ID,
			CopyID:         fs.DigitalCopyID,
			RootID:         loc.RootID,
			LocationName:   loc.Name,
			LocationKind:   loc.Kind,
			Role:           fs.Role,
			RelDir:         fs.RelDir,
			VerifyStatus:   fs.VerifyStatus,
			LastVerifiedAt: fs.LastVerifiedAt,
			AudioFiles:     agg.AudioFiles,
			TotalFiles:     agg.TotalFiles,
			TotalBytes:     agg.TotalBytes,
		})
	}
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].Role != summaries[j].Role {
			return summaries[i].Role < summaries[j].Role
		}
		return summaries[i].RootID+"/"+summaries[i].RelDir < summaries[j].RootID+"/"+summaries[j].RelDir
	})
	st.FileSets = summaries
	st.DistinctLocations = len(distinctLocs)
	st.VerifiedLocations = len(verifiedLocs)
	st.Playable = hasPrimaryPlayable

	if hasAudio {
		if item.Kind == core.KindPhysical {
			st.DigitizationStatus = DigitizationDigitized
		} else {
			st.DigitizationStatus = DigitizationArchived
		}
	}

	// Compute oldest verification timestamp across non-staging verified sets
	// so stale backups are never masked by a fresher primary verification.
	var oldestVerified string
	allNonStagingVerified := len(distinctLocs) > 0
	for _, agg := range setAggs {
		fs := agg.FileSet
		if fs.Role == RoleStaging {
			continue
		}
		if fs.VerifyStatus != VerifyVerified {
			allNonStagingVerified = false
			continue
		}
		if fs.LastVerifiedAt != "" && (oldestVerified == "" || fs.LastVerifiedAt < oldestVerified) {
			oldestVerified = fs.LastVerifiedAt
		}
	}
	st.LastVerifiedAt = oldestVerified
	st.ConsistencyVerified = allNonStagingVerified

	protected, independence := evaluateCopiesProtectionCore(copies, byCopy, totalFilesBySet, matchedBackups)
	if len(distinctLocs) >= 2 && independence != "" {
		st.StorageIndependence = independence
	}

	switch {
	case hasFailed:
		st.BackupStatus = BackupAttentionRequired
		st.ConsistencyVerified = false
	case len(distinctLocs) == 0:
		st.BackupStatus = BackupNoFiles
		st.ConsistencyVerified = false
	case len(distinctLocs) == 1:
		st.BackupStatus = BackupSingleCopyOnly
	case protected:
		st.BackupStatus = BackupVerified
	default:
		st.BackupStatus = BackupUnverified
	}
	return st
}

// SummarizeLibraryStatus aggregates per-item R-01 statuses across a collection.
func SummarizeLibraryStatus(statuses []ItemAssetStatus) LibraryAssetSummary {
	var sum LibraryAssetSummary
	sum.TotalItems = len(statuses)
	for _, s := range statuses {
		switch s.DigitizationStatus {
		case DigitizationDigitized:
			sum.Digitized++
		case DigitizationArchived:
			sum.Archived++
		default:
			sum.NotRecorded++
		}
		if s.Playable {
			sum.Playable++
		}
		switch s.BackupStatus {
		case BackupVerified:
			sum.VerifiedBackedUp++
		case BackupUnverified:
			sum.BackedUpUnverified++
		case BackupSingleCopyOnly:
			sum.SingleCopyOnly++
		case BackupAttentionRequired:
			sum.AttentionRequired++
		default:
			sum.NoFiles++
		}
	}
	return sum
}

// ParsePhysicalIdentity decodes JSON physical identity evidence, returning an
// empty value when absent or unparseable.
func ParsePhysicalIdentity(raw string) PhysicalIdentity {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return PhysicalIdentity{}
	}
	var out PhysicalIdentity
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return PhysicalIdentity{}
	}
	return out
}

// PhysicalAliasReason reports whether primary and backup refer to the same
// physical directory, directory inode, or hardlinked regular file inode.
func PhysicalAliasReason(primary, backup PhysicalIdentity) (bool, string) {
	if primary.RealPath != "" && backup.RealPath != "" && primary.RealPath == backup.RealPath {
		return true, "same_real_path"
	}
	if primary.DevID != "" && primary.DirIno != "" && backup.DevID != "" && backup.DirIno != "" &&
		primary.DevID == backup.DevID && primary.DirIno == backup.DirIno {
		return true, "same_dir_inode"
	}
	if len(primary.FileIDs) > 0 && len(backup.FileIDs) > 0 {
		seen := make(map[string]bool, len(primary.FileIDs))
		for _, id := range primary.FileIDs {
			if id != "" {
				seen[id] = true
			}
		}
		for _, id := range backup.FileIDs {
			if id != "" && seen[id] {
				return true, "same_file_inode_hardlink"
			}
		}
	}
	return false, ""
}

// Never let two different rips, two root labels on one physical directory,
// symlink aliases, or hardlinked copies add up to a verified backup.
func evaluateCopiesProtectionCore(
	copies []DigitalCopy,
	byCopy map[string][]FileSet,
	totalFilesBySet map[string]int,
	matchedBackups map[string]map[string]bool,
) (bool, string) {
	if len(copies) == 0 || len(byCopy) != len(copies) {
		return false, StorageIndependenceUnknown
	}
	sawAlias := false
	sawSameDev := false
	sawUnknownDev := false
	sawDistinctDev := false
	allProtected := true

	for _, c := range copies {
		var primary FileSet
		copyOK := true
		for _, set := range byCopy[c.ID] {
			if set.VerifyStatus != VerifyVerified {
				copyOK = false
			}
			if set.Role == RolePrimary {
				if primary.ID != "" {
					copyOK = false
				}
				primary = set
			}
		}
		if primary.ID == "" || totalFilesBySet[primary.ID] == 0 {
			allProtected = false
			continue
		}
		primaryPhys := ParsePhysicalIdentity(primary.PhysicalIdentity)
		covered := false
		for _, set := range byCopy[c.ID] {
			if set.Role != RoleBackup || set.StorageLocationID == primary.StorageLocationID {
				continue
			}
			backupPhys := ParsePhysicalIdentity(set.PhysicalIdentity)
			if isAlias, _ := PhysicalAliasReason(primaryPhys, backupPhys); isAlias {
				sawAlias = true
				continue
			}
			match := matchedBackups[primary.ID][set.ID]
			if match && set.VerifyStatus == VerifyVerified {
				covered = true
				switch {
				case primaryPhys.DevID == "" || backupPhys.DevID == "":
					sawUnknownDev = true
				case primaryPhys.DevID == backupPhys.DevID:
					sawSameDev = true
				default:
					sawDistinctDev = true
				}
				break
			}
		}
		if !copyOK || !covered {
			allProtected = false
		}
	}

	var independence string
	switch {
	case sawAlias:
		independence = StorageIndependenceSamePhysicalAlias
	case sawSameDev:
		independence = StorageIndependenceSameFilesystemDevice
	case sawUnknownDev:
		independence = StorageIndependenceUnknown
	case sawDistinctDev:
		independence = StorageIndependenceDistinctDeviceUnconfirms
	default:
		independence = StorageIndependenceUnknown
	}
	return allProtected, independence
}
