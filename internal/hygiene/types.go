// Package hygiene implements MusicLib's pure tidy/doctor rule engine
// (H-001..H-011, H-101..H-109), doctor/v1 report models, and deterministic
// album fingerprinting. It performs ZERO filesystem IO, database access,
// network calls or external process execution (enforced by
// TestHygieneImportBoundaries).
package hygiene

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"golang.org/x/text/unicode/norm"

	"github.com/Miro-san/musiclib/internal/core"
)

// SchemaVersion identifies the doctor JSON report schema.
const SchemaVersion = "doctor/v1"

// Finding severity levels.
const (
	SeverityInfo  = "info"
	SeverityWarn  = "warn"
	SeverityError = "error"
)

// Rule IDs documented in docs/FILE-STANDARD.md.
const (
	RuleSystemJunk       = "H-001"
	RuleFileNameSanitize = "H-002"
	RuleFillTotals       = "H-003"
	RuleDedupCovers      = "H-004"
	RuleExtractCover     = "H-005"
	RuleResizeCover      = "H-006"
	RuleYUVJ444PInfo     = "H-007"
	RuleSidecarLRC       = "H-008"
	RuleBookletAttach    = "H-009"
	RuleFLACTrailingData = "H-010"
	RuleMetadataJunk     = "H-011"

	RuleAudioCorrupt     = "H-101"
	RuleTrackSequenceGap = "H-102"
	RuleMissingMetadata  = "H-103"
	RuleTagConflict      = "H-104"
	RuleSingleFileImage  = "H-105"
	RuleUnknownFile      = "H-106"
	RuleUnsafeOrCollide  = "H-107"
	RuleSuspectQuality   = "H-108"
	RulePrivacyMetadata  = "H-109"
)

// JunkTagMatch records one deterministic Tier-2 metadata junk match (H-011).
type JunkTagMatch struct {
	RawKey   string `json:"raw_key"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

// LogicalRef identifies a path relative to a configured logical storage root.
type LogicalRef struct {
	RootID  string `json:"root_id"`
	RelPath string `json:"rel_path"`
}

// Config configures pure hygiene evaluation defaults.
type Config struct {
	Profile            string `json:"profile"`
	MaxEmbeddedCoverPx int    `json:"max_embedded_cover_px"`
	MaxSegmentBytes    int    `json:"max_segment_bytes"`
	// SanitizeFileName reuses archive.SanitizeFileName via callback so
	// internal/hygiene never imports internal/branches or duplicates rules.
	SanitizeFileName func(name string, maxBytes int) (sanitized string, changed bool, reasons []string) `json:"-"`
}

// DefaultConfig returns the approved v1 pop defaults from FILE-STANDARD.md.
func DefaultConfig() Config {
	return Config{
		Profile:            "pop",
		MaxEmbeddedCoverPx: 800,
		MaxSegmentBytes:    255,
	}
}

// ConfigHash computes the deterministic SHA-256 hash of effective config values.
func ConfigHash(cfg Config) string {
	b, err := json.Marshal(cfg)
	if err != nil {
		return "sha256:error"
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// CoverInfo summarizes an embedded or external cover image.
type CoverInfo struct {
	MIMEType    string `json:"mime_type,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	SizeBytes   int64  `json:"size_bytes"`
	Progressive bool   `json:"progressive,omitempty"`
	PixelFormat string `json:"pixel_format,omitempty"`
}

// TrackInput is the pure snapshot of one audio file evaluated by hygiene rules.
type TrackInput struct {
	FileName            string
	RelPath             string
	Ext                 string
	SizeBytes           int64
	SHA256              string
	Tags                core.Tags
	RawTags             map[string]string
	HasRawTrack         bool
	RawTrackNum         int
	RawTrackTotal       int
	HasRawDisc          bool
	RawDiscNum          int
	RawDiscTotal        int
	Compilation         bool
	StreamInfoMD5       string
	RawDetail           string
	EmbeddedCovers      []CoverInfo
	PrivacyAtoms        []string
	ProbeError          string
	FormatMismatchError string
	DecodeError         string
	FLACCheckError      string
	// FLACLeadingTag / FLACTrailingData are set ONLY after decoded raw PCM MD5
	// has been verified bit-for-bit equal to a non-zero FLAC STREAMINFO MD5.
	FLACLeadingTag     string
	FLACTrailingData   string
	FLACTrailingDetail string
	// Quality* fields record lossless authenticity anomalies (H-108).
	QualitySuspectReason string
	QualityCutoffHz      int
	QualityDropDB        float64
	QualityDetailTech    string
}

