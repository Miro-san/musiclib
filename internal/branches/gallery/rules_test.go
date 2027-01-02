package gallery

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestEvaluateArtistBadges(t *testing.T) {
	t.Run("empty set never triggers any badge", func(t *testing.T) {
		got := EvaluateArtistBadges(ArtistBadgeInput{ArtistID: "a1"})
		want := ArtistBadgeState{}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("non-studio works are excluded from all three badges", func(t *testing.T) {
		got := EvaluateArtistBadges(ArtistBadgeInput{
			ArtistID: "a1",
			Works: []ArtistWorkBadgeInput{
				{WorkID: "s1", ReleaseType: ReleaseTypeStudio, Owned: true, VinylAvailable: true, HasVinylCopy: true, PlaybackStatus: "playable", BackupStatus: "backed_up"},
				{WorkID: "ep1", ReleaseType: ReleaseTypeEP, Owned: false, VinylAvailable: true, HasVinylCopy: false, PlaybackStatus: "", BackupStatus: ""},
				{WorkID: "live1", ReleaseType: ReleaseTypeLive, Owned: true, VinylAvailable: true, HasVinylCopy: false, PlaybackStatus: "unplayable", BackupStatus: "single_copy_only"},
				{WorkID: "comp1", ReleaseType: ReleaseTypeCompilation, Owned: false, VinylAvailable: true, HasVinylCopy: false},
				{WorkID: "sg1", ReleaseType: ReleaseTypeSingle, Owned: false, VinylAvailable: true, HasVinylCopy: false},
				{WorkID: "ost1", ReleaseType: ReleaseTypeSoundtrack, Owned: false, VinylAvailable: true, HasVinylCopy: false},
			},
		})
		if got.StudioComplete || got.StudioOwned != 1 || got.StudioTotal != 0 {
			t.Fatalf("studio badge without override/wishlist = (%d/%d complete=%v), want 1/0 false", got.StudioOwned, got.StudioTotal, got.StudioComplete)
		}
		if !got.VinylComplete || got.VinylOwned != 1 || got.VinylTotal != 1 {
			t.Fatalf("vinyl badge = (%d/%d complete=%v), want 1/1 true", got.VinylOwned, got.VinylTotal, got.VinylComplete)
		}
		if !got.LosslessVerified || got.LosslessVerifiedCount != 1 {
			t.Fatalf("lossless badge = (%d verified=%v), want 1 true", got.LosslessVerifiedCount, got.LosslessVerified)
		}
	})

	t.Run("studioTotalOverride > 0 determines completion, unset uses wishlist or returns 0/false", func(t *testing.T) {
		base := []ArtistWorkBadgeInput{
			{WorkID: "s1", ReleaseType: ReleaseTypeStudio, Owned: true},
			{WorkID: "s2", ReleaseType: ReleaseTypeStudio, Owned: true},
		}
		override := EvaluateArtistBadges(ArtistBadgeInput{ArtistID: "a1", StudioTotalOverride: 3, Works: base})
		if override.StudioTotal != 3 || override.StudioOwned != 2 || override.StudioComplete {
			t.Fatalf("override got %+v, want 2/3 false", override)
		}
		met := EvaluateArtistBadges(ArtistBadgeInput{ArtistID: "a1", StudioTotalOverride: 2, Works: base})
		if met.StudioTotal != 2 || !met.StudioComplete {
			t.Fatalf("met got %+v, want 2/2 true", met)
		}
		zeroNoWish := EvaluateArtistBadges(ArtistBadgeInput{ArtistID: "a1", StudioTotalOverride: 0, Works: base})
		if zeroNoWish.StudioTotal != 0 || zeroNoWish.StudioOwned != 2 || zeroNoWish.StudioComplete {
			t.Fatalf("zero override without wishlist got %+v, want 2/0 false", zeroNoWish)
		}
		zeroWithWish := EvaluateArtistBadges(ArtistBadgeInput{ArtistID: "a1", StudioTotalOverride: 0, StudioWishlistCount: 2, Works: base})
		if zeroWithWish.StudioTotal != 4 || zeroWithWish.StudioOwned != 2 || zeroWithWish.StudioComplete {
			t.Fatalf("zero override with wishlist=2 got %+v, want 2/4 false", zeroWithWish)
		}
		unownedKnown := EvaluateArtistBadges(ArtistBadgeInput{
			ArtistID: "a1",
			Works: []ArtistWorkBadgeInput{
				{WorkID: "s1", ReleaseType: ReleaseTypeStudio, Owned: true},
				{WorkID: "s2", ReleaseType: ReleaseTypeStudio, Owned: false},
			},
		})
		if unownedKnown.StudioTotal != 2 || unownedKnown.StudioOwned != 1 || unownedKnown.StudioComplete {
			t.Fatalf("unowned known studio work got %+v, want 1/2 false", unownedKnown)
		}
	})

	t.Run("vinyl_available=false does not block, and all-false does not trigger", func(t *testing.T) {
		got := EvaluateArtistBadges(ArtistBadgeInput{
			ArtistID: "a1",
			Works: []ArtistWorkBadgeInput{
				{WorkID: "s1", ReleaseType: ReleaseTypeStudio, Owned: true, VinylAvailable: true, HasVinylCopy: true},
				{WorkID: "s2", ReleaseType: ReleaseTypeStudio, Owned: true, VinylAvailable: false, HasVinylCopy: false},
			},
		})
		if !got.VinylComplete || got.VinylOwned != 1 || got.VinylTotal != 1 {
			t.Fatalf("got %+v, want vinyl 1/1 true", got)
		}

		noneAvailable := EvaluateArtistBadges(ArtistBadgeInput{
			ArtistID: "a1",
			Works: []ArtistWorkBadgeInput{
				{WorkID: "s1", ReleaseType: ReleaseTypeStudio, Owned: true, VinylAvailable: false, HasVinylCopy: false},
			},
		})
		if noneAvailable.VinylComplete || noneAvailable.VinylTotal != 0 {
			t.Fatalf("all vinyl_available=false triggered badge: %+v", noneAvailable)
		}
	})

	t.Run("playable but not backed_up does not trigger losslessVerified", func(t *testing.T) {
		got := EvaluateArtistBadges(ArtistBadgeInput{
			ArtistID: "a1",
			Works: []ArtistWorkBadgeInput{
				{WorkID: "s1", ReleaseType: ReleaseTypeStudio, Owned: true, PlaybackStatus: "playable", BackupStatus: "backed_up"},
				{WorkID: "s2", ReleaseType: ReleaseTypeStudio, Owned: true, PlaybackStatus: "playable", BackupStatus: "single_copy_only"},
			},
		})
		if got.LosslessVerified || got.LosslessVerifiedCount != 1 {
			t.Fatalf("got %+v, want count=1 verified=false", got)
		}
	})

	t.Run("composition works are excluded from pop studio badges", func(t *testing.T) {
		got := EvaluateArtistBadges(ArtistBadgeInput{
			ArtistID:            "a1",
			StudioTotalOverride: 1,
			Works: []ArtistWorkBadgeInput{
				{WorkID: "s1", Kind: WorkKindAlbum, ReleaseType: ReleaseTypeStudio, Owned: true, VinylAvailable: true, HasVinylCopy: true, PlaybackStatus: "playable", BackupStatus: "backed_up"},
				{WorkID: "comp-bwv988", Kind: WorkKindComposition, ReleaseType: ReleaseTypeStudio, Owned: false, VinylAvailable: true, HasVinylCopy: false},
			},
		})
		if !got.StudioComplete || got.StudioOwned != 1 || got.StudioTotal != 1 {
			t.Fatalf("studio badge = %+v, want 1/1 true", got)
		}
		if !got.VinylComplete || got.VinylOwned != 1 || got.VinylTotal != 1 {
			t.Fatalf("vinyl badge = %+v, want 1/1 true", got)
		}
		if !got.LosslessVerified {
			t.Fatalf("lossless badge should be true: %+v", got)
		}
	})

	t.Run("unowned studio album does not block losslessVerified for owned set", func(t *testing.T) {
		got := EvaluateArtistBadges(ArtistBadgeInput{
			ArtistID: "a1",
			Works: []ArtistWorkBadgeInput{
				{WorkID: "s1", ReleaseType: ReleaseTypeStudio, Owned: true, PlaybackStatus: "playable", BackupStatus: "backed_up"},
				{WorkID: "s2", ReleaseType: ReleaseTypeStudio, Owned: false, PlaybackStatus: "", BackupStatus: ""},
			},
		})
		if got.StudioComplete {
			t.Fatalf("studio should be incomplete: %+v", got)
		}
		if !got.LosslessVerified || got.LosslessVerifiedCount != 1 {
			t.Fatalf("lossless should be verified for owned set: %+v", got)
		}
	})
}

func TestSelectTodayCuration(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	t.Run("empty input returns non-nil empty slices and never fabricates", func(t *testing.T) {
		got := SelectTodayCuration(now, nil, nil)
		if got.OnThisDay == nil || len(got.OnThisDay) != 0 {
			t.Fatalf("OnThisDay = %#v, want non-nil empty slice", got.OnThisDay)
		}
		if got.SetCompleted == nil || len(got.SetCompleted) != 0 {
			t.Fatalf("SetCompleted = %#v, want non-nil empty slice", got.SetCompleted)
		}
		if got.LongUnplayed == nil || len(got.LongUnplayed) != 0 {
			t.Fatalf("LongUnplayed = %#v, want non-nil empty slice", got.LongUnplayed)
		}
	})

	t.Run("exact day matches take priority and sort by year asc", func(t *testing.T) {
		works := []WorkCurationInput{
			{WorkID: "w-new", Title: "New", FirstReleaseYear: 2005, FirstReleaseDate: "2005-12-29"},
			{WorkID: "w-old", Title: "Old", FirstReleaseDate: "1997-12-29"},
			{WorkID: "w-month", Title: "MonthOnly", FirstReleaseYear: 1999, FirstReleaseDate: "1999-12"},
			{WorkID: "w-bad", Title: "BadDate", FirstReleaseDate: "1999-02-30"},
		}
		got := SelectTodayCuration(now, works, nil)
		if len(got.OnThisDay) != 2 {
			t.Fatalf("OnThisDay len = %d, want 2: %+v", len(got.OnThisDay), got.OnThisDay)
		}
		if got.OnThisDay[0].WorkID != "w-old" || got.OnThisDay[0].ReleaseYear != 1997 || got.OnThisDay[0].MatchPrecision != "day" {
			t.Fatalf("first match = %+v", got.OnThisDay[0])
		}
		if got.OnThisDay[1].WorkID != "w-new" || got.OnThisDay[1].ReleaseYear != 2005 || got.OnThisDay[1].MatchPrecision != "day" {
			t.Fatalf("second match = %+v", got.OnThisDay[1])
		}
	})

	t.Run("falls back to same month when no exact day match", func(t *testing.T) {
		works := []WorkCurationInput{
			{WorkID: "w-other-day", Title: "OtherDay", FirstReleaseYear: 2001, FirstReleaseDate: "2001-12-06"},
			{WorkID: "w-ym", Title: "YearMonth", FirstReleaseDate: "1998-12"},
			{WorkID: "w-other-month", Title: "Nov", FirstReleaseDate: "2000-11-29"},
			{WorkID: "w-empty", Title: "NoDate", FirstReleaseDate: ""},
		}
		got := SelectTodayCuration(now, works, nil)
		if len(got.OnThisDay) != 2 {
			t.Fatalf("OnThisDay len = %d, want 2: %+v", len(got.OnThisDay), got.OnThisDay)
		}
		if got.OnThisDay[0].WorkID != "w-ym" || got.OnThisDay[0].MatchPrecision != "month" || got.OnThisDay[0].ReleaseYear != 1998 {
			t.Fatalf("first fallback = %+v", got.OnThisDay[0])
		}
		if got.OnThisDay[1].WorkID != "w-other-day" || got.OnThisDay[1].MatchPrecision != "month" {
			t.Fatalf("second fallback = %+v", got.OnThisDay[1])
		}
	})

	t.Run("30-day windows for celebrations and long unplayed", func(t *testing.T) {
		exactly30d := now.Add(-30 * 24 * time.Hour).Format(time.RFC3339)
		over30d := now.Add(-30*24*time.Hour - time.Second).Format(time.RFC3339)
		days45 := now.Add(-45 * 24 * time.Hour).Format(time.RFC3339)
		days10 := now.Add(-10 * 24 * time.Hour).Format(time.RFC3339)
		future := now.Add(time.Hour).Format(time.RFC3339)

		works := []WorkCurationInput{
			{WorkID: "w-never", Title: "NeverViewed", LastViewedAt: ""},
			{WorkID: "w-bad-ts", Title: "BadTS", LastViewedAt: "not-a-timestamp"},
			{WorkID: "w-30d", Title: "Boundary30d", LastViewedAt: exactly30d},
			{WorkID: "w-over30d", Title: "Over30d", LastViewedAt: over30d},
			{WorkID: "w-45d", Title: "Days45", LastViewedAt: days45},
			{WorkID: "w-future", Title: "Future", LastViewedAt: future},
		}
		celebrations := []ArtistCelebrationInput{
			{
				ArtistID:             "a1",
				ArtistName:           "Artist 1",
				CelebratedStudioAt:   days10,
				CelebratedVinylAt:    exactly30d,
				CelebratedLosslessAt: over30d,
			},
			{
				ArtistID:             "a2",
				ArtistName:           "Artist 2",
				CelebratedStudioAt:   future,
				CelebratedVinylAt:    "invalid",
				CelebratedLosslessAt: "",
			},
		}

		got := SelectTodayCuration(now, works, celebrations)
		if len(got.SetCompleted) != 2 {
			t.Fatalf("SetCompleted = %+v, want 2 entries", got.SetCompleted)
		}
		if got.SetCompleted[0].Badge != CelebrationStudio || got.SetCompleted[1].Badge != CelebrationVinyl {
			t.Fatalf("SetCompleted order = %+v, want studio then vinyl", got.SetCompleted)
		}

		if len(got.LongUnplayed) != 2 {
			t.Fatalf("LongUnplayed = %+v, want 2 entries", got.LongUnplayed)
		}
		if got.LongUnplayed[0].WorkID != "w-45d" || got.LongUnplayed[0].DaysUnviewed != 45 {
			t.Fatalf("first unplayed = %+v, want w-45d (45 days)", got.LongUnplayed[0])
		}
		if got.LongUnplayed[1].WorkID != "w-over30d" || got.LongUnplayed[1].DaysUnviewed != 30 {
			t.Fatalf("second unplayed = %+v, want w-over30d (30 days)", got.LongUnplayed[1])
		}
	})
}

func TestResolveArchiveTier(t *testing.T) {
	t.Run("editorial when confirmed with real liner notes", func(t *testing.T) {
		res := ResolveArchiveTier(
			[]CreditEntry{{Role: "Producer", Value: "David Tao"}, {Role: "Mix", Value: "待核对"}},
			"  Recorded in Los Angeles.  ",
			ReleaseStatusConfirmed,
		)
		if res.Tier != ArchiveTierEditorial {
			t.Fatalf("tier = %q, want editorial", res.Tier)
		}
		if res.LinerNotes != "Recorded in Los Angeles." {
			t.Fatalf("liner notes = %q", res.LinerNotes)
		}
		if !reflect.DeepEqual(res.Credits, []CreditEntry{{Role: "Producer", Value: "David Tao"}}) {
			t.Fatalf("credits = %+v", res.Credits)
		}
	})

	t.Run("degrades to credits when liner notes empty or placeholder", func(t *testing.T) {
		for _, notes := range []string{"", "   ", "待核对", "（待核对）", "[待核对]"} {
			res := ResolveArchiveTier(
				[]CreditEntry{{Role: "Producer", Value: "Jim Lee"}, {Role: "", Value: "EmptyRole"}, {Role: "Master", Value: "(待核对)"}},
				notes,
				ReleaseStatusConfirmed,
			)
			if res.Tier != ArchiveTierCredits {
				t.Fatalf("notes=%q: tier = %q, want credits", notes, res.Tier)
			}
			if res.LinerNotes != "" {
				t.Fatalf("notes=%q: cleaned liner notes = %q, want empty", notes, res.LinerNotes)
			}
			if len(res.Credits) != 1 || res.Credits[0].Role != "Producer" {
				t.Fatalf("notes=%q: credits = %+v", notes, res.Credits)
			}
		}
	})

	t.Run("degrades to minimal when all fields blank or placeholder", func(t *testing.T) {
		res := ResolveArchiveTier(
			[]CreditEntry{{Role: "Producer", Value: "待核对"}, {Role: "待核对", Value: "Someone"}},
			"待核对",
			ReleaseStatusConfirmed,
		)
		if res.Tier != ArchiveTierMinimal {
			t.Fatalf("tier = %q, want minimal", res.Tier)
		}
		if res.Credits == nil || len(res.Credits) != 0 {
			t.Fatalf("credits = %#v, want non-nil empty slice", res.Credits)
		}
	})

	t.Run("pending or empty release status always degrades to minimal", func(t *testing.T) {
		for _, status := range []string{ReleaseStatusPendingConfirmation, "", "unknown"} {
			res := ResolveArchiveTier(
				[]CreditEntry{{Role: "Producer", Value: "Real"}},
				"Real liner notes.",
				status,
			)
			if res.Tier != ArchiveTierMinimal {
				t.Fatalf("status=%q: tier = %q, want minimal", status, res.Tier)
			}
		}
	})
}

func TestParseCreditsJSON(t *testing.T) {
	arr, err := ParseCreditsJSON(`[{"role":"Producer","value":"A"},{"role":"Engineer","name":"B"}]`)
	if err != nil {
		t.Fatalf("array parse: %v", err)
	}
	wantArr := []CreditEntry{{Role: "Producer", Value: "A"}, {Role: "Engineer", Value: "B"}}
	if !reflect.DeepEqual(arr, wantArr) {
		t.Fatalf("array = %+v, want %+v", arr, wantArr)
	}

	obj, err := ParseCreditsJSON(`{"Vocal":"V","Arranger":"A"}`)
	if err != nil {
		t.Fatalf("object parse: %v", err)
	}
	wantObj := []CreditEntry{{Role: "Arranger", Value: "A"}, {Role: "Vocal", Value: "V"}}
	if !reflect.DeepEqual(obj, wantObj) {
		t.Fatalf("object = %+v, want %+v", obj, wantObj)
	}

	empty, err := ParseCreditsJSON("")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty = (%#v, %v)", empty, err)
	}

	if _, err := ParseCreditsJSON(`"bad"`); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("bad root err = %v, want ErrInvalidGalleryInput", err)
	}
	if _, err := ParseCreditsJSON(`{bad`); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("bad json err = %v, want ErrInvalidGalleryInput", err)
	}
}

