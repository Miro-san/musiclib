package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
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

// Overall proposal statuses.
const (
	ProposalReady       = "ready_for_approval"
	ProposalNeedsReview = "needs_review"
)

// CatalogReader is the read-only view of existing catalog entities used to
// match local tags against what is already known. Implementations MUST NOT
// write to the database.
type CatalogReader interface {
	LookupArtist(ctx context.Context, name string) (ArtistLookup, error)
	LookupRelease(ctx context.Context, title, artistID string) (ReleaseLookup, error)
}

// ArtistMatch is one existing artist that matches a local tag.
type ArtistMatch struct {
	ID            string `json:"id"`
	CanonicalName string `json:"canonical_name"`
	DisplayName   string `json:"display_name,omitempty"`
	MatchedVia    string `json:"matched_via"`
}

// ArtistLookup is the result of looking up a local artist name.
type ArtistLookup struct {
	Matches []ArtistMatch `json:"matches"`
}

// ReleaseMatch is one existing release that matches the album tag.
type ReleaseMatch struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	ReleaseYear int    `json:"release_year,omitempty"`
	Status      string `json:"status,omitempty"`
}

// ReleaseLookup is the result of looking up an album title for an artist.
type ReleaseLookup struct {
	Matches []ReleaseMatch `json:"matches"`
}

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
	Album AlbumCandidate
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
	Options         NamingOptions
	// Claim is non-nil only for R-003b `plan --collect` requests. It switches
	// the proposal to proposal/v2 and resolves a collection_claim block.
	Claim *ClaimOptions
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
	Status          ProposalStatus `json:"status"`
	TagValue        string         `json:"tag_value"`
	EffectiveName   string         `json:"effective_name"`
	MatchedID       string         `json:"matched_id,omitempty"`
	DisplayNameUsed bool           `json:"display_name_used"`
	Matches         []ArtistMatch  `json:"matches,omitempty"`
	Basis           []string       `json:"basis"`
}

// ReleaseSelection records an explicit human choice of a release candidate.
// It is part of the proposal content and therefore bound to request_hash:
// changing the chosen release changes the hash and requires fresh approval.
type ReleaseSelection struct {
	Mode           string   `json:"mode"` // "manual"
	ReleaseID      string   `json:"release_id"`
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
	Status    ProposalStatus    `json:"status"`
	Title     string            `json:"title"`
	MatchedID string            `json:"matched_id,omitempty"`
	Matches   []ReleaseMatch    `json:"matches,omitempty"`
	Selection *ReleaseSelection `json:"selection,omitempty"`
	Basis     []string          `json:"basis"`
}

// AlbumIdentity is the album-level identity summary.
type AlbumIdentity struct {
	Status      ProposalStatus  `json:"status"`
	ArtistTag   string          `json:"artist_tag"`
	AlbumArtist string          `json:"album_artist_tag"`
	AlbumTag    string          `json:"album_tag"`
	DateTag     string          `json:"date_tag"`
	Year        string          `json:"year"`
	Artist      ArtistIdentity  `json:"artist"`
	Release     ReleaseIdentity `json:"release"`
}

// TrackIdentity is the per-track identity basis.
type TrackIdentity struct {
	Artist     string   `json:"artist"`
	Album      string   `json:"album"`
	Title      string   `json:"title"`
	Track      string   `json:"track"`
	TrackTotal string   `json:"track_total,omitempty"`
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
	FileName         string         `json:"file_name"`
	SizeBytes        int64          `json:"size_bytes"`
	SourceSHA256     string         `json:"source_sha256"`
	Status           ProposalStatus `json:"status"`
	MissingFields    []TagField     `json:"missing_fields,omitempty"`
	ProbeError       string         `json:"probe_error,omitempty"`
	Identity         TrackIdentity  `json:"identity"`
	TargetPath       string         `json:"target_path"`
	TagWrites        []TagWrite     `json:"tag_writes"`
	PreservedTagKeys []string       `json:"preserved_tag_keys"`
	PendingQuestions []string       `json:"pending_questions,omitempty"`
}

