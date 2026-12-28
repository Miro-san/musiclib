// Package archive implements Branch B1 (digital archive organization) rules:
// deterministic proposal building, naming templates, target-path collision
// detection, planned tag-write previews, Chinese review wording and request
// hashing. It relies on internal/core for pure identity matching and scan
// types, and never writes to the database or modifies source files.
package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/core"
)

// ProposalSchemaVersion identifies the proposal JSON shape. Bump when the
// structure or request-hash inputs change.
const ProposalSchemaVersion = "proposal/v1"

// Sentinel errors let the CLI map failures to stable exit codes without
// matching error text.
var (
	// ErrInvalidTemplate marks a malformed naming template (CLI usage error).
	ErrInvalidTemplate = errors.New("naming template 无效")
	// ErrInvalidChooseRelease marks an invalid --choose-release selection.
	ErrInvalidChooseRelease = errors.New("choose-release 选择无效")
	// ErrMissingFileHash marks a proposal built without source SHA-256 data.
	ErrMissingFileHash = errors.New("缺少源文件 SHA-256")
)

// matchedViaCN localizes the catalog matching method for review summaries.
func matchedViaCN(via string) string {
	switch via {
	case "canonical_name":
		return "规范名"
	case "alias":
		return "别名"
	case "":
		return "未知"
	default:
		return via
	}
}

// releaseStatusCN localizes catalog release statuses for review summaries.
func releaseStatusCN(status string) string {
	switch status {
	case "confirmed":
		return "已确认"
	case "pending_confirmation":
		return "待确认（pending_confirmation）"
	case "":
		return "未标注"
	default:
		return status
	}
}

// DefaultNamingTemplate is the approved Q-B first-version layout draft.
const DefaultNamingTemplate = "{artist}/{year} - {album}/{track:02} - {title}.{ext}"

// ProposalStatus is the review status of an identity or track.
type ProposalStatus string

const (
	StatusConfirmed    ProposalStatus = "confirmed"
	StatusNewCandidate ProposalStatus = "new_candidate"
	StatusNeedsReview  ProposalStatus = "needs_review"
)

// proposalStatusFromIdentity explicitly maps core.IdentityStatus to
// archive.ProposalStatus so the two packages never rely on accidental string
// identity. Unknown values fail closed with a panic.
func proposalStatusFromIdentity(s core.IdentityStatus) ProposalStatus {
	switch s {
	case core.IdentityConfirmed:
		return StatusConfirmed
	case core.IdentityNewCandidate:
		return StatusNewCandidate
	case core.IdentityNeedsReview:
		return StatusNeedsReview
	default:
		panic(fmt.Sprintf("archive: unknown core.IdentityStatus %q", s))
	}
}

// Overall proposal statuses.
const (
	ProposalReady       = "ready_for_approval"
	ProposalNeedsReview = "needs_review"
)

// NamingOptions configures target-path rendering (Q-B draft defaults; D3–D5
// are still pending Copilot confirmation and may change).
type NamingOptions struct {
	Template      string
	UnknownText   string
	UnknownNumber string
}

// DefaultNamingOptions returns the first-version Q-B defaults.
func DefaultNamingOptions() NamingOptions {
	return NamingOptions{
		Template:      DefaultNamingTemplate,
		UnknownText:   "Unknown",
		UnknownNumber: "00",
	}
}

// ProposalInput is everything BuildProposal needs. It is read-only input data
// gathered by callers (scan result, file hashes, existing targets).
type ProposalInput struct {
	Album core.AlbumCandidate
	// FileHashes maps full file path -> lowercase hex SHA-256. Every track and
	// every cover must be present.
	FileHashes map[string]string
	// ArchiveRoot is the configured archive root (informational; targets are
	// always relative to it).
	ArchiveRoot string
	// ExistingTargets lists relative target paths already present under
	// ArchiveRoot (collision detection; never overwritten).
	ExistingTargets []string
	// ChooseReleaseID lets a human explicitly select one of the album-level
	// release candidates (from ReleaseIdentity.Matches). The choice is
	// recorded in the proposal and changes request_hash. It never requires
	// editing the original audio tags. Empty means no manual choice.
	ChooseReleaseID string
	// ChooseReason explains a manual release selection (REQUIRED when the local
	// year differs from the chosen candidate's release_year, Issue #30).
	ChooseReason string
	// NewReleaseEdition explicitly records that these files represent a new
	// pending_confirmation edition even when matching candidates exist (#30).
	NewReleaseEdition bool
	// PartialBatchNote documents an intentional partial-disc or partial-track
	// batch import (Issue #31); recorded in CompletenessNote and request_hash.
	PartialBatchNote string
	Options          NamingOptions
}