// CoverFileInput describes one external cover file in an album directory.
type CoverFileInput struct {
	FileName string
	RelPath  string
	SHA256   string
	Info     CoverInfo
}

// EntryInput describes one non-audio, non-cover entry in an album directory.
type EntryInput struct {
	FileName  string
	RelPath   string
	IsSymlink bool
	IsDir     bool
	IsRegular bool
	SizeBytes int64
	SHA256    string
}

// LookupSuggestion holds read-only external metadata suggestions attached by
// app orchestration (internal/hygiene itself never performs network IO).
type LookupSuggestion struct {
	Provider       string `json:"provider"`
	Status         string `json:"status"` // unique | ambiguous | not_found
	ArtistName     string `json:"artist_name,omitempty"`
	AlbumName      string `json:"album_name,omitempty"`
	ReleaseYear    int    `json:"release_year,omitempty"`
	TrackCount     int    `json:"track_count,omitempty"`
	CollectionID   int64  `json:"collection_id,omitempty"`
	MBID           string `json:"mbid,omitempty"`
	Country        string `json:"country,omitempty"`
	FromCache      bool   `json:"from_cache,omitempty"`
	CandidateCount int    `json:"candidate_count,omitempty"`
	EvidenceJSON   string `json:"evidence_json,omitempty"`
}

// AlbumInput is the pure snapshot of one album directory.
type AlbumInput struct {
	AlbumRef LogicalRef
	Tracks   []TrackInput
	Covers   []CoverFileInput
	Entries  []EntryInput
	Lookup   *LookupSuggestion
}

// Finding is one actionable diagnostic produced by a hygiene rule.
type Finding struct {
	RuleID       string            `json:"rule_id"`
	Severity     string            `json:"severity"` // info | warn | error
	AutoFix      bool              `json:"auto_fix"`
	FileRelPath  string            `json:"file_rel_path,omitempty"`
	MessageUser  string            `json:"message_user"`
	DetailTech   string            `json:"detail_tech,omitempty"`
	SuggestedFix map[string]string `json:"suggested_fix,omitempty"`
}

// AlbumReport holds the findings for one evaluated album.
type AlbumReport struct {
	AlbumRef         LogicalRef        `json:"album_ref"`
	AlbumFingerprint string            `json:"album_fingerprint"`
	TrackCount       int               `json:"track_count"`
	Lookup           *LookupSuggestion `json:"lookup,omitempty"`
	Findings         []Finding         `json:"findings"`
}

// ReportSummary aggregates counts across root and album findings.
type ReportSummary struct {
	Albums        int `json:"albums"`
	Tracks        int `json:"tracks"`
	Errors        int `json:"errors"`
	Warnings      int `json:"warnings"`
	AutoFixable   int `json:"auto_fixable"`
	NeedsDecision int `json:"needs_decision"`
	Info          int `json:"info"`
}

// Report is the doctor/v1 structured report.
type Report struct {
	SchemaVersion string            `json:"schema_version"`
	GeneratedAt   string            `json:"generated_at"`
	ConfigHash    string            `json:"config_hash"`
	ToolVersions  map[string]string `json:"tool_versions"`
	RootRef       LogicalRef        `json:"root_ref"`
	Summary       ReportSummary     `json:"summary"`
	RootFindings  []Finding         `json:"root_findings,omitempty"`
	Albums        []AlbumReport     `json:"albums"`
}

type fingerprintEntry struct {
	RelPath   string `json:"rel_path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// ComputeAlbumFingerprint hashes the sorted canonical JSON list of
// {rel_path, size_bytes, sha256} for all audio tracks in an album. Any add,
// remove, rename, size change or content change produces a new fingerprint.
func ComputeAlbumFingerprint(tracks []TrackInput) string {
	entries := make([]fingerprintEntry, 0, len(tracks))
	for _, tr := range tracks {
		rel := tr.RelPath
		if rel == "" {
			rel = tr.FileName
		}
		rel = norm.NFC.String(rel)
		entries = append(entries, fingerprintEntry{
			RelPath:   rel,
			SizeBytes: tr.SizeBytes,
			SHA256:    tr.SHA256,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].RelPath < entries[j].RelPath
	})
	b, _ := json.Marshal(entries)
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
