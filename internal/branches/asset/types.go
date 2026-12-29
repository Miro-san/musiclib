// Package asset defines pure domain models, validation rules, and R-01
// digitization/backup status derivation for MusicLib branch B2 (digital assets
// and backup status). It never imports storage, app or SQL packages.
package asset

import "errors"

var (
	ErrInvalidAssetInput = errors.New("asset: invalid input")
)

type LocationKind string

const (
	LocationPrimaryLibrary LocationKind = "primary_library"
	LocationBackup         LocationKind = "backup"
	LocationInbox          LocationKind = "inbox"
	LocationPortable       LocationKind = "portable"
	LocationOther          LocationKind = "other"
)

func ValidLocationKind(k LocationKind) bool {
	switch k {
	case LocationPrimaryLibrary, LocationBackup, LocationInbox, LocationPortable, LocationOther:
		return true
	default:
		return false
	}
}

type Provenance string

const (
	ProvenanceCDRip           Provenance = "cd_rip"
	ProvenanceVinylRip        Provenance = "vinyl_rip"
	ProvenanceDigitalPurchase Provenance = "digital_purchase"
	ProvenanceTidyArchive     Provenance = "tidy_archive"
	ProvenanceLegacyImport    Provenance = "legacy_import"
	ProvenanceOther           Provenance = "other"
)

func ValidProvenance(p Provenance) bool {
	switch p {
	case ProvenanceCDRip, ProvenanceVinylRip, ProvenanceDigitalPurchase, ProvenanceTidyArchive, ProvenanceLegacyImport, ProvenanceOther:
		return true
	default:
		return false
	}
}

type FileSetRole string

const (
	RolePrimary FileSetRole = "primary"
	RoleBackup  FileSetRole = "backup"
	RoleStaging FileSetRole = "staging"
	RoleOther   FileSetRole = "other"
)

func ValidFileSetRole(r FileSetRole) bool {
	switch r {
	case RolePrimary, RoleBackup, RoleStaging, RoleOther:
		return true
	default:
		return false
	}
}

type VerifyStatus string

const (
	VerifyUnverified VerifyStatus = "unverified"
	VerifyVerified   VerifyStatus = "verified"
	VerifyFailed     VerifyStatus = "failed"
)

func ValidVerifyStatus(s VerifyStatus) bool {
	switch s {
	case VerifyUnverified, VerifyVerified, VerifyFailed:
		return true
	default:
		return false
	}
}

type FileRole string

const (
	FileRoleAudio    FileRole = "audio"
	FileRoleCover    FileRole = "cover"
	FileRoleLyrics   FileRole = "lyrics"
	FileRoleBooklet  FileRole = "booklet"
	FileRoleManifest FileRole = "manifest"
	FileRoleOther    FileRole = "other"
)

func ValidFileRole(r FileRole) bool {
	switch r {
	case FileRoleAudio, FileRoleCover, FileRoleLyrics, FileRoleBooklet, FileRoleManifest, FileRoleOther:
		return true
	default:
		return false
	}
}

// Derived R-01 status values.
type DigitizationStatus string

const (
	DigitizationNotRecorded DigitizationStatus = "not_recorded"
	DigitizationDigitized   DigitizationStatus = "digitized"
	DigitizationArchived    DigitizationStatus = "archived"
)

type BackupStatus string

const (
	BackupNoFiles           BackupStatus = "no_files"
	BackupSingleCopyOnly    BackupStatus = "single_copy_only"
	BackupUnverified        BackupStatus = "backed_up_unverified"
	BackupVerified          BackupStatus = "verified_backed_up"
	BackupAttentionRequired BackupStatus = "attention_required"
)

// StorageIndependence reports how much physical independence evidence exists
// between primary and backup file sets.
const (
	StorageIndependenceUnknown                  = "unknown"
	StorageIndependenceSamePhysicalAlias        = "same_physical_alias"
	StorageIndependenceSameFilesystemDevice     = "same_filesystem_device"
	StorageIndependenceDistinctDeviceUnconfirms = "distinct_device_unconfirmed"
)

// PhysicalIdentity mirrors filesystem-level identity evidence captured by
// adapters/localfs so pure derivation rules can reject same-path, symlink, or
// hardlink aliases without performing IO.
type PhysicalIdentity struct {
	RealPath string            `json:"real_path,omitempty"`
	DevID    string            `json:"dev_id,omitempty"`
	DirIno   string            `json:"dir_ino,omitempty"`
	FileIDs  map[string]string `json:"file_ids,omitempty"`
}

type StorageLocation struct {
	ID        string       `json:"id"`
	RootID    string       `json:"root_id"`
	Name      string       `json:"name"`
	Kind      LocationKind `json:"kind"`
	MountHint string       `json:"mount_hint,omitempty"`
	Notes     string       `json:"notes,omitempty"`
	CreatedAt string       `json:"created_at"`
	UpdatedAt string       `json:"updated_at"`
}

