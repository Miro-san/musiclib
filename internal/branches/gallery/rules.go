package gallery

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const curationWindow = 30 * 24 * time.Hour

// EvaluateArtistBadges evaluates the three studio-album completion badges for an
// artist. Non-studio works (EP, live, compilation, single, soundtrack) and
// classical compositions are excluded from all three evaluations.
func EvaluateArtistBadges(input ArtistBadgeInput) ArtistBadgeState {
	var state ArtistBadgeState
	studioKnown := 0
	for _, w := range input.Works {
		if w.Kind == WorkKindComposition || w.ReleaseType != ReleaseTypeStudio {
			continue
		}
		studioKnown++
		if w.Owned {
			state.StudioOwned++
			if strings.TrimSpace(w.PlaybackStatus) == PlaybackStatusPlayable &&
				strings.TrimSpace(w.BackupStatus) == BackupStatusBackedUp {
				state.LosslessVerifiedCount++
			}
		}
		if w.VinylAvailable {
			state.VinylTotal++
			if w.HasVinylCopy {
				state.VinylOwned++
			}
		}
	}

	unownedStudio := studioKnown - state.StudioOwned
	wishlistStudio := max(input.StudioWishlistCount, 0)
	if input.StudioTotalOverride > 0 {
		state.StudioTotal = input.StudioTotalOverride
		state.StudioComplete = state.StudioOwned >= state.StudioTotal
	} else if wishlistStudio > 0 || unownedStudio > 0 {
		state.StudioTotal = studioKnown + wishlistStudio
		state.StudioComplete = false
	} else {
		state.StudioTotal = 0
		state.StudioComplete = false
	}

	state.VinylComplete = state.VinylTotal > 0 && state.VinylOwned == state.VinylTotal
	state.LosslessVerified = state.StudioOwned > 0 && state.LosslessVerifiedCount == state.StudioOwned
	return state
}