func intPtr(v int) *int { return &v }

func TestDomainValidators(t *testing.T) {
	if !ValidRepertoire(RepertoirePop) || !ValidRepertoire(RepertoireClassical) || !ValidRepertoire(RepertoireOther) {
		t.Fatal("expected pop/classical/other repertoires to be valid")
	}
	if ValidRepertoire("jazz") {
		t.Fatal("jazz should not be valid in 3-value gallery_release_profiles repertoire enum")
	}
	if !ValidWorkKind(WorkKindAlbum) || !ValidWorkKind(WorkKindComposition) || ValidWorkKind("symphony") {
		t.Fatal("unexpected ValidWorkKind result")
	}
	if !ValidAudioChannel(AudioChannelMono) || !ValidAudioChannel(AudioChannelStereo) || !ValidAudioChannel(AudioChannelUnknown) || ValidAudioChannel("surround") {
		t.Fatal("unexpected ValidAudioChannel result")
	}
}

func TestValidateTrackRange(t *testing.T) {
	valid := []struct {
		name           string
		ds, ts, de, te *int
	}{
		{"all nil", nil, nil, nil, nil},
		{"same disc valid", intPtr(1), intPtr(1), intPtr(1), intPtr(10)},
		{"single track", intPtr(1), intPtr(3), intPtr(1), intPtr(3)},
		{"cross disc opera d1t5 to d2t3", intPtr(1), intPtr(5), intPtr(2), intPtr(3)},
		{"track only valid", nil, intPtr(2), nil, intPtr(6)},
		{"disc only valid", intPtr(1), nil, intPtr(2), nil},
	}
	for _, tc := range valid {
		if err := ValidateTrackRange(tc.ds, tc.ts, tc.de, tc.te); err != nil {
			t.Fatalf("%s: unexpected error %v", tc.name, err)
		}
	}

	invalid := []struct {
		name           string
		ds, ts, de, te *int
	}{
		{"zero track_start", intPtr(1), intPtr(0), intPtr(1), intPtr(5)},
		{"negative disc_end", intPtr(1), intPtr(1), intPtr(-1), intPtr(5)},
		{"reversed cross disc", intPtr(2), intPtr(1), intPtr(1), intPtr(5)},
		{"reversed same disc", intPtr(1), intPtr(5), intPtr(1), intPtr(2)},
		{"reversed track only", nil, intPtr(5), nil, intPtr(2)},
		{"reversed disc only", intPtr(2), nil, intPtr(1), nil},
	}
	for _, tc := range invalid {
		if err := ValidateTrackRange(tc.ds, tc.ts, tc.de, tc.te); !errors.Is(err, ErrInvalidGalleryInput) {
			t.Fatalf("%s: err = %v, want ErrInvalidGalleryInput", tc.name, err)
		}
	}
}

func TestParsePerformersJSON(t *testing.T) {
	raw := `[{"role":"conductor","name":"Herbert von Karajan","artist_id":"a-1"},{"role":"orchestra","name":"Berliner Philharmoniker","artist_id":null}]`
	got, err := ParsePerformersJSON(raw)
	if err != nil {
		t.Fatalf("ParsePerformersJSON: %v", err)
	}
	if len(got) != 2 || got[0].Role != PerformerConductor || got[0].ArtistID == nil || *got[0].ArtistID != "a-1" || got[1].ArtistID != nil {
		t.Fatalf("unexpected performers: %+v", got)
	}
	empty, err := ParsePerformersJSON("")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty = (%#v, %v)", empty, err)
	}
	if _, err := ParsePerformersJSON(`[{"role":"dj","name":"X"}]`); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("invalid role err = %v, want ErrInvalidGalleryInput", err)
	}
	if _, err := ParsePerformersJSON(`[{"role":"soloist","name":"   "}]`); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("blank name err = %v, want ErrInvalidGalleryInput", err)
	}
}