// SourceFile is one file the proposal will read from (never modify).
type SourceFile struct {
	FileName  string `json:"file_name"`
	Kind      string `json:"kind"` // "audio" | "cover"
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// TagWrite is one planned tag write for the archive copy (Q-C whitelist).
type TagWrite struct {
	Field        string `json:"field"` // Title | Artist | Album | Track | Date
	PlannedValue string `json:"planned_value"`
	Present      bool   `json:"present"`
}

// ArtistIdentity describes how the album artist was resolved.
type ArtistIdentity struct {
	Status          ProposalStatus     `json:"status"`
	TagValue        string             `json:"tag_value"`
	EffectiveName   string             `json:"effective_name"`
	MatchedID       string             `json:"matched_id,omitempty"`
	DisplayNameUsed bool               `json:"display_name_used"`
	Matches         []core.ArtistMatch `json:"matches,omitempty"`
	Basis           []string           `json:"basis"`
}

// ReleaseSelection records an explicit human choice of a release candidate.
// It is part of the proposal content and therefore bound to request_hash:
// changing the chosen release changes the hash and requires fresh approval.
type ReleaseSelection struct {
	Mode           string   `json:"mode"` // "manual" | "new_edition"
	ReleaseID      string   `json:"release_id,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	CandidateCount int      `json:"candidate_count"`
	Basis          []string `json:"basis"`
}

// ReleaseIdentity describes how the album release was resolved. Matches
// always lists album-level title+artist candidates; Status is confirmed only
// when a single candidate also has consistent version evidence (local year
// equals its release_year and it is not pending confirmation), or when a
// human explicitly selected a candidate via ProposalInput.ChooseReleaseID
// (recorded in Selection). Otherwise the status stays needs_review with
// candidates and reasons kept for a human.
type ReleaseIdentity struct {
	Status    ProposalStatus      `json:"status"`
	Title     string              `json:"title"`
	MatchedID string              `json:"matched_id,omitempty"`
	Matches   []core.ReleaseMatch `json:"matches,omitempty"`
	Selection *ReleaseSelection   `json:"selection,omitempty"`
	Basis     []string            `json:"basis"`
}

// AlbumIdentity is the album-level identity summary.
type AlbumIdentity struct {
	Status           ProposalStatus  `json:"status"`
	ArtistTag        string          `json:"artist_tag"`
	AlbumArtist      string          `json:"album_artist_tag"`
	AlbumTag         string          `json:"album_tag"`
	DateTag          string          `json:"date_tag"`
	Year             string          `json:"year"`
	CatalogNumber    string          `json:"catalog_number,omitempty"`
	CompletenessNote string          `json:"completeness_note,omitempty"`
	Artist           ArtistIdentity  `json:"artist"`
	Release          ReleaseIdentity `json:"release"`
}

// TrackIdentity is the per-track identity basis.
type TrackIdentity struct {
	Artist     string   `json:"artist"`
	Album      string   `json:"album"`
	Title      string   `json:"title"`
	Track      string   `json:"track"`
	TrackTotal string   `json:"track_total,omitempty"`
	Disc       string   `json:"disc,omitempty"`
	DiscTotal  string   `json:"disc_total,omitempty"`
	Date       string   `json:"date"`
	Basis      []string `json:"basis"`
}

// Conflict is a blocking target-path conflict.
type Conflict struct {
	TrackFileName string `json:"track_file_name"`
	TargetPath    string `json:"target_path"`
	Reason        string `json:"reason"`
}

// PendingQuestion is something a human must decide before approval. An empty
// TrackFileName means album-level.
type PendingQuestion struct {
	TrackFileName string `json:"track_file_name,omitempty"`
	Question      string `json:"question"`
}

// TrackProposal is the proposal for one audio file.
type TrackProposal struct {
	FileName         string          `json:"file_name"`
	SizeBytes        int64           `json:"size_bytes"`
	SourceSHA256     string          `json:"source_sha256"`
	Status           ProposalStatus  `json:"status"`
	MissingFields    []core.TagField `json:"missing_fields,omitempty"`
	ProbeError       string          `json:"probe_error,omitempty"`
	Identity         TrackIdentity   `json:"identity"`
	TargetPath       string          `json:"target_path"`
	TagWrites        []TagWrite      `json:"tag_writes"`
	PreservedTagKeys []string        `json:"preserved_tag_keys"`
	PendingQuestions []string        `json:"pending_questions,omitempty"`
}

// Proposal is the single reviewable JSON object (Q-F). It is produced without
// any database write, file copy or tag modification.
type Proposal struct {
	SchemaVersion    string             `json:"schema_version"`
	ProposalID       string             `json:"proposal_id"`
	RequestHash      string             `json:"request_hash"`
	AlbumDir         string             `json:"album_dir"`
	ArchiveRoot      string             `json:"archive_root,omitempty"`
	Status           string             `json:"status"`
	Identity         AlbumIdentity      `json:"identity"`
	NamingTemplate   string             `json:"naming_template"`
	Sources          []SourceFile       `json:"sources"`
	Tracks           []TrackProposal    `json:"tracks"`
	SkippedFiles     []core.SkippedFile `json:"skipped_files,omitempty"`
	Conflicts        []Conflict         `json:"conflicts"`
	PendingQuestions []PendingQuestion  `json:"pending_questions"`
}

// whitelistKeys are no longer defined here: alias coverage now lives in
// scan.go's tagFieldAliases so NormalizeTags and preserved-tag filtering share
// one source of truth (PR #6 review P2).

// BuildProposal builds a deterministic review proposal from a scan result.
// It never writes to the catalog, never touches files. An error is returned
// only for configuration/input problems (bad template, missing file hash);
// review problems (missing tags, ambiguities, conflicts) become statuses,
// conflicts and pending questions inside the returned proposal.
func BuildProposal(ctx context.Context, in ProposalInput, catalog core.CatalogReader) (Proposal, error) {
	if catalog == nil {
		return Proposal{}, errors.New("proposal: catalog reader is nil")
	}
	opts := in.Options
	if opts.Template == "" {
		opts.Template = DefaultNamingTemplate
	}
	if opts.UnknownText == "" {
		opts.UnknownText = "Unknown"
	}
	if opts.UnknownNumber == "" {
		opts.UnknownNumber = "00"
	}
	if err := validateTemplate(opts.Template, opts); err != nil {
		return Proposal{}, fmt.Errorf("%w: %v", ErrInvalidTemplate, err)
	}

	// Album-level tags: deterministic mode over track tags.
	var artistVals, albumVals, dateVals, aaVals, catVals []string
	for _, tr := range in.Album.Tracks {
		if tr.Tags.Artist != "" {
			artistVals = append(artistVals, tr.Tags.Artist)
		}
		if tr.Tags.Album != "" {
			albumVals = append(albumVals, tr.Tags.Album)
		}
		if tr.Tags.Date != "" {
			dateVals = append(dateVals, tr.Tags.Date)
		}
		if tr.Tags.AlbumArtist != "" {
			aaVals = append(aaVals, tr.Tags.AlbumArtist)
		}
		if tr.Tags.CatalogNumber != "" {
			catVals = append(catVals, tr.Tags.CatalogNumber)
		}
	}
	artistTag, artistDistinct := modeValue(artistVals)
	albumTag, albumDistinct := modeValue(albumVals)
	dateTag, dateDistinct := modeValue(dateVals)
	aaTag, _ := modeValue(aaVals)
	catTag, catDistinct := modeValue(catVals)
	year := core.ExtractYear(dateTag)

	var p Proposal
	p.SchemaVersion = ProposalSchemaVersion
	p.AlbumDir = in.Album.Dir
	p.ArchiveRoot = in.ArchiveRoot
	p.NamingTemplate = opts.Template
	p.Status = ProposalReady
	p.Conflicts = []Conflict{}
	p.PendingQuestions = []PendingQuestion{}
	p.Tracks = []TrackProposal{}
	p.SkippedFiles = append([]core.SkippedFile(nil), in.Album.Skipped...)
	sort.SliceStable(p.SkippedFiles, func(i, j int) bool { return p.SkippedFiles[i].FileName < p.SkippedFiles[j].FileName })

	albumQuestions := []string{}
	if len(artistDistinct) > 1 {
		albumQuestions = append(albumQuestions, fmt.Sprintf("多首曲目的 Artist 标签不一致（%s）；请确认以哪一个为准", strings.Join(artistDistinct, " / ")))
	}
	if len(albumDistinct) > 1 {
		albumQuestions = append(albumQuestions, fmt.Sprintf("多首曲目的 Album 标签不一致（%s）；请确认专辑名", strings.Join(albumDistinct, " / ")))
	}
	if len(dateDistinct) > 1 {
		albumQuestions = append(albumQuestions, fmt.Sprintf("多首曲目的 Date 标签不一致（%s）；请确认发行日期", strings.Join(dateDistinct, " / ")))
	}
	if len(catDistinct) > 1 {
		albumQuestions = append(albumQuestions, fmt.Sprintf("多首曲目的目录号不一致（%s）；请确认版次目录号", strings.Join(catDistinct, " / ")))
	}

	// Issue #31: multi-disc and track completeness checks (only reports gaps
	// when totals are explicitly stated in tags; otherwise marks unknown).
	completenessNote, completenessQs := checkDiscAndTrackCompleteness(in.Album.Tracks, opts.Template, in.PartialBatchNote)
	albumQuestions = append(albumQuestions, completenessQs...)

	// Artist identity (delegated to pure core rules; localized wording here).
	artistRes, err := core.ResolveArtist(ctx, artistTag, catalog)
	if err != nil {
		return Proposal{}, fmt.Errorf("proposal: %w", err)
	}
	artistID := ArtistIdentity{
		Status:          proposalStatusFromIdentity(artistRes.Status),
		TagValue:        artistRes.TagValue,
		EffectiveName:   artistRes.EffectiveName,
		MatchedID:       artistRes.MatchedID,
		DisplayNameUsed: artistRes.DisplayNameUsed,
		Matches:         artistRes.Matches,
		Basis:           []string{},
	}
	switch {
	case artistTag == "":
		artistID.EffectiveName = opts.UnknownText
		artistID.Basis = append(artistID.Basis, "本地标签无 Artist，无法查目录库")
		albumQuestions = append(albumQuestions, "缺少 Artist 标签，无法识别歌手；请补充标签后重新 plan")
	case len(artistRes.Matches) == 0:
		artistID.Basis = append(artistID.Basis, "本地标签 Artist="+artistTag+"；目录库无匹配歌手 → 待新建候选（不自动确认）")
	case len(artistRes.Matches) == 1:
		m := artistRes.Matches[0]
		artistID.Basis = append(artistID.Basis, "本地标签 Artist="+artistTag+" 匹配已有歌手 "+m.ID+"（方式："+matchedViaCN(m.MatchedVia)+"）")
		if artistRes.DisplayNameUsed {
			artistID.Basis = append(artistID.Basis, "目标路径使用显示名："+m.DisplayName)
		}
	default:
		artistID.Basis = append(artistID.Basis, fmt.Sprintf("本地标签 Artist=%q 匹配到 %d 个已有歌手；存在歧义", artistTag, len(artistRes.Matches)))
		albumQuestions = append(albumQuestions, fmt.Sprintf("Artist %q 匹配到 %d 个已有歌手（%s）；请人工确认或先合并/补充歧义信息", artistTag, len(artistRes.Matches), joinArtistMatches(artistRes.Matches)))
	}

	// Release identity (delegated to pure core rules; localized wording here).
	relRes, err := core.ResolveRelease(ctx, core.ReleaseResolveInput{
		Title:             albumTag,
		Year:              year,
		CatalogNumber:     catTag,
		Artist:            artistRes,
		ChooseReleaseID:   in.ChooseReleaseID,
		ChooseReason:      in.ChooseReason,
		NewReleaseEdition: in.NewReleaseEdition,
	}, catalog)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrReleaseChoiceConflict):
			return Proposal{}, fmt.Errorf("%w: 不能同时指定 --choose-release 与 --new-release", ErrInvalidChooseRelease)
		case errors.Is(err, core.ErrReleaseChoiceMissingTitle):
			return Proposal{}, fmt.Errorf("%w: 选择发行版本需要 Album 标签（当前无专辑标题，无法查候选）", ErrInvalidChooseRelease)
		case errors.Is(err, core.ErrReleaseChoiceArtistUnresolved):
			return Proposal{}, fmt.Errorf("%w: 选择 %q 需要 Artist 已唯一匹配（当前状态 %s）", ErrInvalidChooseRelease, in.ChooseReleaseID, artistID.Status)
		case errors.Is(err, core.ErrReleaseChoiceNoCandidates):
			return Proposal{}, fmt.Errorf("%w: 选择 %q 无已有发行物候选（专辑 %q 在目录库中未匹配到发行物）", ErrInvalidChooseRelease, in.ChooseReleaseID, albumTag)
		case errors.Is(err, core.ErrReleaseChoiceNotFound):
			candIDs := make([]string, 0, len(relRes.Matches))
			for _, m := range relRes.Matches {
				candIDs = append(candIDs, m.ID)
			}
			return Proposal{}, fmt.Errorf("%w: 选择 %q 不在专辑级候选列表 [%s] 中", ErrInvalidChooseRelease, in.ChooseReleaseID, strings.Join(candIDs, ", "))
		case errors.Is(err, core.ErrReleaseChoicePending):
			return Proposal{}, fmt.Errorf("%w: 候选 %s 状态为 pending_confirmation（待确认记录不可被人工选为已确认版次）", ErrInvalidChooseRelease, relRes.Chosen.ID)
		case errors.Is(err, core.ErrReleaseYearOverrideReasonRequired):
			return Proposal{}, fmt.Errorf("%w: 本地年份 %s 与候选 %s 年份 %d 不一致，必须通过 --choose-reason 说明覆盖原因", ErrInvalidChooseRelease, year, relRes.Chosen.ID, relRes.Chosen.ReleaseYear)
		case errors.Is(err, core.ErrReleaseCatalogOverrideReasonRequired):
			return Proposal{}, fmt.Errorf("%w: 本地目录号 %q 与候选 %s 目录号 %q 不一致，必须通过 --choose-reason 说明覆盖原因", ErrInvalidChooseRelease, catTag, relRes.Chosen.ID, relRes.Chosen.CatalogNumber)
		default:
			return Proposal{}, fmt.Errorf("proposal: %w", err)
		}
	}
	relID := ReleaseIdentity{
		Status:    proposalStatusFromIdentity(relRes.Status),
		Title:     relRes.Title,
		MatchedID: relRes.MatchedID,
		Matches:   relRes.Matches,
		Basis:     []string{},
	}
	switch relRes.Outcome {
	case core.ReleaseOutcomeEmptyTitle:
		relID.Basis = append(relID.Basis, "本地标签无 Album，无法查目录库")
		albumQuestions = append(albumQuestions, "缺少 Album 标签，无法识别发行物；请补充标签后重新 plan")
	case core.ReleaseOutcomeArtistUnresolved:
		relID.Basis = append(relID.Basis, "Artist 未唯一匹配，跳过发行物查库 → 发行物身份待定（未查库）")
	case core.ReleaseOutcomeNewEditionSelected:
		selBasis := fmt.Sprintf("人工选择另建待确认新版次（保留 %d 个已有候选供对照）", len(relRes.Matches))
		if relRes.ChooseReason != "" {
			selBasis += "；原因：" + relRes.ChooseReason
		}
		relID.Selection = &ReleaseSelection{Mode: "new_edition", Reason: relRes.ChooseReason, CandidateCount: len(relRes.Matches), Basis: []string{selBasis}}
		relID.Basis = append(relID.Basis, selBasis)
	case core.ReleaseOutcomeManualSelected:
		chosen := relRes.Chosen
		selBasis := fmt.Sprintf("人工选择发行版本候选 %s（标题=%q，年份=%d，状态=%s），来自 %d 个专辑级候选；仅表示人工选定，本地证据只支持标题+Artist 匹配，未自动确认版次细节",
			chosen.ID, chosen.Title, chosen.ReleaseYear, releaseStatusCN(chosen.Status), len(relRes.Matches))
		if relRes.YearMismatch {
			selBasis += fmt.Sprintf("；注意：本地年份 %s 与候选年份 %d 不一致（已由人工明确覆盖，原因：%s）", year, chosen.ReleaseYear, relRes.ChooseReason)
		}
		if relRes.CatalogMismatch {
			selBasis += fmt.Sprintf("；注意：本地目录号 %q 与候选目录号 %q 不一致（已由人工明确覆盖，原因：%s）", catTag, chosen.CatalogNumber, relRes.ChooseReason)
		}
		relID.Selection = &ReleaseSelection{Mode: "manual", ReleaseID: chosen.ID, Reason: relRes.ChooseReason, CandidateCount: len(relRes.Matches), Basis: []string{selBasis}}
		relID.Basis = append(relID.Basis, fmt.Sprintf("人工选定发行版本 %s（来自 %d 个专辑级候选；选择记录见 selection，非由本地标签自动推断）", chosen.ID, len(relRes.Matches)))
	case core.ReleaseOutcomeNoMatches:
		relID.Basis = append(relID.Basis, "专辑级标题+Artist 无已有发行物 → 待新建候选（不自动确认）")
	case core.ReleaseOutcomeCatalogMismatch:
		m := relRes.Matches[0]
		detail := formatReleaseCandidateDiff(catTag, m)
		relID.Basis = append(relID.Basis, "目录号冲突："+detail+"；不自动关联")
		albumQuestions = append(albumQuestions,
			fmt.Sprintf("目录号不一致（%s）；可能是不同压制/发行版次，请核对后选择另建待确认版（--new-release）或明确指定已有候选（--choose-release %s）", detail, m.ID))
	case core.ReleaseOutcomeEditionUnverified:
		m := relRes.Matches[0]
		catNote := "本地未提供目录号对照"
		if relRes.CatalogMatched {
			catNote = "目录号一致（仅作核对证据之一）"
		}
		relID.Basis = append(relID.Basis,
			fmt.Sprintf("库中版次 %s 已确认（%s），但本地文件版次待核对（%s；区分「库中版次已确认」与「这批文件属于该版次」）",
				m.ID, formatReleaseCandidateShort(m), catNote))
		albumQuestions = append(albumQuestions,
			fmt.Sprintf("库中已有已确认版次 %s（%s），但文件版次待核对（%s）；请核对后使用 --choose-release %s 关联该版，或 --new-release 另建待确认新版次",
				m.ID, formatReleaseCandidateShort(m), catNote, m.ID))
	case core.ReleaseOutcomeSingleConsistent:
		relID.Basis = append(relID.Basis, "专辑级标题+Artist 匹配已有发行物 "+relRes.MatchedID+"；本地年份 "+year+" 与 release_year 一致 → 版本证据一致")
	case core.ReleaseOutcomeEvidenceInsufficient:
		m := relRes.Matches[0]
		relID.Basis = append(relID.Basis,
			fmt.Sprintf("专辑级标题+Artist 匹配到 1 个已有发行物 %s，但版本证据不足（本地年份=%q，release_year=%d，状态=%s）；不自动确认",
				m.ID, year, m.ReleaseYear, releaseStatusCN(m.Status)))
		albumQuestions = append(albumQuestions,
			fmt.Sprintf("Album 标题+Artist 匹配到 1 个已有发行物（%s），但缺少足够的版本证据（年份/版次/介质，本地年份=%q）；请人工确认具体发行版本（--choose-release %s），或仅关联专辑层级", m.ID, year, m.ID))
	case core.ReleaseOutcomeAmbiguous:
		relID.Basis = append(relID.Basis, fmt.Sprintf("专辑级标题+Artist 匹配到 %d 个已有发行物（同名不同版本）；存在歧义", len(relRes.Matches)))
		albumQuestions = append(albumQuestions, fmt.Sprintf("Album 标题+Artist 匹配到 %d 个已有发行物（同名不同版本）；请人工确认具体发行版本（--choose-release <候选ID>）", len(relRes.Matches)))
	}

	identityStatus := proposalStatusFromIdentity(core.WorstIdentityStatus(artistRes.Status, relRes.Status))
	p.Identity = AlbumIdentity{
		Status:           identityStatus,
		ArtistTag:        artistTag,
		AlbumArtist:      aaTag,
		AlbumTag:         albumTag,
		DateTag:          dateTag,
		Year:             year,
		CatalogNumber:    catTag,
		CompletenessNote: completenessNote,
		Artist:           artistID,
		Release:          relID,
	}

	// Sources: tracks + covers, deterministic order.
	sortedTracks := append([]core.TrackCandidate(nil), in.Album.Tracks...)
	sort.SliceStable(sortedTracks, func(i, j int) bool {
		return strings.ToLower(sortedTracks[i].FileName) < strings.ToLower(sortedTracks[j].FileName)
	})
	coverNames := append([]string(nil), in.Album.Covers...)
	sort.Strings(coverNames)

	hashes := map[string]string{}
	for path, h := range in.FileHashes {
		hashes[path] = strings.ToLower(strings.TrimSpace(h))
	}
	trackHash := func(tr core.TrackCandidate) (string, error) {
		h, ok := hashes[tr.Path]
		if !ok || h == "" {
			return "", fmt.Errorf("%w: %s", ErrMissingFileHash, tr.Path)
		}
		return h, nil
	}
	coverPath := func(name string) string { return filepath.Join(in.Album.Dir, name) }

	p.Sources = make([]SourceFile, 0, len(sortedTracks)+len(coverNames))
	for _, name := range coverNames {
		path := coverPath(name)
		h, ok := hashes[path]
		if !ok || h == "" {
			return Proposal{}, fmt.Errorf("%w: 封面 %s", ErrMissingFileHash, path)
		}
		p.Sources = append(p.Sources, SourceFile{FileName: name, Kind: "cover", SizeBytes: in.Album.CoverSizes[name], SHA256: h})
	}
	for _, tr := range sortedTracks {
		h, err := trackHash(tr)
		if err != nil {
			return Proposal{}, err
		}
		p.Sources = append(p.Sources, SourceFile{FileName: tr.FileName, Kind: "audio", SizeBytes: tr.SizeBytes, SHA256: h})
	}
	sort.SliceStable(p.Sources, func(i, j int) bool {
		if p.Sources[i].Kind != p.Sources[j].Kind {
			return p.Sources[i].Kind < p.Sources[j].Kind
		}
		return strings.ToLower(p.Sources[i].FileName) < strings.ToLower(p.Sources[j].FileName)
	})

	existingTargets := map[string]bool{}
	for _, t := range in.ExistingTargets {
		existingTargets[localfs.CanonicalTargetPath(t)] = true
	}

	// Track-level proposals.
	// seenTargets groups targets by canonicalTarget (cleaned, case-folded), so
	// two files whose target paths differ only by case still collide on
	// case-insensitive filesystems (PR #6 review P1).
	seenTargets := map[string]map[string]string{} // canonical -> fileName -> original target
	for _, tr := range sortedTracks {
		h, _ := trackHash(tr) // already validated above
		tp := TrackProposal{
			FileName:      tr.FileName,
			SizeBytes:     tr.SizeBytes,
			SourceSHA256:  h,
			MissingFields: append([]core.TagField(nil), tr.MissingFields...),
			ProbeError:    tr.ProbeError,
			Status:        StatusNewCandidate,
		}
		basis := []string{}
		qs := []string{}
		if tr.ProbeError != "" {
			basis = append(basis, "探测失败："+tr.ProbeError)
			qs = append(qs, "文件探测失败，无法读取标签；请检查该文件后重试")
			tp.Status = StatusNeedsReview
		} else if len(tr.MissingFields) > 0 {
			fields := make([]string, len(tr.MissingFields))
			for i, f := range tr.MissingFields {
				fields[i] = string(f)
			}
			basis = append(basis, "缺少首批标签字段："+strings.Join(fields, ", "))
			qs = append(qs, "缺少标签字段（"+strings.Join(fields, ", ")+"）；请补充标签后重新 plan，或明确批准占位值")
			tp.Status = StatusNeedsReview
		} else {
			basis = append(basis, "首批本地标签完整")
			// A track whose own Artist/Album/Date differs from the album
			// majority is not safe to confirm: it would inherit the majority
			// target path while carrying different tags.
			var mismatches []string
			if artistTag != "" && tr.Tags.Artist != artistTag {
				mismatches = append(mismatches, "Artist="+tr.Tags.Artist+"（专辑多数值 "+artistTag+"）")
			}
			if albumTag != "" && tr.Tags.Album != albumTag {
				mismatches = append(mismatches, "Album="+tr.Tags.Album+"（专辑多数值 "+albumTag+"）")
			}
			if dateTag != "" && tr.Tags.Date != dateTag {
				mismatches = append(mismatches, "Date="+tr.Tags.Date+"（专辑多数值 "+dateTag+"）")
			}
			if len(mismatches) > 0 {
				basis = append(basis, "本曲标签与专辑多数值不一致："+strings.Join(mismatches, "; "))
				qs = append(qs, "本曲标签与专辑多数值不一致（"+strings.Join(mismatches, "；")+"）；请确认以哪个为准")
				tp.Status = StatusNeedsReview
			} else {
				// Inherit album-level ambiguity/new-candidate status.
				switch identityStatus {
				case StatusNeedsReview:
					tp.Status = StatusNeedsReview
				case StatusNewCandidate:
					tp.Status = StatusNewCandidate
				default:
					tp.Status = StatusConfirmed
				}
			}
		}

		tp.Identity = TrackIdentity{
			Artist:     tr.Tags.Artist,
			Album:      tr.Tags.Album,
			Title:      tr.Tags.Title,
			Track:      tr.Tags.Track,
			TrackTotal: tr.Tags.TrackTotal,
			Disc:       tr.Tags.Disc,
			DiscTotal:  tr.Tags.DiscTotal,
			Date:       tr.Tags.Date,
			Basis:      basis,
		}
		tp.PreservedTagKeys = preservedTagKeys(tr.RawTags)

		// Planned tag writes for the archive copy (Q-C whitelist). When a
		// track lacks an Artist tag, fall back to the album-level LOCAL tag
		// value (never the display preference: credited_names/tags keep the
		// original name; only the target path uses the display name).
		artistForWrite := tr.Tags.Artist
		if artistForWrite == "" && artistID.TagValue != "" {
			artistForWrite = artistID.TagValue
		}
		albumForWrite := tr.Tags.Album
		if albumForWrite == "" {
			albumForWrite = albumTag
		}
		trackForWrite := tr.Tags.Track
		if trackForWrite != "" && tr.Tags.TrackTotal != "" {
			trackForWrite = tr.Tags.Track + "/" + tr.Tags.TrackTotal
		}
		dateForWrite := tr.Tags.Date
		if dateForWrite == "" {
			dateForWrite = dateTag
		}
		tp.TagWrites = []TagWrite{
			{Field: "Title", PlannedValue: tr.Tags.Title, Present: tr.Tags.Title != ""},
			{Field: "Artist", PlannedValue: artistForWrite, Present: artistForWrite != ""},
			{Field: "Album", PlannedValue: albumForWrite, Present: albumForWrite != ""},
			{Field: "Track", PlannedValue: trackForWrite, Present: trackForWrite != ""},
			{Field: "Date", PlannedValue: dateForWrite, Present: dateForWrite != ""},
		}

		// Target path from the effective album identity + this track's tags.
		tokens := map[string]string{
			"artist": artistID.EffectiveName,
			"album":  albumTag,
			"year":   year,
			"track":  tr.Tags.Track,
			"disc":   tr.Tags.Disc,
			"title":  tr.Tags.Title,
			"ext":    strings.TrimPrefix(strings.ToLower(tr.Ext), "."),
		}
		target, terr := renderTemplate(opts.Template, tokens, opts)
		if terr != nil {
			// A value-level rendering failure is a review problem, not a crash.
			qs = append(qs, "无法生成目标路径："+terr.Error())
			tp.Status = StatusNeedsReview
			target = ""
		}
		tp.TargetPath = target
		if target != "" {
			canon := localfs.CanonicalTargetPath(target)
			if seenTargets[canon] == nil {
				seenTargets[canon] = map[string]string{}
			}
			seenTargets[canon][tr.FileName] = target
			if existingTargets[canon] {
				reason := "目标已存在（不会覆盖）"
				p.Conflicts = append(p.Conflicts, Conflict{TrackFileName: tr.FileName, TargetPath: target, Reason: reason})
				qs = append(qs, "目标路径已存在："+target+"；请改名或确认如何处理（不会自动覆盖）")
				tp.Status = StatusNeedsReview
			}
		}
		if len(qs) > 0 {
			tp.PendingQuestions = qs
			for _, q := range qs {
				p.PendingQuestions = append(p.PendingQuestions, PendingQuestion{TrackFileName: tr.FileName, Question: q})
			}
			// Any open question on a track means it must not be confirmed.
			tp.Status = StatusNeedsReview
		}
		p.Tracks = append(p.Tracks, tp)
	}

	// Duplicate targets within the proposal (canonical/case-folded compare).
	for _, fileTargets := range seenTargets {
		if len(fileTargets) <= 1 {
			continue
		}
		files := make([]string, 0, len(fileTargets))
		display := ""
		for f, t := range fileTargets {
			files = append(files, f)
			if display == "" || t < display {
				display = t
			}
		}
		sort.Strings(files)
		q := "与其它文件目标路径冲突（规范化后相同，可能仅大小写不同）：" + display + "；请调整模板、命名或标签后重新 plan"
		for _, f := range files {
			p.Conflicts = append(p.Conflicts, Conflict{TrackFileName: f, TargetPath: display, Reason: "提案内多个文件生成同一目标路径（规范化后相同，不区分大小写；不会覆盖）"})
			p.PendingQuestions = append(p.PendingQuestions, PendingQuestion{TrackFileName: f, Question: q})
		}
	}
	for i := range p.Tracks {
		for _, c := range p.Conflicts {
			if c.TrackFileName != p.Tracks[i].FileName {
				continue
			}
			p.Tracks[i].Status = StatusNeedsReview
			basisLine := "目标路径冲突：" + c.TargetPath + "（" + c.Reason + "）"
			if !containsString(p.Tracks[i].Identity.Basis, basisLine) {
				p.Tracks[i].Identity.Basis = append(p.Tracks[i].Identity.Basis, basisLine)
			}
			var q string
			if strings.Contains(c.Reason, "提案内多个文件") {
				q = "与其它文件目标路径冲突：" + c.TargetPath + "；请调整模板、命名或标签后重新 plan"
			} else {
				q = "目标路径已存在：" + c.TargetPath + "；请改名或确认如何处理（不会自动覆盖）"
			}
			if !containsString(p.Tracks[i].PendingQuestions, q) {
				p.Tracks[i].PendingQuestions = append(p.Tracks[i].PendingQuestions, q)
			}
		}
	}

	// Album-level questions (skip exact duplicates).
	seenQ := map[string]bool{}
	for _, q := range albumQuestions {
		if !seenQ[q] {
			seenQ[q] = true
			p.PendingQuestions = append(p.PendingQuestions, PendingQuestion{Question: q})
		}
	}

	sortConflicts(p.Conflicts)
	sortQuestions(p.PendingQuestions)
	for i := range p.Tracks {
		sort.Strings(p.Tracks[i].PendingQuestions)
		sort.Strings(p.Tracks[i].Identity.Basis)
	}

	// Overall status: any needs_review track/conflict/question → needs_review.
	p.Status = ProposalReady
	if len(p.Conflicts) > 0 || len(p.PendingQuestions) > 0 || identityStatus == StatusNeedsReview {
		p.Status = ProposalNeedsReview
	}
	for _, tp := range p.Tracks {
		if tp.Status == StatusNeedsReview {
			p.Status = ProposalNeedsReview
		}
	}

	// Request hash binds everything that was reviewed (excluding derived IDs).
	hash, err := ComputeRequestHash(p)
	if err != nil {
		return Proposal{}, err
	}
	p.RequestHash = hash
	p.ProposalID = "prp_" + hash[:16]
	return p, nil
}

// ComputeRequestHash returns the canonical SHA-256 hex of p with the derived
// fields (ProposalID, RequestHash) cleared. It is the approval binding used
// by apply validation: any change to the proposal changes this hash.
func ComputeRequestHash(p Proposal) (string, error) {
	hashInput := p
	hashInput.ProposalID = ""
	hashInput.RequestHash = ""
	canonical, err := json.Marshal(hashInput)
	if err != nil {
		return "", fmt.Errorf("proposal: marshal for request hash: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// VerifyProposalHash recomputes the canonical request hash and checks both
// the embedded RequestHash and the derived ProposalID. Any field change makes
// this fail, forcing a fresh review and approval.
func VerifyProposalHash(p Proposal) error {
	if p.SchemaVersion != ProposalSchemaVersion {
		return fmt.Errorf("proposal: unsupported schema_version %q (want %q)", p.SchemaVersion, ProposalSchemaVersion)
	}
	h, err := ComputeRequestHash(p)
	if err != nil {
		return err
	}
	if p.RequestHash != h {
		return fmt.Errorf("proposal: request_hash mismatch (embedded %s, computed %s) — proposal was modified; re-run plan and confirm again", p.RequestHash, h)
	}
	if want := "prp_" + h[:16]; p.ProposalID != want {
		return fmt.Errorf("proposal: proposal_id mismatch (got %s, want %s)", p.ProposalID, want)
	}
	return nil
}

// validateTemplate checks placeholder syntax, token names and literal
// characters before use, with the caller's own placeholder options.
func validateTemplate(tmpl string, opts NamingOptions) error {
	_, err := renderTemplate(tmpl, map[string]string{
		"artist": "x", "album": "x", "year": "2000", "track": "1", "disc": "1", "title": "x", "ext": "m4a",
	}, opts)
	return err
}

// renderTemplate renders the Q-B template. Supported tokens: {artist},
// {album}, {year}, {disc}, {track}, {title}, {ext}; {track:NN} and {disc:NN}
// left-pad the number to NN digits. Missing values use the placeholders
// (UnknownText / UnknownNumber). Interpolated values are sanitized: path
// separators, control characters and /\:*?"<>| become '_', leading/trailing
// spaces and dots are trimmed, and "." / ".." are rejected. Unknown tokens or
// malformed placeholders return an error.
func renderTemplate(tmpl string, tokens map[string]string, opts NamingOptions) (string, error) {
	if strings.TrimSpace(tmpl) == "" {
		return "", errors.New("naming template is empty")
	}
	rawSegs := strings.Split(tmpl, "/")
	outSegs := make([]string, 0, len(rawSegs))
	for _, seg := range rawSegs {
		if seg == "" {
			return "", fmt.Errorf("naming template %q has an empty path segment", tmpl)
		}
		var b strings.Builder
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			if c == '}' {
				return "", fmt.Errorf("naming template %q has an unmatched '}'", tmpl)
			}
			if c == '\\' || c < 0x20 || c == 0x7f {
				return "", fmt.Errorf("naming template %q contains a forbidden character (%q)", tmpl, string(rune(c)))
			}
			if c != '{' {
				b.WriteByte(c)
				continue
			}
			end := strings.IndexByte(seg[i+1:], '}')
			if end < 0 {
				return "", fmt.Errorf("naming template %q has an unclosed '{'", tmpl)
			}
			expr := seg[i+1 : i+1+end]
			i = i + 1 + end
			name, width := expr, 0
			if colon := strings.IndexByte(expr, ':'); colon >= 0 {
				name = expr[:colon]
				w, err := strconv.Atoi(expr[colon+1:])
				if err != nil || w < 1 || w > 3 {
					return "", fmt.Errorf("naming template %q: bad width in {%s}", tmpl, expr)
				}
				width = w
			}
			switch name {
			case "artist", "album", "title":
				if width != 0 {
					return "", fmt.Errorf("naming template %q: width is only allowed for track/disc", tmpl)
				}
				v := SanitizeSegment(tokens[name], opts.UnknownText)
				b.WriteString(v)
			case "year", "ext":
				if width != 0 {
					return "", fmt.Errorf("naming template %q: width is only allowed for track/disc", tmpl)
				}
				v := tokens[name]
				if v == "" {
					v = opts.UnknownText
				}
				b.WriteString(SanitizeSegment(v, opts.UnknownText))
			case "track", "disc":
				v := SanitizeSegment(tokens[name], opts.UnknownNumber)
				if width > 0 && len(v) < width {
					if n, err := strconv.Atoi(v); err == nil {
						v = fmt.Sprintf("%0*d", width, n)
					}
				}
				b.WriteString(v)
			default:
				return "", fmt.Errorf("naming template %q: unknown placeholder {%s}", tmpl, expr)
			}
		}
		rendered := b.String()
		if rendered == "" || rendered == "." || rendered == ".." {
			return "", fmt.Errorf("naming template %q produced an invalid path segment", tmpl)
		}
		outSegs = append(outSegs, rendered)
	}
	return strings.Join(outSegs, "/"), nil
}

// SanitizeSegment makes one interpolated value safe for a single path segment.
func SanitizeSegment(v, placeholder string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return placeholder
	}
	var b strings.Builder
	for _, r := range v {
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteRune('_')
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " .")
	if out == "" || out == "." || out == ".." {
		return placeholder
	}
	return out
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func preservedTagKeys(raw map[string]string) []string {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		if core.IsFirstBatchTagAlias(k) {
			// This raw key was consumed by normalization into a first-batch
			// whitelist field (e.g. tracknumber → Track); it is written via
			// tag_writes and must not also be reported as a preserved key.
			continue
		}
		if strings.TrimSpace(k) == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func modeValue(values []string) (value string, distinct []string) {
	counts := map[string]int{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		counts[v]++
	}
	if len(counts) == 0 {
		return "", nil
	}
	for v := range counts {
		distinct = append(distinct, v)
	}
	sort.Strings(distinct)
	best := distinct[0]
	bestN := counts[best]
	for _, v := range distinct[1:] {
		if counts[v] > bestN {
			best, bestN = v, counts[v]
		}
	}
	return best, distinct
}

func joinArtistMatches(matches []core.ArtistMatch) string {
	parts := make([]string, 0, len(matches))
	for _, m := range matches {
		parts = append(parts, m.ID+"("+m.CanonicalName+")")
	}
	return strings.Join(parts, ", ")
}

func sortConflicts(c []Conflict) {
	sort.SliceStable(c, func(i, j int) bool {
		if c[i].TargetPath != c[j].TargetPath {
			return c[i].TargetPath < c[j].TargetPath
		}
		if c[i].TrackFileName != c[j].TrackFileName {
			return c[i].TrackFileName < c[j].TrackFileName
		}
		return c[i].Reason < c[j].Reason
	})
}

func sortQuestions(q []PendingQuestion) {
	sort.SliceStable(q, func(i, j int) bool {
		if q[i].TrackFileName != q[j].TrackFileName {
			return q[i].TrackFileName < q[j].TrackFileName
		}
		return q[i].Question < q[j].Question
	})
}

func formatReleaseCandidateShort(m core.ReleaseMatch) string {
	var parts []string
	if m.ReleaseYear > 0 {
		parts = append(parts, fmt.Sprintf("年份=%d", m.ReleaseYear))
	}
	if m.CatalogNumber != "" {
		parts = append(parts, "目录号="+m.CatalogNumber)
	}
	if m.Label != "" {
		parts = append(parts, "厂牌="+m.Label)
	}
	if m.Country != "" {
		parts = append(parts, "地区="+m.Country)
	}
	if m.Format != "" {
		parts = append(parts, "介质="+m.Format)
	}
	if len(parts) == 0 {
		return "无附加版次字段"
	}
	return strings.Join(parts, "，")
}

func formatReleaseCandidateDiff(localCat string, m core.ReleaseMatch) string {
	return fmt.Sprintf("本地目录号=%s vs 候选 %s（%s）", localCat, m.ID, formatReleaseCandidateShort(m))
}

func parsePositiveInt(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func formatIntList(nums []int) string {
	parts := make([]string, len(nums))
	for i, n := range nums {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ", ")
}

// checkDiscAndTrackCompleteness implements Issue #31:
//   - Reports missing discs/tracks ONLY when totals are explicitly stated in tags.
//   - When no totals exist anywhere, returns an informational "unknown completeness"
//     note without blocking approval.
//   - Rejects duplicate track numbers within the SAME disc (disc 1 track 1 and
//     disc 2 track 1 are legal).
//   - When multiple discs appear in one scan and the naming template omits {disc},
//     surfaces a needs_review question recommending CD{disc:02}.
//   - Allows intentional single-disc/partial imports when partialNote is non-empty.
func checkDiscAndTrackCompleteness(tracks []core.TrackCandidate, tmpl, partialNote string) (note string, questions []string) {
	partialNote = strings.TrimSpace(partialNote)
	type discData struct {
		trackNums   map[int][]string
		trackTotals map[int]bool
		maxTotal    int
		count       int
	}
	byDisc := map[int]*discData{}
	discTotals := map[int]bool{}
	maxDiscTotal := 0
	anyTrackTotal := false

	for _, tr := range tracks {
		if tr.ProbeError != "" {
			continue
		}
		d := parsePositiveInt(tr.Tags.Disc)
		if d == 0 {
			d = 1
		}
		dt := parsePositiveInt(tr.Tags.DiscTotal)
		if dt > 0 {
			discTotals[dt] = true
			if dt > maxDiscTotal {
				maxDiscTotal = dt
			}
		}
		dd := byDisc[d]
		if dd == nil {
			dd = &discData{trackNums: map[int][]string{}, trackTotals: map[int]bool{}}
			byDisc[d] = dd
		}
		dd.count++
		tn := parsePositiveInt(tr.Tags.Track)
		if tn > 0 {
			dd.trackNums[tn] = append(dd.trackNums[tn], tr.FileName)
		}
		tt := parsePositiveInt(tr.Tags.TrackTotal)
		if tt > 0 {
			anyTrackTotal = true
			dd.trackTotals[tt] = true
			if tt > dd.maxTotal {
				dd.maxTotal = tt
			}
		}
	}
	if len(byDisc) == 0 {
		return "", nil
	}

	discs := make([]int, 0, len(byDisc))
	for d := range byDisc {
		discs = append(discs, d)
	}
	sort.Ints(discs)

	var notes []string
	if partialNote != "" {
		notes = append(notes, "单碟/分批导入说明："+partialNote)
	}

	if len(discTotals) > 1 {
		vals := make([]int, 0, len(discTotals))
		for v := range discTotals {
			vals = append(vals, v)
		}
		sort.Ints(vals)
		questions = append(questions, fmt.Sprintf("碟片总数标签不一致（%s）；请确认实际总碟数", formatIntList(vals)))
	}

	if maxDiscTotal > 0 && discs[len(discs)-1] > maxDiscTotal {
		questions = append(questions, fmt.Sprintf("碟号 %d 超出标签标明总数 %d，请核对碟号与总碟数", discs[len(discs)-1], maxDiscTotal))
	}
	if maxDiscTotal > 1 {
		var missingDiscs []int
		for d := 1; d <= maxDiscTotal; d++ {
			if byDisc[d] == nil {
				missingDiscs = append(missingDiscs, d)
			}
		}
		if len(missingDiscs) > 0 && partialNote == "" {
			missLabels := make([]string, len(missingDiscs))
			for i, d := range missingDiscs {
				missLabels[i] = fmt.Sprintf("Disc %d", d)
			}
			questions = append(questions, fmt.Sprintf(
				"本次只扫到 %d/%d 碟（本次未见 %s）；非递归扫描只能说明本次未见，不能断言整套藏品缺碟，请确认是否分目录/分批处理（或通过 --partial-note 说明）",
				len(discs), maxDiscTotal, strings.Join(missLabels, "、")))
		}
	}

	for _, d := range discs {
		dd := byDisc[d]
		if len(dd.trackTotals) > 1 {
			vals := make([]int, 0, len(dd.trackTotals))
			for v := range dd.trackTotals {
				vals = append(vals, v)
			}
			sort.Ints(vals)
			questions = append(questions, fmt.Sprintf("碟 %d 曲目总数标签不一致（%s）；请确认总曲数", d, formatIntList(vals)))
		}
		nums := make([]int, 0, len(dd.trackNums))
		for n := range dd.trackNums {
			nums = append(nums, n)
		}
		sort.Ints(nums)
		for _, n := range nums {
			files := dd.trackNums[n]
			if len(files) > 1 {
				sort.Strings(files)
				questions = append(questions, fmt.Sprintf("碟 %d 存在重复曲目号 %02d（%s）", d, n, strings.Join(files, " / ")))
			}
			if dd.maxTotal > 0 && n > dd.maxTotal {
				questions = append(questions, fmt.Sprintf("碟 %d 曲目号 %d 超出标签标明总数 %d", d, n, dd.maxTotal))
			}
		}
		if dd.maxTotal > 0 {
			var missingTracks []int
			for n := 1; n <= dd.maxTotal; n++ {
				if len(dd.trackNums[n]) == 0 {
					missingTracks = append(missingTracks, n)
				}
			}
			if len(missingTracks) > 0 && partialNote == "" {
				questions = append(questions, fmt.Sprintf(
					"碟 %d 本次未见第 %s 轨（标签标明共 %d 首，本次扫到 %d 首）；请确认是否缺轨或分批导入（或通过 --partial-note 说明）",
					d, formatIntList(missingTracks), dd.maxTotal, dd.count))
			}
		}
	}

	if len(discs) > 1 && !strings.Contains(tmpl, "{disc") {
		questions = append(questions, fmt.Sprintf(
			"检测到多碟（共 %d 碟：%s），同一目录下可能出现多首 01 号曲目，当前模板未包含 {disc}；建议分目录存放或改用含碟号模板如 {artist}/{year} - {album}/CD{disc:02}/{track:02} - {title}.{ext}",
			len(discs), formatIntList(discs)))
	}

	if maxDiscTotal == 0 && !anyTrackTotal {
		notes = append(notes, "完整性未知（本地标签未标注曲目/碟片总数）")
	}
	return strings.Join(notes, "；"), questions
}
