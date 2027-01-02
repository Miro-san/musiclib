// Package tidy implements MusicLib's deterministic staging/cleanup planning,
// manifest, WAL entry, and processed-fingerprint models aligned with
// docs/FILE-STANDARD.md. It never accesses SQLite, internal/app or
// internal/storage.
package tidy

// Schema versions for deterministic JSON artifacts.
const (
	PlanSchemaVersion     = "tidy_plan/v1"
	ManifestSchemaVersion = "tidy_manifest/v1"
)

// Album statuses inside a TidyPlan.
const (
	AlbumStatusReady            = "ready"
	AlbumStatusNeedsDecision    = "needs_decision"
	AlbumStatusBlocked          = "blocked"
	AlbumStatusAlreadyProcessed = "already_processed"
)

// Overall plan statuses.
const (
	PlanStatusReady   = "ready_for_apply"
	PlanStatusBlocked = "blocked"
	PlanStatusNoOp    = "nothing_to_apply"
)

// DecisionOverrides captures explicit human overrides passed to `tidy plan`.
type DecisionOverrides struct {
	Year         int      `json:"year,omitempty"`
	YearUnknown  bool     `json:"year_unknown,omitempty"`
	AlbumArtist  string   `json:"album_artist,omitempty"`
	Album        string   `json:"album,omitempty"`
	AcceptLookup bool     `json:"accept_lookup,omitempty"`
	StripPrivacy bool     `json:"strip_privacy,omitempty"`
	NoEmbedCover bool     `json:"no_embed_cover,omitempty"`
	SplitCUE     bool     `json:"split_cue,omitempty"`
	OrphanPolicy string   `json:"orphan_policy,omitempty"` // "" | "booklet" | "skip"
	AllowWarn    []string `json:"allow_warn,omitempty"`    // e.g. ["H-108"]
}

// CollectionIntent expresses explicit human ledger intent (K1/K2/K3).
// Default (zero value) does NOT create any collection_items row.
type CollectionIntent struct {
	Claim        bool   `json:"claim,omitempty"`
	Kind         string `json:"kind,omitempty"`           // "physical" | "digital"
	AttachItemID string `json:"attach_item_id,omitempty"` // existing collection_item ID (K2)
	Repertoire   string `json:"repertoire,omitempty"`     // "" (default "pop") | "classical"
	Reason       string `json:"reason,omitempty"`
	DecidedBy    string `json:"decided_by,omitempty"`
}

// TagChanges lists only whitelisted tag values to write onto staged copies.
// Nil pointers leave existing tags untouched.
type TagChanges struct {
	Title              *string  `json:"title,omitempty"`
	Artist             *string  `json:"artist,omitempty"`
	AlbumArtist        *string  `json:"album_artist,omitempty"`
	Album              *string  `json:"album,omitempty"`
	Date               *string  `json:"date,omitempty"`
	TrackNumber        *int     `json:"track_number,omitempty"`
	TrackTotal         *int     `json:"track_total,omitempty"`
	DiscNumber         *int     `json:"disc_number,omitempty"`
	DiscTotal          *int     `json:"disc_total,omitempty"`
	Compilation        *bool    `json:"compilation,omitempty"`
	DeleteKeys         []string `json:"delete_keys,omitempty"`
	DeletePrivacyAtoms []string `json:"delete_privacy_atoms,omitempty"`
}

func (t TagChanges) IsEmpty() bool {
	return t.Title == nil &&
		t.Artist == nil &&
		t.AlbumArtist == nil &&
		t.Album == nil &&
		t.Date == nil &&
		t.TrackNumber == nil &&
		t.TrackTotal == nil &&
		t.DiscNumber == nil &&
		t.DiscTotal == nil &&
		t.Compilation == nil &&
		len(t.DeleteKeys) == 0 &&
		len(t.DeletePrivacyAtoms) == 0
}

// TrackPlan describes the planned cleanup and destination for one audio file.
type TrackPlan struct {
	SourceFileName      string     `json:"source_file_name"`
	SourceRelPath       string     `json:"source_rel_path"`
	SourceSizeBytes     int64      `json:"source_size_bytes"`
	SourceSHA256        string     `json:"source_sha256"`
	SourceStreamInfoMD5 string     `json:"source_streaminfo_md5,omitempty"`
	TargetRelPath       string     `json:"target_rel_path"`      // relative to target album dir
	TargetFullRelPath   string     `json:"target_full_rel_path"` // relative to archive root
	DiscNumber          int        `json:"disc_number"`
	TrackNumber         int        `json:"track_number"`
	TrackTitle          string     `json:"track_title,omitempty"`
	TagPatch            TagChanges `json:"tag_patch"`
	StripFLACTrailing   bool       `json:"strip_flac_trailing,omitempty"`
	ResizeEmbedCover    bool       `json:"resize_embed_cover,omitempty"`
	EmbedExternalCover  bool       `json:"embed_external_cover,omitempty"`
	StartSample         int64      `json:"start_sample,omitempty"`
	EndSample           int64      `json:"end_sample,omitempty"`
	TagDiff             []string   `json:"tag_diff,omitempty"`
}

