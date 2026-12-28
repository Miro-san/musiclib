package asset

import (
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
	st := ItemAssetStatus{
		ItemID:             item.ID,
		ReleaseID:          item.ReleaseID,
		ReleaseTitle:       releaseTitle,
		ArtistDisplay:      artistDisplay,
		Kind:               string(item.Kind),
		DigitizationStatus: DigitizationNotRecorded,
		BackupStatus:       BackupNoFiles,
		CopyCount:          len(copies),
		FileSetCount:       len(sets),
	}

	if len(sets) == 0 {
		return st
	}

	distinctLocs := map[string]bool{}
	verifiedLocs := map[string]bool{}
	byCopy := make(map[string][]FileSet)
	hasFailed := false
	hasAudio := false
	hasPrimaryPlayable := false

	summaries := make([]FileSetSummary, 0, len(sets))
	for _, fs := range sets {
		loc := locs[fs.StorageLocationID]
		files := filesBySet[fs.ID]
		audioCount := 0
		var totalBytes int64
		for _, f := range files {
			totalBytes += f.SizeBytes
			if f.FileRole == FileRoleAudio {
				audioCount++
			}
		}
		if audioCount > 0 {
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
			if fs.Role == RolePrimary && fs.VerifyStatus != VerifyFailed && audioCount > 0 {
				hasPrimaryPlayable = true
			}
		}
		summaries = append(summaries, FileSetSummary{
			FileSetID:    fs.ID,
			CopyID:       fs.DigitalCopyID,
			RootID:       loc.RootID,
			LocationName: loc.Name,
			LocationKind: loc.Kind,
			Role:         fs.Role,
			RelDir:       fs.RelDir,
			VerifyStatus: fs.VerifyStatus,
			AudioFiles:   audioCount,
			TotalFiles:   len(files),
			TotalBytes:   totalBytes,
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

	switch {
	case hasFailed:
		st.BackupStatus = BackupAttentionRequired
	case len(distinctLocs) == 0:
		st.BackupStatus = BackupNoFiles
	case len(distinctLocs) == 1:
		st.BackupStatus = BackupSingleCopyOnly
	case allCopiesProtected(copies, byCopy, filesBySet):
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

// Never let two different rips, or two root labels on a single set, add up
// to a verified backup. Physical device independence needs separate evidence.
func allCopiesProtected(copies []DigitalCopy, byCopy map[string][]FileSet, files map[string][]AssetFile) bool {
	if len(copies) == 0 || len(byCopy) != len(copies) {
		return false
	}
	for _, c := range copies {
		var primary FileSet
		for _, set := range byCopy[c.ID] {
			if set.VerifyStatus != VerifyVerified {
				return false
			}
			if set.Role == RolePrimary {
				if primary.ID != "" {
					return false
				}
				primary = set
			}
		}
		if primary.ID == "" || len(files[primary.ID]) == 0 {
			return false
		}
		covered := false
		for _, set := range byCopy[c.ID] {
			if set.Role != RoleBackup || set.StorageLocationID == primary.StorageLocationID {
				continue
			}
			indexed := make(map[string]AssetFile, len(files[set.ID]))
			for _, f := range files[set.ID] {
				indexed[f.RelPath] = f
			}
			match := true
			for _, f := range files[primary.ID] {
				b, ok := indexed[f.RelPath]
				if !ok || f.SHA256 == "" || f.SizeBytes != b.SizeBytes || !strings.EqualFold(f.SHA256, b.SHA256) {
					match = false
					break
				}
			}
			if match {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}