type DigitalCopy struct {
	ID               string     `json:"id"`
	CollectionItemID string     `json:"collection_item_id"`
	Provenance       Provenance `json:"provenance"`
	FormatSummary    string     `json:"format_summary,omitempty"`
	AlbumFingerprint string     `json:"album_fingerprint,omitempty"`
	CoverRelPath     string     `json:"cover_rel_path,omitempty"`
	SourceNotes      string     `json:"source_notes,omitempty"`
	CreatedAt        string     `json:"created_at"`
	UpdatedAt        string     `json:"updated_at"`
}

type FileSet struct {
	ID                string       `json:"id"`
	DigitalCopyID     string       `json:"digital_copy_id"`
	StorageLocationID string       `json:"storage_location_id"`
	RelDir            string       `json:"rel_dir"`
	Role              FileSetRole  `json:"role"`
	ManifestSHA256    string       `json:"manifest_sha256,omitempty"`
	VerifyStatus      VerifyStatus `json:"verify_status"`
	LastVerifiedAt    string       `json:"last_verified_at,omitempty"`
	VerifyDetail      string       `json:"verify_detail,omitempty"`
	PhysicalIdentity  string       `json:"physical_identity,omitempty"`
	CreatedAt         string       `json:"created_at"`
	UpdatedAt         string       `json:"updated_at"`
}

type AssetFile struct {
	ID            string   `json:"id"`
	FileSetID     string   `json:"file_set_id"`
	RelPath       string   `json:"rel_path"`
	FileRole      FileRole `json:"file_role"`
	SizeBytes     int64    `json:"size_bytes"`
	SHA256        string   `json:"sha256"`
	PCMSHA256     string   `json:"pcm_sha256,omitempty"`
	StreamInfoMD5 string   `json:"streaminfo_md5,omitempty"`
	DiscNumber    *int     `json:"disc_number,omitempty"`
	TrackNumber   *int     `json:"track_number,omitempty"`
	TrackTitle    string   `json:"track_title,omitempty"`
	CreatedAt     string   `json:"created_at"`
}

type VerifyLog struct {
	ID           string `json:"id"`
	FileSetID    string `json:"file_set_id"`
	Result       string `json:"result"` // passed | failed
	CheckedFiles int    `json:"checked_files"`
	FailedFiles  int    `json:"failed_files"`
	DetailJSON   string `json:"detail_json"`
	VerifiedAt   string `json:"verified_at"`
}

type FileSetSummary struct {
	FileSetID      string       `json:"file_set_id"`
	CopyID         string       `json:"digital_copy_id"`
	RootID         string       `json:"root_id"`
	LocationName   string       `json:"location_name"`
	LocationKind   LocationKind `json:"location_kind"`
	Role           FileSetRole  `json:"role"`
	RelDir         string       `json:"rel_dir"`
	VerifyStatus   VerifyStatus `json:"verify_status"`
	LastVerifiedAt string       `json:"last_verified_at,omitempty"`
	AudioFiles     int          `json:"audio_files"`
	TotalFiles     int          `json:"total_files"`
	TotalBytes     int64        `json:"total_bytes"`
}

type ItemAssetStatus struct {
	ItemID              string             `json:"item_id"`
	ReleaseID           string             `json:"release_id"`
	ReleaseTitle        string             `json:"release_title"`
	ArtistDisplay       string             `json:"artist_display,omitempty"`
	Kind                string             `json:"kind"`
	DigitizationStatus  DigitizationStatus `json:"digitization_status"`
	BackupStatus        BackupStatus       `json:"backup_status"`
	ConsistencyVerified bool               `json:"consistency_verified"`
	StorageIndependence string             `json:"storage_independence"`
	LastVerifiedAt      string             `json:"last_verified_at,omitempty"`
	Playable            bool               `json:"playable"`
	CopyCount           int                `json:"copy_count"`
	FileSetCount        int                `json:"file_set_count"`
	DistinctLocations   int                `json:"distinct_locations"`
	VerifiedLocations   int                `json:"verified_locations"`
	FileSets            []FileSetSummary   `json:"file_sets,omitempty"`
}

type LibraryAssetSummary struct {
	TotalItems         int `json:"total_items"`
	Digitized          int `json:"digitized"`
	Archived           int `json:"archived"`
	NotRecorded        int `json:"not_recorded"`
	Playable           int `json:"playable"`
	VerifiedBackedUp   int `json:"verified_backed_up"`
	BackedUpUnverified int `json:"backed_up_unverified"`
	SingleCopyOnly     int `json:"single_copy_only"`
	AttentionRequired  int `json:"attention_required"`
	NoFiles            int `json:"no_files"`
}

// FileSetAggregate pairs a FileSet with pre-aggregated file counts/size so
// list endpoints can derive R-01 statuses without loading every asset_files row.
type FileSetAggregate struct {
	FileSet    FileSet
	AudioFiles int
	TotalFiles int
	TotalBytes int64
}

// BackupCoveragePair records that BackupFileSetID (verified backup on a
// different storage location) contains every file in PrimaryFileSetID with
// matching size_bytes and case-insensitive non-empty sha256.
type BackupCoveragePair struct {
	PrimaryFileSetID string
	BackupFileSetID  string
}