// CoverPlan describes how external cover.jpg is produced.
type CoverPlan struct {
	Action          string   `json:"action"` // "copy_best" | "extract_embedded" | "none"
	SourceFileName  string   `json:"source_file_name,omitempty"`
	SourceRelPath   string   `json:"source_rel_path,omitempty"`
	SourceSizeBytes int64    `json:"source_size_bytes,omitempty"`
	SourceSHA256    string   `json:"source_sha256,omitempty"`
	SourceTrackName string   `json:"source_track_name,omitempty"`
	TargetRelPath   string   `json:"target_rel_path,omitempty"` // "cover.jpg"
	DroppedCovers   []string `json:"dropped_covers,omitempty"`
}

// SidecarPlan describes how a non-audio, non-cover file is handled.
type SidecarPlan struct {
	SourceFileName  string `json:"source_file_name"`
	SourceRelPath   string `json:"source_rel_path"`
	SourceSizeBytes int64  `json:"source_size_bytes,omitempty"`
	SourceSHA256    string `json:"source_sha256,omitempty"`
	Action          string `json:"action"` // "same_dir_lrc" | "booklet" | "ignore" | "skip"
	TargetRelPath   string `json:"target_rel_path,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

// CueSourceAudio records one whole-disc image file bound to a CUE split plan.
type CueSourceAudio struct {
	RelPath       string `json:"rel_path"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256"`
	SampleRate    int    `json:"sample_rate"`
	Channels      int    `json:"channels"`
	BitsPerSample int    `json:"bits_per_sample"`
	TotalSamples  int64  `json:"total_samples"`
}

// CueSplitPlan binds the approved CUE sheet and source image metadata into
// tidy_plan/v1 and request_hash.
type CueSplitPlan struct {
	CueRelPath          string           `json:"cue_rel_path"`
	CueSHA256           string           `json:"cue_sha256"`
	SourceFiles         []CueSourceAudio `json:"source_files"`
	IncludeTrack1Pregap bool             `json:"include_track1_pregap"`
}

// PendingRipHint is an informational read-only suggestion pointing to an
// active unripped physical collection item that matches a candidate album.
// It never affects plan.Status, write intent, or RequestHash.
type PendingRipHint struct {
	ItemID        string `json:"item_id"`
	ReleaseID     string `json:"release_id,omitempty"`
	ArtistDisplay string `json:"artist_display,omitempty"`
	Title         string `json:"title"`
	Format        string `json:"format,omitempty"`
}

// AlbumPlan is the deterministic cleanup plan for one album directory.
type AlbumPlan struct {
	Index             int              `json:"index"`
	SourceAbsDir      string           `json:"source_abs_dir"`
	SourceRootID      string           `json:"source_root_id"`
	SourceRelPath     string           `json:"source_rel_path"`
	AlbumFingerprint  string           `json:"album_fingerprint"`
	Status            string           `json:"status"` // ready | needs_decision | blocked | already_processed
	Profile           string           `json:"profile"`
	AlbumArtist       string           `json:"album_artist"`
	AlbumTitle        string           `json:"album_title"`
	RawAlbumTitle     string           `json:"raw_album_title,omitempty"`
	Year              int              `json:"year,omitempty"`
	YearUnknown       bool             `json:"year_unknown,omitempty"`
	IsCompilation     bool             `json:"is_compilation,omitempty"`
	IsMultiDisc       bool             `json:"is_multi_disc,omitempty"`
	TargetAlbumRelDir string           `json:"target_album_rel_dir"`
	RegisterOnly      bool             `json:"register_only,omitempty"`
	CueSplit          *CueSplitPlan    `json:"cue_split,omitempty"`
	Blockers          []string         `json:"blockers,omitempty"`
	PendingDecisions  []string         `json:"pending_decisions,omitempty"`
	ApprovedWarnings  []string         `json:"approved_warnings,omitempty"`
	PendingRipHints   []PendingRipHint `json:"pending_rip_hints,omitempty"`
	Tracks            []TrackPlan      `json:"tracks"`
	Cover             CoverPlan        `json:"cover"`
	Sidecars          []SidecarPlan    `json:"sidecars,omitempty"`
}