// Proposal is the single reviewable JSON object (Q-F). It is produced without
// any database write, file copy or tag modification.
type Proposal struct {
	SchemaVersion    string            `json:"schema_version"`
	ProposalID       string            `json:"proposal_id"`
	RequestHash      string            `json:"request_hash"`
	AlbumDir         string            `json:"album_dir"`
	ArchiveRoot      string            `json:"archive_root,omitempty"`
	Status           string            `json:"status"`
	Identity         AlbumIdentity     `json:"identity"`
	NamingTemplate   string            `json:"naming_template"`
	Sources          []SourceFile      `json:"sources"`
	Tracks           []TrackProposal   `json:"tracks"`
	SkippedFiles     []SkippedFile     `json:"skipped_files,omitempty"`
	Conflicts        []Conflict        `json:"conflicts"`
	PendingQuestions []PendingQuestion `json:"pending_questions"`
	// DBPath is the catalog database the claim was planned against. It is
	// only set for proposal/v2 claim proposals so `apply` can write without a
	// separate --db flag; proposal/v1 output remains byte-for-byte unchanged.
	DBPath          string           `json:"db_path,omitempty"`
	CollectionClaim *CollectionClaim `json:"collection_claim,omitempty"`
}

// whitelistKeys are no longer defined here: alias coverage now lives in
// scan.go's tagFieldAliases so NormalizeTags and preserved-tag filtering share
// one source of truth (PR #6 review P2).

