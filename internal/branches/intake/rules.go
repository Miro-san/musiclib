package intake

import (
	"fmt"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
)

// EvaluatePreview computes the pure preflight decision for a validated
// IntakeItem given read-only matches loaded from the local ledger and gallery.
func EvaluatePreview(item IntakeItem, ctx PreviewContext) PreviewDecision {
	dec := PreviewDecision{
		Status:          StatusReady,
		ReleaseStatus:   core.ReleasePendingConfirmation,
		MatchedArtists:  nonNilSlice(ctx.ExactArtists),
		MatchedReleases: []ExistingReleaseSummary{},
		MatchedWorks:    nonNilSlice(ctx.WorkMatches),
		CoverCandidates: BuildCoverCandidates(item),
		Warnings:        []string{},
	}

	// K3: Only releases backed by a confirmed external edition ID (Discogs release
	// ID or MusicBrainz MBID) are promoted to confirmed.
	if item.DiscogsReleaseID > 0 || strings.TrimSpace(item.MBID) != "" {
		dec.ReleaseStatus = core.ReleaseConfirmed
	}

	// K5: Reuse only when there is a single exact Artist match; never auto-merge
	// homonymous artists.
	switch len(ctx.ExactArtists) {
	case 1:
		dec.ArtistAction = ArtistReuseExact
		dec.MatchedArtistID = ctx.ExactArtists[0].ID
		dec.MatchedArtistName = ctx.ExactArtists[0].CanonicalName
	case 0:
		dec.ArtistAction = ArtistCreateNew
	default:
		dec.ArtistAction = ArtistCreateNew
		dec.Warnings = append(dec.Warnings,
			fmt.Sprintf("found %d exact-name artists for %q; per K5 a new artist will be created instead of auto-merging", len(ctx.ExactArtists), item.Artist))
	}

	// 1. Exact duplicate edition match (discogs_release_id / mbid / barcode).
	if len(ctx.DuplicateReleases) > 0 {
		dec.ConflictKind = ConflictDuplicateEdition
		dec.RecommendedResolution = ResolutionAddCopy
		dec.MatchedReleases = nonNilSlice(ctx.DuplicateReleases)

		if item.Resolution == ResolutionAddCopy {
			target := strings.TrimSpace(item.TargetReleaseID)
			if target == "" && len(ctx.DuplicateReleases) == 1 {
				target = ctx.DuplicateReleases[0].ReleaseID
			}
			if target != "" {
				dec.Status = StatusReady
				dec.EffectiveResolution = ResolutionAddCopy
				dec.TargetReleaseID = target
			} else {
				dec.Status = StatusNeedsDecision
				dec.Warnings = append(dec.Warnings,
					"multiple duplicate editions found; specify target_release_id with resolution=add_copy")
			}
		} else {
			dec.Status = StatusNeedsDecision
			dec.Warnings = append(dec.Warnings,
				fmt.Sprintf("duplicate edition detected (%d matching release(s)); pass resolution=add_copy to add another copy", len(ctx.DuplicateReleases)))
		}
		return dec
	}

	// 2. Existing work / same artist+title release match (e.g. digital edition exists).
	if len(ctx.WorkMatches) > 0 || len(ctx.SameTitleReleases) > 0 {
		dec.ConflictKind = ConflictExistingWorkMatch
		dec.RecommendedResolution = ResolutionLinkSameWork
		dec.MatchedReleases = dedupeReleaseSummaries(ctx.WorkMatches, ctx.SameTitleReleases)

		defaultWorkID := ""
		if len(ctx.WorkMatches) > 0 {
			defaultWorkID = ctx.WorkMatches[0].WorkID
		} else {
			for _, r := range ctx.SameTitleReleases {
				if r.WorkID != "" {
					defaultWorkID = r.WorkID
					break
				}
			}
		}

		switch item.Resolution {
		case "":
			dec.Status = StatusNeedsDecision
			dec.EffectiveResolution = ResolutionLinkSameWork
			dec.ProposedWorkID = defaultWorkID
			dec.Warnings = append(dec.Warnings,
				"matching work/album already exists; recommended resolution is link_same_work (or pass attach_existing_release / new_work)")
		case ResolutionLinkSameWork:
			dec.Status = StatusReady
			dec.EffectiveResolution = ResolutionLinkSameWork
			dec.ProposedWorkID = firstNonEmpty(item.TargetWorkID, defaultWorkID)
		case ResolutionAttachExistingRelease:
			target := strings.TrimSpace(item.TargetReleaseID)
			if target == "" && len(dec.MatchedReleases) == 1 {
				target = dec.MatchedReleases[0].ReleaseID
			}
			if target != "" {
				dec.Status = StatusReady
				dec.EffectiveResolution = ResolutionAttachExistingRelease
				dec.TargetReleaseID = target
			} else {
				dec.Status = StatusNeedsDecision
				dec.Warnings = append(dec.Warnings,
					"target_release_id is required for attach_existing_release when multiple matching releases exist")
			}
		case ResolutionNewWork:
			dec.Status = StatusReady
			dec.EffectiveResolution = ResolutionNewWork
			dec.ProposedWorkID = ""
		case ResolutionAddCopy:
			if target := strings.TrimSpace(item.TargetReleaseID); target != "" {
				dec.Status = StatusReady
				dec.EffectiveResolution = ResolutionAddCopy
				dec.TargetReleaseID = target
			} else {
				dec.Status = StatusNeedsDecision
				dec.Warnings = append(dec.Warnings,
					"target_release_id is required for resolution=add_copy")
			}
		}
		return dec
	}

	// 3. No conflict detected.
	dec.ConflictKind = ConflictNone
	switch item.Resolution {
	case "":
		dec.Status = StatusReady
	case ResolutionLinkSameWork:
		dec.Status = StatusReady
		dec.EffectiveResolution = ResolutionLinkSameWork
		dec.ProposedWorkID = strings.TrimSpace(item.TargetWorkID)
	case ResolutionNewWork:
		dec.Status = StatusReady
		dec.EffectiveResolution = ResolutionNewWork
	case ResolutionAttachExistingRelease:
		if target := strings.TrimSpace(item.TargetReleaseID); target != "" {
			dec.Status = StatusReady
			dec.EffectiveResolution = ResolutionAttachExistingRelease
			dec.TargetReleaseID = target
		} else {
			dec.Status = StatusNeedsDecision
			dec.Warnings = append(dec.Warnings, "target_release_id is required for resolution=attach_existing_release")
		}
	case ResolutionAddCopy:
		if target := strings.TrimSpace(item.TargetReleaseID); target != "" {
			dec.Status = StatusReady
			dec.EffectiveResolution = ResolutionAddCopy
			dec.TargetReleaseID = target
		} else {
			dec.Status = StatusNeedsDecision
			dec.Warnings = append(dec.Warnings, "target_release_id is required for resolution=add_copy")
		}
	}
	return dec
}

func dedupeReleaseSummaries(works []ExistingWorkSummary, extra []ExistingReleaseSummary) []ExistingReleaseSummary {
	seen := make(map[string]bool)
	out := make([]ExistingReleaseSummary, 0, len(extra))
	for _, w := range works {
		for _, r := range w.Releases {
			if seen[r.ReleaseID] {
				continue
			}
			seen[r.ReleaseID] = true
			out = append(out, r)
		}
	}
	for _, r := range extra {
		if seen[r.ReleaseID] {
			continue
		}
		seen[r.ReleaseID] = true
		out = append(out, r)
	}
	return out
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	out := make([]T, len(in))
	copy(out, in)
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