// TidyPlan is the reviewable tidy_plan/v1 document.
type TidyPlan struct {
	SchemaVersion    string            `json:"schema_version"`
	GeneratedAt      string            `json:"generated_at"`
	Status           string            `json:"status"` // ready_for_apply | blocked | nothing_to_apply
	ConfigHash       string            `json:"config_hash"`
	MaxEmbedCoverPx  int               `json:"max_embed_cover_px"`
	MaxSegmentBytes  int               `json:"max_segment_bytes"`
	ToolVersions     map[string]string `json:"tool_versions"`
	ArchiveRootID    string            `json:"archive_root_id"`
	ArchiveRootDir   string            `json:"archive_root_dir"`
	StagingRootDir   string            `json:"staging_root_dir,omitempty"`
	Overrides        DecisionOverrides `json:"overrides"`
	CollectionIntent CollectionIntent  `json:"collection_intent"`
	Albums           []AlbumPlan       `json:"albums"`
	RequestHash      string            `json:"request_hash"`
}

// ManifestArtifact records one final output file inside tidy-manifest.json.
type ManifestArtifact struct {
	RelPath       string `json:"rel_path"`
	Role          string `json:"role"` // audio | cover | lyrics | booklet
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256"`
	PCMSHA256     string `json:"pcm_sha256,omitempty"`
	StreamInfoMD5 string `json:"streaminfo_md5,omitempty"`
	DiscNumber    *int   `json:"disc_number,omitempty"`
	TrackNumber   *int   `json:"track_number,omitempty"`
	TrackTitle    string `json:"track_title,omitempty"`
}

// TidyManifest is written into every archived album directory as tidy-manifest.json.
type TidyManifest struct {
	SchemaVersion    string             `json:"schema_version"`
	RequestHash      string             `json:"request_hash"`
	ConfigHash       string             `json:"config_hash"`
	ToolVersions     map[string]string  `json:"tool_versions"`
	CompletedAt      string             `json:"completed_at"`
	AlbumFingerprint string             `json:"album_fingerprint"`
	ArchiveRootID    string             `json:"archive_root_id"`
	TargetRelDir     string             `json:"target_rel_dir"`
	AlbumArtist      string             `json:"album_artist"`
	AlbumTitle       string             `json:"album_title"`
	Year             int                `json:"year,omitempty"`
	YearUnknown      bool               `json:"year_unknown,omitempty"`
	CoverRelPath     string             `json:"cover_rel_path,omitempty"`
	DroppedCovers    []string           `json:"dropped_covers,omitempty"`
	ApprovedWarnings []string           `json:"approved_warnings,omitempty"`
	CollectionIntent CollectionIntent   `json:"collection_intent"`
	Artifacts        []ManifestArtifact `json:"artifacts"`
}

// WALEntry is one line in the two-phase crash-recovery JSONL log.
type WALEntry struct {
	ManifestSHA256   string           `json:"manifest_sha256,omitempty"`
	Timestamp        string           `json:"timestamp"`
	RequestHash      string           `json:"request_hash"`
	AlbumIndex       int              `json:"album_index"`
	Step             string           `json:"step"`  // stage_and_clean | verify | atomic_commit | ledger_and_asset | processed_record
	Phase            string           `json:"phase"` // intent | done | failed
	StageDir         string           `json:"stage_dir,omitempty"`
	TargetDir        string           `json:"target_dir,omitempty"`
	TargetRelDir     string           `json:"target_rel_dir,omitempty"`
	ArchiveRootID    string           `json:"archive_root_id,omitempty"`
	AlbumFingerprint string           `json:"album_fingerprint,omitempty"`
	CollectionIntent CollectionIntent `json:"collection_intent,omitempty"`
	AlbumArtist      string           `json:"album_artist,omitempty"`
	AlbumTitle       string           `json:"album_title,omitempty"`
	Year             int              `json:"year,omitempty"`
	YearUnknown      bool             `json:"year_unknown,omitempty"`
	Detail           string           `json:"detail,omitempty"`
}

// ProcessedRecord records a completed album fingerprint (replaces --move-processed, K9).
type ProcessedRecord struct {
	AlbumFingerprint string           `json:"album_fingerprint"`
	RequestHash      string           `json:"request_hash"`
	SourceRootID     string           `json:"source_root_id"`
	SourceRelPath    string           `json:"source_rel_path"`
	ArchiveRootID    string           `json:"archive_root_id"`
	ArchiveRootDir   string           `json:"archive_root_dir,omitempty"`
	TargetRelDir     string           `json:"target_rel_dir"`
	LedgerCompleted  bool             `json:"ledger_completed,omitempty"`
	CollectionIntent CollectionIntent `json:"collection_intent,omitempty"`
	CompletedAt      string           `json:"completed_at"`
}