// SelectTodayCuration builds the daily curation shelves without fabricating
// missing history or anniversary entries. Returned slices are always non-nil.
func SelectTodayCuration(now time.Time, works []WorkCurationInput, celebrations []ArtistCelebrationInput) TodayCuration {
	curation := TodayCuration{
		OnThisDay:    []OnThisDayItem{},
		SetCompleted: []SetCompletedItem{},
		LongUnplayed: []LongUnplayedItem{},
	}

	nowMonth := now.Month()
	nowDay := now.Day()
	dayMatches := make([]OnThisDayItem, 0)
	monthMatches := make([]OnThisDayItem, 0)

	type unplayedEntry struct {
		item    LongUnplayedItem
		elapsed time.Duration
	}
	unplayed := make([]unplayedEntry, 0)

	for _, w := range works {
		if yr, mo, day, hasDay, ok := parseReleaseDate(w.FirstReleaseDate); ok {
			releaseYear := w.FirstReleaseYear
			if releaseYear <= 0 {
				releaseYear = yr
			}
			if mo == nowMonth {
				if hasDay && day == nowDay {
					dayMatches = append(dayMatches, OnThisDayItem{
						WorkID:           w.WorkID,
						Title:            w.Title,
						ArtistID:         w.ArtistID,
						ArtistName:       w.ArtistName,
						ReleaseYear:      releaseYear,
						FirstReleaseDate: strings.TrimSpace(w.FirstReleaseDate),
						MatchPrecision:   "day",
					})
				} else {
					monthMatches = append(monthMatches, OnThisDayItem{
						WorkID:           w.WorkID,
						Title:            w.Title,
						ArtistID:         w.ArtistID,
						ArtistName:       w.ArtistName,
						ReleaseYear:      releaseYear,
						FirstReleaseDate: strings.TrimSpace(w.FirstReleaseDate),
						MatchPrecision:   "month",
					})
				}
			}
		}

		if viewedAt, ok := parseRFC3339(w.LastViewedAt); ok {
			elapsed := now.Sub(viewedAt)
			if elapsed > curationWindow {
				unplayed = append(unplayed, unplayedEntry{
					item: LongUnplayedItem{
						WorkID:       w.WorkID,
						Title:        w.Title,
						ArtistID:     w.ArtistID,
						ArtistName:   w.ArtistName,
						LastViewedAt: strings.TrimSpace(w.LastViewedAt),
						DaysUnviewed: int(elapsed / (24 * time.Hour)),
					},
					elapsed: elapsed,
				})
			}
		}
	}

	if len(dayMatches) > 0 {
		curation.OnThisDay = dayMatches
	} else if len(monthMatches) > 0 {
		curation.OnThisDay = monthMatches
	}
	sort.Slice(curation.OnThisDay, func(i, j int) bool {
		a, b := curation.OnThisDay[i], curation.OnThisDay[j]
		if a.ReleaseYear != b.ReleaseYear {
			return a.ReleaseYear < b.ReleaseYear
		}
		if a.FirstReleaseDate != b.FirstReleaseDate {
			return a.FirstReleaseDate < b.FirstReleaseDate
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.WorkID < b.WorkID
	})

	sort.Slice(unplayed, func(i, j int) bool {
		if unplayed[i].elapsed != unplayed[j].elapsed {
			return unplayed[i].elapsed > unplayed[j].elapsed
		}
		return unplayed[i].item.WorkID < unplayed[j].item.WorkID
	})
	for _, entry := range unplayed {
		curation.LongUnplayed = append(curation.LongUnplayed, entry.item)
	}

	type completedEntry struct {
		item SetCompletedItem
		at   time.Time
	}
	completed := make([]completedEntry, 0)
	for _, c := range celebrations {
		candidates := []struct {
			badge CelebrationKind
			raw   string
		}{
			{CelebrationStudio, c.CelebratedStudioAt},
			{CelebrationVinyl, c.CelebratedVinylAt},
			{CelebrationLossless, c.CelebratedLosslessAt},
		}
		for _, cand := range candidates {
			at, ok := parseRFC3339(cand.raw)
			if !ok {
				continue
			}
			if !at.After(now) && now.Sub(at) <= curationWindow {
				completed = append(completed, completedEntry{
					item: SetCompletedItem{
						ArtistID:     c.ArtistID,
						ArtistName:   c.ArtistName,
						Badge:        cand.badge,
						CelebratedAt: strings.TrimSpace(cand.raw),
					},
					at: at,
				})
			}
		}
	}
	sort.Slice(completed, func(i, j int) bool {
		if !completed[i].at.Equal(completed[j].at) {
			return completed[i].at.After(completed[j].at)
		}
		if completed[i].item.ArtistID != completed[j].item.ArtistID {
			return completed[i].item.ArtistID < completed[j].item.ArtistID
		}
		return completed[i].item.Badge < completed[j].item.Badge
	})
	for _, entry := range completed {
		curation.SetCompleted = append(curation.SetCompleted, entry.item)
	}

	return curation
}

// ResolveArchiveTier cleans blank and placeholder values ("待核对") and
// resolves the three-level archive tier: editorial / credits / minimal.
// Any release whose status is not "confirmed" degrades to minimal.
func ResolveArchiveTier(credits []CreditEntry, linerNotes string, releaseStatus string) ArchiveTierResult {
	status := strings.TrimSpace(releaseStatus)
	cleanedNotes := cleanArchiveText(linerNotes)
	cleanedCredits := make([]CreditEntry, 0, len(credits))
	for _, c := range credits {
		role := cleanArchiveText(c.Role)
		value := cleanArchiveText(c.Value)
		if role == "" || value == "" {
			continue
		}
		cleanedCredits = append(cleanedCredits, CreditEntry{
			Role:  role,
			Value: value,
		})
	}

	tier := ArchiveTierMinimal
	if status == ReleaseStatusConfirmed {
		switch {
		case cleanedNotes != "":
			tier = ArchiveTierEditorial
		case len(cleanedCredits) > 0:
			tier = ArchiveTierCredits
		default:
			tier = ArchiveTierMinimal
		}
	}

	return ArchiveTierResult{
		Tier:          tier,
		Credits:       cleanedCredits,
		LinerNotes:    cleanedNotes,
		ReleaseStatus: status,
	}
}

// ParseCreditsJSON decodes credits_json stored as either an array of
// {role, value}/{role, name} objects or a flat string map {role: value}.
func ParseCreditsJSON(raw string) ([]CreditEntry, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return []CreditEntry{}, nil
	}

	switch trimmed[0] {
	case '[':
		var items []struct {
			Role  string `json:"role"`
			Value string `json:"value"`
			Name  string `json:"name"`
		}
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return nil, fmt.Errorf("%w: invalid credits array json: %v", ErrInvalidGalleryInput, err)
		}
		out := make([]CreditEntry, 0, len(items))
		for _, it := range items {
			val := it.Value
			if strings.TrimSpace(val) == "" {
				val = it.Name
			}
			out = append(out, CreditEntry{Role: it.Role, Value: val})
		}
		return out, nil
	case '{':
		var m map[string]string
		if err := json.Unmarshal([]byte(trimmed), &m); err != nil {
			return nil, fmt.Errorf("%w: invalid credits object json: %v", ErrInvalidGalleryInput, err)
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]CreditEntry, 0, len(keys))
		for _, k := range keys {
			out = append(out, CreditEntry{Role: k, Value: m[k]})
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: credits json must be an array or object", ErrInvalidGalleryInput)
	}
}

