package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// ProposalSchemaVersionV2 is the R-003b proposal schema carrying an optional
// collection_claim block. ProposalSchemaVersion ("proposal/v1") lives in
// proposal.go and remains the R-003a zero-write proposal schema.
const ProposalSchemaVersionV2 = "proposal/v2"

// Claim kinds, intents and release resolutions (R-003b task card §3/§5.6).
const (
	ClaimKindPhysical = "physical"
	ClaimKindDigital  = "digital"

	ClaimIntentInitial    = "initial"
	ClaimIntentAdditional = "additional"

	ClaimResolutionExistingConfirmed = "existing_confirmed"
	ClaimResolutionExistingPending   = "existing_pending"
	ClaimResolutionNewPending        = "new_pending"

	SelectionModeAutoMatched            = "auto_matched"
	SelectionModeHumanSelectedConfirmed = "human_selected_confirmed"
	SelectionModeHumanSelectedPending   = "human_selected_pending"
	SelectionModeNewLocal               = "new_local"
	EditionEvidenceLocalConsistent      = "local_evidence_consistent"
	EditionEvidenceHumanSelected        = "human_selected_candidate"
	EditionEvidenceHumanSelectedPending = "human_selected_pending"
	EditionEvidenceNewLocalPending      = "new_local_pending"
	maxClaimFreeTextRunes               = 2000
)

// Claim sentinel errors map to stable CLI exit codes in internal/app.
var (
	// ErrInvalidCollect marks an invalid --collect/claim flag combination.
	ErrInvalidCollect = errors.New("collect 参数无效")
	// ErrClaimYearMismatch means a year-mismatched candidate lacks an explicit
	// confirmation flag and non-empty reason.
	ErrClaimYearMismatch = errors.New("年份不一致需要 --confirm-year-mismatch 与 --mismatch-reason")
	// ErrClaimYearMismatchNotApplicable means year override flags were given
	// when no year mismatch exists.
	ErrClaimYearMismatchNotApplicable = errors.New("年份确认参数不适用")
	// ErrClaimAnotherCopyRequired means the release already has same-kind
	// collection items and --another-copy was not given.
	ErrClaimAnotherCopyRequired = errors.New("已有同类收藏需要 --another-copy")
	// ErrClaimAnotherCopyNotNeeded means --another-copy was given while no
	// same-kind collection item exists.
	ErrClaimAnotherCopyNotNeeded = errors.New("尚无同类收藏不需要 --another-copy")
	// ErrClaimField marks an invalid collection_claim field value.
	ErrClaimField = errors.New("collection_claim 字段无效")
)

var claimIDPattern = regexp.MustCompile(`^clm_[0-9a-f]{16}$`)

// CollectionClaim is the R-003b claim block embedded in proposal/v2. All
// fields participate in request_hash (the struct is marshaled in full; no
// omitempty) so any claim change requires a fresh approval.
type CollectionClaim struct {
	ClaimID                string `json:"claim_id"`
	Kind                   string `json:"kind"`
	Intent                 string `json:"intent"`
	ExistingCountAtPlan    int    `json:"existing_count_at_plan"`
	ClaimOrdinal           int    `json:"claim_ordinal"`
	ReleaseResolution      string `json:"release_resolution"`
	DuplicateConfirmation  bool   `json:"duplicate_confirmation"`
	YearMismatchOverridden bool   `json:"year_mismatch_overridden"`
	MismatchReason         string `json:"mismatch_reason"`
	AcquisitionChannel     string `json:"acquisition_channel"`
	AcquiredOn             string `json:"acquired_on"`
	Notes                  string `json:"notes"`
}

// ClaimOptions configures --collect planning. It is read-only input to
// BuildProposal; CollectionCount is a read-only lookup of existing
// collection_items for one (release_id, kind) pair.
type ClaimOptions struct {
	Kind                string
	NewRelease          bool
	AnotherCopy         bool
	ConfirmYearMismatch bool
	MismatchReason      string
	AcquisitionChannel  string
	AcquiredOn          string
	Notes               string
	DBPath              string
	// ClaimID is optional; empty means generate a fresh random clm_ id.
	ClaimID string
	// CollectionCount returns the number of existing collection_items with
	// release_id and kind. It is only called for existing releases.
	CollectionCount func(ctx context.Context, releaseID, kind string) (int, error)
}

// GenerateClaimID returns a fresh claim identifier: clm_ + 16 lowercase hex.
func GenerateClaimID() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("core: generate claim_id: %w", err)
	}
	return "clm_" + hex.EncodeToString(buf[:]), nil
}

// ValidClaimID reports whether id has the approved clm_<16hex> form.
func ValidClaimID(id string) bool { return claimIDPattern.MatchString(id) }

// ValidAcquiredOn reports whether s is empty or a strict calendar YYYY-MM-DD.
func ValidAcquiredOn(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, c := range []byte(s) {
		if i == 4 || i == 7 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return false
	}
	return t.Format("2006-01-02") == s
}