// BuildProposal builds a deterministic review proposal from a scan result.
// It never writes to the catalog, never touches files. An error is returned
// only for configuration/input problems (bad template, missing file hash);
// review problems (missing tags, ambiguities, conflicts) become statuses,
// conflicts and pending questions inside the returned proposal.
func BuildProposal(ctx context.Context, in ProposalInput, catalog CatalogReader) (Proposal, error) {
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
	claimMode := in.Claim != nil
	if claimMode {
		if err := validateClaimOptions(in.Claim); err != nil {
			return Proposal{}, err
		}
		if in.Claim.NewRelease && in.ChooseReleaseID != "" {
			return Proposal{}, fmt.Errorf("%w: --new-release 不可与 --choose-release 同用", ErrInvalidCollect)
		}
		if in.Claim.ConfirmYearMismatch && in.ChooseReleaseID == "" {
			return Proposal{}, fmt.Errorf("%w: --confirm-year-mismatch 需与 --choose-release 同用", ErrInvalidCollect)
		}
	}

	// Album-level tags: deterministic mode over track tags.
	var artistVals, albumVals, dateVals, aaVals []string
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
	}
	artistTag, artistDistinct := modeValue(artistVals)
	albumTag, albumDistinct := modeValue(albumVals)
	dateTag, dateDistinct := modeValue(dateVals)
	aaTag, _ := modeValue(aaVals)
	year := extractYear(dateTag)

	var p Proposal
	p.SchemaVersion = ProposalSchemaVersion
	p.AlbumDir = in.Album.Dir
	p.ArchiveRoot = in.ArchiveRoot
	p.NamingTemplate = opts.Template
	p.Status = ProposalReady
	p.Conflicts = []Conflict{}
	p.PendingQuestions = []PendingQuestion{}
	p.Tracks = []TrackProposal{}
	p.SkippedFiles = append([]SkippedFile(nil), in.Album.Skipped...)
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

	// Artist identity.
	artistID := ArtistIdentity{TagValue: artistTag, EffectiveName: artistTag, Basis: []string{}}
	switch {
	case artistTag == "":
		artistID.Status = StatusNeedsReview
		artistID.EffectiveName = opts.UnknownText
		artistID.Basis = append(artistID.Basis, "本地标签无 Artist，无法查目录库")
		albumQuestions = append(albumQuestions, "缺少 Artist 标签，无法识别歌手；请补充标签后重新 plan")
	default:
		lookup, err := catalog.LookupArtist(ctx, artistTag)
		if err != nil {
			return Proposal{}, fmt.Errorf("proposal: lookup artist %q: %w", artistTag, err)
		}
		matches := dedupeAndSortArtistMatches(lookup.Matches)
		artistID.Matches = matches
		switch len(matches) {
		case 0:
			artistID.Status = StatusNewCandidate
			artistID.Basis = append(artistID.Basis, "本地标签 Artist="+artistTag+"；目录库无匹配歌手 → 待新建候选（不自动确认）")
		case 1:
			artistID.Status = StatusConfirmed
			artistID.MatchedID = matches[0].ID
			artistID.Basis = append(artistID.Basis, "本地标签 Artist="+artistTag+" 匹配已有歌手 "+matches[0].ID+"（方式："+matchedViaCN(matches[0].MatchedVia)+"）")
			if matches[0].DisplayName != "" {
				artistID.EffectiveName = matches[0].DisplayName
				artistID.DisplayNameUsed = true
				artistID.Basis = append(artistID.Basis, "目标路径使用显示名："+matches[0].DisplayName)
			} else {
				artistID.EffectiveName = matches[0].CanonicalName
			}
		default:
			artistID.Status = StatusNeedsReview
			artistID.Basis = append(artistID.Basis, fmt.Sprintf("本地标签 Artist=%q 匹配到 %d 个已有歌手；存在歧义", artistTag, len(matches)))
			albumQuestions = append(albumQuestions, fmt.Sprintf("Artist %q 匹配到 %d 个已有歌手（%s）；请人工确认或先合并/补充歧义信息", artistTag, len(matches), joinArtistMatches(matches)))
		}
	}

	// Release identity (only when the artist is an unambiguous existing match).
	relID := ReleaseIdentity{Title: albumTag, Basis: []string{}}
	switch {
	case albumTag == "":
		if in.ChooseReleaseID != "" {
			return Proposal{}, fmt.Errorf("%w: 选择发行版本需要 Album 标签（当前无专辑标题，无法查候选）", ErrInvalidChooseRelease)
		}
		relID.Status = StatusNeedsReview
		relID.Basis = append(relID.Basis, "本地标签无 Album，无法查目录库")
		albumQuestions = append(albumQuestions, "缺少 Album 标签，无法识别发行物；请补充标签后重新 plan")
	case artistID.Status != StatusConfirmed:
		if in.ChooseReleaseID != "" {
			return Proposal{}, fmt.Errorf("%w: 选择 %q 需要 Artist 已唯一匹配（当前状态 %s）", ErrInvalidChooseRelease, in.ChooseReleaseID, artistID.Status)
		}
		relID.Status = StatusNewCandidate
		relID.Basis = append(relID.Basis, "Artist 未唯一匹配，跳过发行物查库 → 发行物身份待定（未查库）")
	default:
		lookup, err := catalog.LookupRelease(ctx, albumTag, artistID.MatchedID)
		if err != nil {
			return Proposal{}, fmt.Errorf("proposal: lookup release %q: %w", albumTag, err)
		}
		matches := dedupeAndSortReleaseMatches(lookup.Matches)
		relID.Matches = matches
		if in.ChooseReleaseID != "" {
			// Explicit human choice among album-level candidates; recorded in
			// the proposal (and therefore in request_hash). No audio tag edit
			// is needed to resolve ambiguity.
			var chosen *ReleaseMatch
			candIDs := make([]string, 0, len(matches))
			for i := range matches {
				candIDs = append(candIDs, matches[i].ID)
				if matches[i].ID == in.ChooseReleaseID {
					chosen = &matches[i]
				}
			}
			if len(matches) == 0 {
				return Proposal{}, fmt.Errorf("%w: 选择 %q 无已有发行物候选（专辑 %q 在目录库中未匹配到发行物）", ErrInvalidChooseRelease, in.ChooseReleaseID, albumTag)
			}
			if chosen == nil {
				return Proposal{}, fmt.Errorf("%w: 选择 %q 不在专辑级候选列表 [%s] 中", ErrInvalidChooseRelease, in.ChooseReleaseID, strings.Join(candIDs, ", "))
			}
			pendingChoice := chosen.Status == "pending_confirmation"
			if pendingChoice && !claimMode {
				return Proposal{}, fmt.Errorf("%w: 候选 %s 状态为 pending_confirmation（待确认记录不可被人工选为已确认版次）", ErrInvalidChooseRelease, chosen.ID)
			}
			selBasis := fmt.Sprintf("人工选择发行版本候选 %s（标题=%q，年份=%d，状态=%s），来自 %d 个专辑级候选；仅表示人工选定，本地证据只支持标题+Artist 匹配，未自动确认版次细节",
				chosen.ID, chosen.Title, chosen.ReleaseYear, releaseStatusCN(chosen.Status), len(matches))
			if year != "" && chosen.ReleaseYear > 0 && strconv.Itoa(chosen.ReleaseYear) != year {
				selBasis += fmt.Sprintf("；注意：本地年份 %s 与候选年份 %d 不一致（已由人工明确覆盖）", year, chosen.ReleaseYear)
			}
			if pendingChoice {
				selBasis = fmt.Sprintf("人工选择待确认版次候选 %s（标题=%q，年份=%d，状态=%s），来自 %d 个专辑级候选；仅关联待确认版次，不升级为 confirmed",
					chosen.ID, chosen.Title, chosen.ReleaseYear, releaseStatusCN(chosen.Status), len(matches))
				if year != "" && chosen.ReleaseYear > 0 && strconv.Itoa(chosen.ReleaseYear) != year {
					selBasis += fmt.Sprintf("；注意：本地年份 %s 与候选年份 %d 不一致", year, chosen.ReleaseYear)
				}
			}
			relID.Status = StatusConfirmed
			relID.MatchedID = chosen.ID
			relID.Selection = &ReleaseSelection{Mode: "manual", ReleaseID: chosen.ID, CandidateCount: len(matches), Basis: []string{selBasis}}
			relID.Basis = append(relID.Basis, fmt.Sprintf("人工选定发行版本 %s（来自 %d 个专辑级候选；选择记录见 selection，非由本地标签自动推断）", chosen.ID, len(matches)))
			break
		}
		if claimMode && in.Claim.NewRelease {
			// --new-release forces a brand-new pending release even when
			// candidates exist. Candidates stay listed for the summary and
			// evidence (ignored_candidates).
			relID.Status = StatusNewCandidate
			relID.MatchedID = ""
			relID.Selection = nil
			relID.Basis = append(relID.Basis, fmt.Sprintf("显式 --new-release：将新建 pending_confirmation Release，不合并到既有候选（忽略候选 %d 个；可能存在同名待确认记录，不自动去重）", len(matches)))
			break
		}
		switch len(matches) {
		case 0:
			relID.Status = StatusNewCandidate
			relID.Basis = append(relID.Basis, "专辑级标题+Artist 无已有发行物 → 待新建候选（不自动确认）")
			if claimMode {
				relID.Basis = append(relID.Basis, "无已有候选：收藏将新建 pending_confirmation Release（不合并既有记录）")
			}
		case 1:
			m := matches[0]
			// Title+artist equality alone only matches at album level; a single
			// row does not confirm a specific release version. Require
			// consistent year evidence and a confirmed row (PR #6 review P1).
			if year != "" && m.ReleaseYear > 0 && strconv.Itoa(m.ReleaseYear) == year && m.Status != "pending_confirmation" {
				relID.Status = StatusConfirmed
				relID.MatchedID = m.ID
				relID.Basis = append(relID.Basis, "专辑级标题+Artist 匹配已有发行物 "+m.ID+"；本地年份 "+year+" 与 release_year 一致 → 版本证据一致")
			} else {
				relID.Status = StatusNeedsReview
				relID.Basis = append(relID.Basis,
					fmt.Sprintf("专辑级标题+Artist 匹配到 1 个已有发行物 %s，但版本证据不足（本地年份=%q，release_year=%d，状态=%s）；不自动确认",
						m.ID, year, m.ReleaseYear, releaseStatusCN(m.Status)))
				if claimMode && m.Status == "pending_confirmation" {
					albumQuestions = append(albumQuestions,
						fmt.Sprintf("Album 标题+Artist 匹配到 1 个待确认记录（%s，status=pending_confirmation）；请显式 --choose-release %s 关联为待确认版次（不升级），或 --new-release 新建待确认 Release", m.ID, m.ID))
				} else if claimMode && year != "" && m.ReleaseYear > 0 && strconv.Itoa(m.ReleaseYear) != year {
					albumQuestions = append(albumQuestions,
						fmt.Sprintf("Album 标题+Artist 匹配到 1 个已有发行物（%s），但本地年份 %s 与候选年份 %d 不一致；请显式 --choose-release %s --confirm-year-mismatch --mismatch-reason \"<理由>\" 重新 plan，或 --new-release", m.ID, year, m.ReleaseYear, m.ID))
				} else {
					albumQuestions = append(albumQuestions,
						fmt.Sprintf("Album 标题+Artist 匹配到 1 个已有发行物（%s），但缺少足够的版本证据（年份/版次/介质，本地年份=%q）；请人工确认具体发行版本（--choose-release %s），或仅关联专辑层级", m.ID, year, m.ID))
				}
			}
		default:
			relID.Status = StatusNeedsReview
			relID.Basis = append(relID.Basis, fmt.Sprintf("专辑级标题+Artist 匹配到 %d 个已有发行物（同名不同版本）；存在歧义", len(matches)))
			albumQuestions = append(albumQuestions, fmt.Sprintf("Album 标题+Artist 匹配到 %d 个已有发行物（同名不同版本）；请人工确认具体发行版本（--choose-release <候选ID>）", len(matches)))
		}
	}

	identityStatus := worstStatus(artistID.Status, relID.Status)
	p.Identity = AlbumIdentity{
		Status:      identityStatus,
		ArtistTag:   artistTag,
		AlbumArtist: aaTag,
		AlbumTag:    albumTag,
		DateTag:     dateTag,
		Year:        year,
		Artist:      artistID,
		Release:     relID,
	}

	// Sources: tracks + covers, deterministic order.
	sortedTracks := append([]TrackCandidate(nil), in.Album.Tracks...)
	sort.SliceStable(sortedTracks, func(i, j int) bool {
		return strings.ToLower(sortedTracks[i].FileName) < strings.ToLower(sortedTracks[j].FileName)
	})
	coverNames := append([]string(nil), in.Album.Covers...)
	sort.Strings(coverNames)

	hashes := map[string]string{}
	for path, h := range in.FileHashes {
		hashes[path] = strings.ToLower(strings.TrimSpace(h))
	}
	trackHash := func(tr TrackCandidate) (string, error) {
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
		existingTargets[CanonicalTargetPath(t)] = true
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
			MissingFields: append([]TagField(nil), tr.MissingFields...),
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
			canon := CanonicalTargetPath(target)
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

	if claimMode {
		if err := attachCollectionClaim(ctx, &p, in.Claim); err != nil {
			return Proposal{}, err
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
	switch p.SchemaVersion {
	case ProposalSchemaVersion:
		if p.CollectionClaim != nil {
			return errors.New("proposal: proposal/v1 must not contain collection_claim")
		}
	case ProposalSchemaVersionV2:
		if p.CollectionClaim == nil {
			return errors.New("proposal: proposal/v2 requires collection_claim")
		}
	default:
		return fmt.Errorf("proposal: unsupported schema_version %q (want %q or %q)", p.SchemaVersion, ProposalSchemaVersion, ProposalSchemaVersionV2)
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

// validateClaimOptions checks flag combinations that do not depend on catalog
// rows. Year-mismatch applicability is checked later against the chosen
// candidate's release_year.
func validateClaimOptions(opt *ClaimOptions) error {
	if opt == nil {
		return nil
	}
	if opt.Kind != ClaimKindPhysical && opt.Kind != ClaimKindDigital {
		return fmt.Errorf("%w: --collect 必须为 physical 或 digital（当前 %q）", ErrInvalidCollect, opt.Kind)
	}
	if opt.NewRelease && opt.AnotherCopy {
		return fmt.Errorf("%w: --new-release 不可与 --another-copy 同用", ErrInvalidCollect)
	}
	if opt.ConfirmYearMismatch && strings.TrimSpace(opt.MismatchReason) == "" {
		return fmt.Errorf("%w: --confirm-year-mismatch 需要非空 --mismatch-reason", ErrInvalidCollect)
	}
	if !opt.ConfirmYearMismatch && strings.TrimSpace(opt.MismatchReason) != "" {
		return fmt.Errorf("%w: --mismatch-reason 需与 --confirm-year-mismatch 同用", ErrInvalidCollect)
	}
	_, _, notes, reason := NormalizeOptionalClaimFields(opt.AcquisitionChannel, opt.AcquiredOn, opt.Notes, opt.MismatchReason)
	if strings.TrimSpace(opt.AcquiredOn) != "" && !ValidAcquiredOn(opt.AcquiredOn) {
		return fmt.Errorf("%w: --acquired-on %q 必须为合法 YYYY-MM-DD", ErrClaimField, opt.AcquiredOn)
	}
	if utf8.RuneCountInString(notes) > maxClaimFreeTextRunes {
		return fmt.Errorf("%w: --notes 超过 %d 字符", ErrClaimField, maxClaimFreeTextRunes)
	}
	if utf8.RuneCountInString(reason) > maxClaimFreeTextRunes {
		return fmt.Errorf("%w: --mismatch-reason 超过 %d 字符", ErrClaimField, maxClaimFreeTextRunes)
	}
	return nil
}

// attachCollectionClaim resolves the claim release (existing confirmed/pending
// or new pending), applies the another-copy / year-mismatch / count rules and
// attaches the claim block to p (switching it to proposal/v2).
func attachCollectionClaim(ctx context.Context, p *Proposal, opt *ClaimOptions) error {
	channel, acquiredOn, notes, reason := NormalizeOptionalClaimFields(
		opt.AcquisitionChannel, opt.AcquiredOn, opt.Notes, opt.MismatchReason)
	claimID := opt.ClaimID
	if claimID == "" {
		id, err := GenerateClaimID()
		if err != nil {
			return err
		}
		claimID = id
	}
	claim := CollectionClaim{
		ClaimID:            claimID,
		Kind:               opt.Kind,
		Intent:             ClaimIntentInitial,
		ClaimOrdinal:       1,
		AcquisitionChannel: channel,
		AcquiredOn:         acquiredOn,
		Notes:              notes,
	}

	rel := p.Identity.Release
	resolution := ""
	var cand *ReleaseMatch
	if rel.Selection != nil {
		id := rel.Selection.ReleaseID
		for i := range rel.Matches {
			if rel.Matches[i].ID == id {
				cand = &rel.Matches[i]
				break
			}
		}
		if cand == nil {
			return fmt.Errorf("%w: 人工选择 %q 不在候选列表", ErrClaimField, id)
		}
		if cand.Status == "pending_confirmation" {
			resolution = ClaimResolutionExistingPending
		} else {
			resolution = ClaimResolutionExistingConfirmed
		}
	} else if rel.Status == StatusConfirmed && rel.MatchedID != "" {
		for i := range rel.Matches {
			if rel.Matches[i].ID == rel.MatchedID {
				cand = &rel.Matches[i]
				break
			}
		}
		if cand == nil {
			return fmt.Errorf("%w: 自动匹配 %q 不在候选列表", ErrClaimField, rel.MatchedID)
		}
		resolution = ClaimResolutionExistingConfirmed
	} else if rel.Status == StatusNewCandidate &&
		p.Identity.Artist.Status != StatusNeedsReview &&
		p.Identity.AlbumTag != "" && p.Identity.ArtistTag != "" {
		// No candidate (or explicit --new-release): create a pending release.
		resolution = ClaimResolutionNewPending
	}

	if resolution == "" {
		// Needs review (ambiguous/missing tags): still emit proposal/v2 so the
		// --collect request is visible, but the claim is not approvable and
		// apply refuses it as needs_review (exit 3).
		claim.ReleaseResolution = ""
		p.SchemaVersion = ProposalSchemaVersionV2
		p.CollectionClaim = &claim
		p.DBPath = opt.DBPath
		return nil
	}
	claim.ReleaseResolution = resolution

	localYear := p.Identity.Year
	mismatch := false
	if resolution != ClaimResolutionNewPending && cand != nil && localYear != "" && cand.ReleaseYear > 0 && strconv.Itoa(cand.ReleaseYear) != localYear {
		mismatch = true
	}
	if mismatch {
		if !opt.ConfirmYearMismatch || strings.TrimSpace(reason) == "" {
			return fmt.Errorf("%w: 本地年份 %s 与候选 %s 年份 %d 不一致；请加 --confirm-year-mismatch 与 --mismatch-reason \"<理由>\" 重新 plan",
				ErrClaimYearMismatch, localYear, cand.ID, cand.ReleaseYear)
		}
		claim.YearMismatchOverridden = true
		claim.MismatchReason = reason
	} else if opt.ConfirmYearMismatch || strings.TrimSpace(opt.MismatchReason) != "" {
		return fmt.Errorf("%w: 未选择年份不一致的候选，不应使用 --confirm-year-mismatch/--mismatch-reason", ErrClaimYearMismatchNotApplicable)
	}

	count := 0
	if resolution != ClaimResolutionNewPending {
		if opt.CollectionCount == nil {
			return errors.New("proposal: claim collection count reader is nil")
		}
		k, err := opt.CollectionCount(ctx, cand.ID, opt.Kind)
		if err != nil {
			return fmt.Errorf("proposal: count collection items for release %s: %w", cand.ID, err)
		}
		count = k
	}

	if resolution == ClaimResolutionNewPending {
		if opt.AnotherCopy {
			return fmt.Errorf("%w: 尚无同类收藏，不需要 --another-copy", ErrClaimAnotherCopyNotNeeded)
		}
	} else {
		if opt.AnotherCopy && count == 0 {
			return fmt.Errorf("%w: 该 Release 尚无 %s 收藏，不需要 --another-copy", ErrClaimAnotherCopyNotNeeded, opt.Kind)
		}
		if !opt.AnotherCopy && count > 0 {
			return fmt.Errorf("%w: 该 Release 已有 %d 件 %s 收藏；如确为再次取得一份独立收藏，请加 --another-copy 重新生成提案；否则请取消",
				ErrClaimAnotherCopyRequired, count, opt.Kind)
		}
	}
	if opt.AnotherCopy && count > 0 {
		claim.Intent = ClaimIntentAdditional
		claim.ExistingCountAtPlan = count
		claim.ClaimOrdinal = count + 1
		claim.DuplicateConfirmation = true
	} else {
		claim.Intent = ClaimIntentInitial
		claim.ExistingCountAtPlan = 0
		claim.ClaimOrdinal = 1
		claim.DuplicateConfirmation = false
	}
	if err := ValidateCollectionClaim(claim); err != nil {
		return err
	}
	p.SchemaVersion = ProposalSchemaVersionV2
	p.CollectionClaim = &claim
	p.DBPath = opt.DBPath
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
				v := sanitizeSegment(tokens[name], opts.UnknownText)
				b.WriteString(v)
			case "year", "ext":
				if width != 0 {
					return "", fmt.Errorf("naming template %q: width is only allowed for track/disc", tmpl)
				}
				v := tokens[name]
				if v == "" {
					v = opts.UnknownText
				}
				b.WriteString(sanitizeSegment(v, opts.UnknownText))
			case "track", "disc":
				v := sanitizeSegment(tokens[name], opts.UnknownNumber)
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

// sanitizeSegment makes one interpolated value safe for a single path segment.
func sanitizeSegment(v, placeholder string) string {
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

// canonicalTarget normalizes a relative target path for collision checks:
// forward slashes, cleaned, no leading "./", case-folded (conservative for
// case-insensitive archive filesystems).
func CanonicalTargetPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = pathpkg.Clean(p)
	p = strings.TrimPrefix(p, "./")
	return strings.ToLower(p)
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
		canon := tagAliasToField[strings.ToLower(strings.TrimSpace(k))]
		if firstBatchFields[canon] {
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

func extractYear(date string) string {
	date = strings.TrimSpace(date)
	if len(date) >= 4 {
		if _, err := strconv.Atoi(date[:4]); err == nil {
			return date[:4]
		}
	}
	return ""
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

func worstStatus(statuses ...ProposalStatus) ProposalStatus {
	rank := func(s ProposalStatus) int {
		switch s {
		case StatusNeedsReview:
			return 3
		case StatusNewCandidate:
			return 2
		default:
			return 1
		}
	}
	worst := StatusConfirmed
	for _, s := range statuses {
		if rank(s) > rank(worst) {
			worst = s
		}
	}
	return worst
}

func dedupeAndSortArtistMatches(in []ArtistMatch) []ArtistMatch {
	seen := map[string]bool{}
	out := make([]ArtistMatch, 0, len(in))
	for _, m := range in {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func dedupeAndSortReleaseMatches(in []ReleaseMatch) []ReleaseMatch {
	seen := map[string]bool{}
	out := make([]ReleaseMatch, 0, len(in))
	for _, m := range in {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func joinArtistMatches(matches []ArtistMatch) string {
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