// ValidateTrackRange validates optional disc/track start and end bounds on a
// gallery_release_contents row. It mirrors the table's CHECK constraints.
func ValidateTrackRange(discStart, trackStart, discEnd, trackEnd *int) error {
	for _, item := range []struct {
		name string
		val  *int
	}{
		{"disc_start", discStart},
		{"track_start", trackStart},
		{"disc_end", discEnd},
		{"track_end", trackEnd},
	} {
		if item.val != nil && *item.val < 1 {
			return fmt.Errorf("%w: %s must be >= 1", ErrInvalidGalleryInput, item.name)
		}
	}

	if discStart != nil && trackStart != nil && discEnd != nil && trackEnd != nil {
		if *discEnd < *discStart || (*discEnd == *discStart && *trackEnd < *trackStart) {
			return fmt.Errorf("%w: track range end precedes start", ErrInvalidGalleryInput)
		}
		return nil
	}
	if (discStart == nil || discEnd == nil) && trackStart != nil && trackEnd != nil {
		if *trackEnd < *trackStart {
			return fmt.Errorf("%w: track_end must be >= track_start", ErrInvalidGalleryInput)
		}
	}
	if discStart != nil && discEnd != nil && (trackStart == nil || trackEnd == nil) {
		if *discEnd < *discStart {
			return fmt.Errorf("%w: disc_end must be >= disc_start", ErrInvalidGalleryInput)
		}
	}
	return nil
}

// ParsePerformersJSON decodes gallery_recordings.performers_json into a
// normalized slice of Performer entries. Empty or null input returns a non-nil
// empty slice.
func ParsePerformersJSON(raw string) ([]Performer, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return []Performer{}, nil
	}
	var items []Performer
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return nil, fmt.Errorf("%w: invalid performers json: %v", ErrInvalidGalleryInput, err)
	}
	out := make([]Performer, 0, len(items))
	for _, it := range items {
		it.Name = strings.TrimSpace(it.Name)
		if !ValidPerformerRole(it.Role) {
			return nil, fmt.Errorf("%w: invalid performer role %q", ErrInvalidGalleryInput, it.Role)
		}
		if it.Name == "" {
			return nil, fmt.Errorf("%w: performer name is required", ErrInvalidGalleryInput)
		}
		out = append(out, it)
	}
	return out, nil
}

func cleanArchiveText(s string) string {
	trimmed := strings.TrimSpace(s)
	switch trimmed {
	case "", "待核对", "（待核对）", "(待核对)", "【待核对】", "[待核对]":
		return ""
	default:
		return trimmed
	}
}

func parseReleaseDate(raw string) (year int, month time.Month, day int, hasDay bool, ok bool) {
	s := strings.TrimSpace(raw)
	switch len(s) {
	case 10:
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return 0, 0, 0, false, false
		}
		return t.Year(), t.Month(), t.Day(), true, true
	case 7:
		t, err := time.Parse("2006-01", s)
		if err != nil {
			return 0, 0, 0, false, false
		}
		return t.Year(), t.Month(), 0, false, true
	default:
		return 0, 0, 0, false, false
	}
}

func parseRFC3339(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}