// NormalizeOptionalClaimFields applies the frozen trimming rules:
// acquisition_channel and acquired_on are trimmed; notes/mismatch_reason keep
// their original text when non-blank and become "" when blank.
func NormalizeOptionalClaimFields(channel, acquiredOn, notes, reason string) (string, string, string, string) {
	channel = strings.TrimSpace(channel)
	acquiredOn = strings.TrimSpace(acquiredOn)
	if strings.TrimSpace(notes) == "" {
		notes = ""
	}
	if strings.TrimSpace(reason) == "" {
		reason = ""
	}
	return channel, acquiredOn, notes, reason
}

// ValidateCollectionClaim checks semantic consistency of a claim block before
// planning or writing. It covers the same rules as the SQL CHECK constraints
// plus the optional field limits.
func ValidateCollectionClaim(c CollectionClaim) error {
	if !ValidClaimID(c.ClaimID) {
		return fmt.Errorf("%w: claim_id %q 必须匹配 clm_<16hex>", ErrClaimField, c.ClaimID)
	}
	if c.Kind != ClaimKindPhysical && c.Kind != ClaimKindDigital {
		return fmt.Errorf("%w: kind %q 必须为 physical 或 digital", ErrClaimField, c.Kind)
	}
	if c.Intent != ClaimIntentInitial && c.Intent != ClaimIntentAdditional {
		return fmt.Errorf("%w: intent %q 必须为 initial 或 additional", ErrClaimField, c.Intent)
	}
	if c.ExistingCountAtPlan < 0 {
		return fmt.Errorf("%w: existing_count_at_plan 不能小于 0", ErrClaimField)
	}
	if c.ClaimOrdinal != c.ExistingCountAtPlan+1 {
		return fmt.Errorf("%w: claim_ordinal (%d) 必须等于 existing_count_at_plan + 1 (%d)", ErrClaimField, c.ClaimOrdinal, c.ExistingCountAtPlan+1)
	}
	switch c.Intent {
	case ClaimIntentInitial:
		if c.ExistingCountAtPlan != 0 {
			return fmt.Errorf("%w: intent=initial 时 existing_count_at_plan 必须为 0", ErrClaimField)
		}
		if c.DuplicateConfirmation {
			return fmt.Errorf("%w: intent=initial 时 duplicate_confirmation 必须为 false", ErrClaimField)
		}
	case ClaimIntentAdditional:
		if c.ExistingCountAtPlan < 1 {
			return fmt.Errorf("%w: intent=additional 时 existing_count_at_plan 必须 >= 1", ErrClaimField)
		}
		if !c.DuplicateConfirmation {
			return fmt.Errorf("%w: intent=additional 时 duplicate_confirmation 必须为 true", ErrClaimField)
		}
	}
	switch c.ReleaseResolution {
	case ClaimResolutionExistingConfirmed, ClaimResolutionExistingPending, ClaimResolutionNewPending:
	default:
		return fmt.Errorf("%w: release_resolution %q 非法", ErrClaimField, c.ReleaseResolution)
	}
	if c.ReleaseResolution == ClaimResolutionNewPending {
		if c.Intent != ClaimIntentInitial || c.ExistingCountAtPlan != 0 || c.ClaimOrdinal != 1 {
			return fmt.Errorf("%w: new_pending 必须为 initial/0/1", ErrClaimField)
		}
	}
	if c.YearMismatchOverridden {
		if strings.TrimSpace(c.MismatchReason) == "" {
			return fmt.Errorf("%w: year_mismatch_overridden=true 需要非空 mismatch_reason", ErrClaimField)
		}
	} else if c.MismatchReason != "" {
		return fmt.Errorf("%w: year_mismatch_overridden=false 时 mismatch_reason 必须为空", ErrClaimField)
	}
	if utf8.RuneCountInString(c.MismatchReason) > maxClaimFreeTextRunes {
		return fmt.Errorf("%w: mismatch_reason 超过 %d 字符", ErrClaimField, maxClaimFreeTextRunes)
	}
	if utf8.RuneCountInString(c.Notes) > maxClaimFreeTextRunes {
		return fmt.Errorf("%w: notes 超过 %d 字符", ErrClaimField, maxClaimFreeTextRunes)
	}
	if !ValidAcquiredOn(c.AcquiredOn) {
		return fmt.Errorf("%w: acquired_on %q 必须为 YYYY-MM-DD（或留空）", ErrClaimField, c.AcquiredOn)
	}
	return nil
}

// ClaimEvidenceMapping returns the frozen selection_mode and
// edition_evidence_level for one release resolution. humanSelected indicates
// that a human explicitly chose the candidate (--choose-release).
func ClaimEvidenceMapping(resolution string, humanSelected bool) (selectionMode, evidenceLevel string, err error) {
	switch resolution {
	case ClaimResolutionExistingConfirmed:
		if humanSelected {
			return SelectionModeHumanSelectedConfirmed, EditionEvidenceHumanSelected, nil
		}
		return SelectionModeAutoMatched, EditionEvidenceLocalConsistent, nil
	case ClaimResolutionExistingPending:
		if !humanSelected {
			return "", "", fmt.Errorf("%w: existing_pending 必须由人工显式选择", ErrClaimField)
		}
		return SelectionModeHumanSelectedPending, EditionEvidenceHumanSelectedPending, nil
	case ClaimResolutionNewPending:
		return SelectionModeNewLocal, EditionEvidenceNewLocalPending, nil
	default:
		return "", "", fmt.Errorf("%w: release_resolution %q 非法", ErrClaimField, resolution)
	}
}
