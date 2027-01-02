// Package gallery defines pure domain models, validation helpers, badge
// evaluation, today curation selection, and archive degradation rules for
// MusicLib's Pop Gallery branch. It never imports storage, app, or SQL packages.
package gallery

import "errors"

// ErrInvalidGalleryInput is returned when a gallery domain value or JSON
// payload fails validation.
var ErrInvalidGalleryInput = errors.New("gallery: invalid input")

// Repertoire classifies which gallery hall a release belongs to.
type Repertoire string

const (
	RepertoirePop       Repertoire = "pop"
	RepertoireClassical Repertoire = "classical"
	RepertoireOther     Repertoire = "other"
)

func ValidRepertoire(r Repertoire) bool {
	switch r {
	case RepertoirePop, RepertoireClassical, RepertoireOther:
		return true
	default:
		return false
	}
}

// WorkKind distinguishes album-level works (pop) from compositions (classical).
type WorkKind string

const (
	WorkKindAlbum       WorkKind = "album"
	WorkKindComposition WorkKind = "composition"
)

func ValidWorkKind(k WorkKind) bool {
	return k == WorkKindAlbum || k == WorkKindComposition
}

// ClassicalEra classifies a composer's historical period in Classical Hall.
type ClassicalEra string

const (
	EraBaroque      ClassicalEra = "baroque"
	EraClassical    ClassicalEra = "classical"
	EraRomantic     ClassicalEra = "romantic"
	EraModern       ClassicalEra = "modern"
	EraContemporary ClassicalEra = "contemporary"
	EraOther        ClassicalEra = "other"
)

// ValidClassicalEra reports whether e is a permitted Classical Hall era value.
func ValidClassicalEra(e ClassicalEra) bool {
	switch e {
	case EraBaroque, EraClassical, EraRomantic, EraModern, EraContemporary, EraOther:
		return true
	default:
		return false
	}
}

// AudioChannel classifies the recorded channel layout.
type AudioChannel string

const (
	AudioChannelMono    AudioChannel = "mono"
	AudioChannelStereo  AudioChannel = "stereo"
	AudioChannelUnknown AudioChannel = "unknown"
)

func ValidAudioChannel(c AudioChannel) bool {
	switch c {
	case AudioChannelMono, AudioChannelStereo, AudioChannelUnknown:
		return true
	default:
		return false
	}
}

// PerformerRole classifies a performer entry in gallery_recordings.performers_json.
type PerformerRole string

const (
	PerformerConductor PerformerRole = "conductor"
	PerformerOrchestra PerformerRole = "orchestra"
	PerformerSoloist   PerformerRole = "soloist"
	PerformerEnsemble  PerformerRole = "ensemble"
	PerformerVocalist  PerformerRole = "vocalist"
	PerformerArtist    PerformerRole = "artist"
)

func ValidPerformerRole(r PerformerRole) bool {
	switch r {
	case PerformerConductor, PerformerOrchestra, PerformerSoloist, PerformerEnsemble, PerformerVocalist, PerformerArtist:
		return true
	default:
		return false
	}
}

// Performer represents one entry inside gallery_recordings.performers_json.
type Performer struct {
	Role     PerformerRole `json:"role"`
	Name     string        `json:"name"`
	ArtistID *string       `json:"artist_id"`
}

// ReleaseType classifies the catalog type of a work or wishlist entry.
type ReleaseType string

const (
	ReleaseTypeStudio      ReleaseType = "studio"
	ReleaseTypeLive        ReleaseType = "live"
	ReleaseTypeCompilation ReleaseType = "compilation"
	ReleaseTypeEP          ReleaseType = "ep"
	ReleaseTypeSingle      ReleaseType = "single"
	ReleaseTypeSoundtrack  ReleaseType = "soundtrack"
)

func ValidReleaseType(t ReleaseType) bool {
	switch t {
	case ReleaseTypeStudio, ReleaseTypeLive, ReleaseTypeCompilation, ReleaseTypeEP, ReleaseTypeSingle, ReleaseTypeSoundtrack:
		return true
	default:
		return false
	}
}

// LyricsSource identifies where a track's lyrics originated.
type LyricsSource string

const (
	LyricsSourceLocalFile   LyricsSource = "local_file"
	LyricsSourceEmbeddedTag LyricsSource = "embedded_tag"
	LyricsSourceLRCLIB      LyricsSource = "lrclib"
	LyricsSourceManual      LyricsSource = "manual"
)

func ValidLyricsSource(s LyricsSource) bool {
	switch s {
	case LyricsSourceLocalFile, LyricsSourceEmbeddedTag, LyricsSourceLRCLIB, LyricsSourceManual:
		return true
	default:
		return false
	}
}

// CelebrationKind identifies one of the three artist completion badges.
type CelebrationKind string

const (
	CelebrationStudio   CelebrationKind = "studio"
	CelebrationVinyl    CelebrationKind = "vinyl"
	CelebrationLossless CelebrationKind = "lossless"
)

func ValidCelebrationKind(k CelebrationKind) bool {
	switch k {
	case CelebrationStudio, CelebrationVinyl, CelebrationLossless:
		return true
	default:
		return false
	}
}

// ArchiveTier represents the three-level archive presentation degradation.
type ArchiveTier string

const (
	ArchiveTierEditorial ArchiveTier = "editorial"
	ArchiveTierCredits   ArchiveTier = "credits"
	ArchiveTierMinimal   ArchiveTier = "minimal"
)

// Expected playback, backup, and release confirmation status strings.
const (
	PlaybackStatusPlayable = "playable"
	BackupStatusBackedUp   = "backed_up"

	ReleaseStatusConfirmed           = "confirmed"
	ReleaseStatusPendingConfirmation = "pending_confirmation"
)

// ArtistWorkBadgeInput captures the per-work facts needed to evaluate an
// artist's completion badges.
type ArtistWorkBadgeInput struct {
	WorkID         string      `json:"work_id"`
	Kind           WorkKind    `json:"kind,omitempty"`
	ReleaseType    ReleaseType `json:"release_type"`
	Owned          bool        `json:"owned"`
	VinylAvailable bool        `json:"vinyl_available"`
	HasVinylCopy   bool        `json:"has_vinyl_copy"`
	PlaybackStatus string      `json:"playback_status"`
	BackupStatus   string      `json:"backup_status"`
}

// ArtistBadgeInput bundles an artist's known works, optional studio album
// count override, and count of studio-type wishlist entries.
type ArtistBadgeInput struct {
	ArtistID            string                 `json:"artist_id"`
	StudioTotalOverride int                    `json:"studio_total_override"`
	StudioWishlistCount int                    `json:"studio_wishlist_count,omitempty"`
	Works               []ArtistWorkBadgeInput `json:"works"`
}

// CachedStudioAlbum represents one normalized MusicBrainz studio album entry
// stored inside gallery_artist_profiles.studio_discography_json.
type CachedStudioAlbum struct {
	MBID             string `json:"mbid"`
	Title            string `json:"title"`
	FirstReleaseYear *int   `json:"first_release_year,omitempty"`
	FirstReleaseDate string `json:"first_release_date,omitempty"`
}

// MissingStudioAlbum is a read-only discography entry returned on pop artist
// detail responses after excluding owned albums and wishlist items.
type MissingStudioAlbum struct {
	Title            string `json:"title"`
	FirstReleaseYear *int   `json:"first_release_year"`
	MBID             string `json:"mbid"`
}

// WishlistMatchInput carries the identifiers used to exclude wishlisted albums
// from missing_studio_albums.
type WishlistMatchInput struct {
	WorkTitle    string
	ExternalMBID string
}

// ArtistBadgeState is the evaluated state of the three artist completion badges.
type ArtistBadgeState struct {
	StudioOwned           int  `json:"studio_owned"`
	StudioTotal           int  `json:"studio_total"`
	StudioComplete        bool `json:"studio_complete"`
	VinylOwned            int  `json:"vinyl_owned"`
	VinylTotal            int  `json:"vinyl_total"`
	VinylComplete         bool `json:"vinyl_complete"`
	LosslessVerifiedCount int  `json:"lossless_verified_count"`
	LosslessVerified      bool `json:"lossless_verified"`
}

// WorkCurationInput supplies release date and viewing history for curation.
type WorkCurationInput struct {
	WorkID           string `json:"work_id"`
	Title            string `json:"title"`
	ArtistID         string `json:"artist_id"`
	ArtistName       string `json:"artist_name"`
	FirstReleaseYear int    `json:"first_release_year"`
	FirstReleaseDate string `json:"first_release_date"`
	LastViewedAt     string `json:"last_viewed_at"`
}

// ArtistCelebrationInput supplies recorded badge celebration timestamps.
type ArtistCelebrationInput struct {
	ArtistID             string `json:"artist_id"`
	ArtistName           string `json:"artist_name"`
	CelebratedStudioAt   string `json:"celebrated_studio_at"`
	CelebratedVinylAt    string `json:"celebrated_vinyl_at"`
	CelebratedLosslessAt string `json:"celebrated_lossless_at"`
}

// OnThisDayItem represents a release anniversary match (day or fallback month).
type OnThisDayItem struct {
	WorkID           string `json:"work_id"`
	Title            string `json:"title"`
	ArtistID         string `json:"artist_id"`
	ArtistName       string `json:"artist_name"`
	ReleaseYear      int    `json:"release_year"`
	FirstReleaseDate string `json:"first_release_date"`
	MatchPrecision   string `json:"match_precision"` // "day" or "month"
}

// SetCompletedItem represents a badge celebration recorded within the last 30 days.
type SetCompletedItem struct {
	ArtistID     string          `json:"artist_id"`
	ArtistName   string          `json:"artist_name"`
	Badge        CelebrationKind `json:"badge"`
	CelebratedAt string          `json:"celebrated_at"`
}

// LongUnplayedItem represents a previously viewed work not opened for > 30 days.
type LongUnplayedItem struct {
	WorkID       string `json:"work_id"`
	Title        string `json:"title"`
	ArtistID     string `json:"artist_id"`
	ArtistName   string `json:"artist_name"`
	LastViewedAt string `json:"last_viewed_at"`
	DaysUnviewed int    `json:"days_unviewed"`
}

// TodayCuration groups the three curation shelves for the gallery landing page.
type TodayCuration struct {
	OnThisDay    []OnThisDayItem    `json:"on_this_day"`
	SetCompleted []SetCompletedItem `json:"set_completed"`
	LongUnplayed []LongUnplayedItem `json:"long_unplayed"`
}

// CreditEntry is a normalized role/value credit line for archive display.
type CreditEntry struct {
	Role  string `json:"role"`
	Value string `json:"value"`
}

// ArchiveTierResult holds the resolved presentation tier and cleaned metadata.
type ArchiveTierResult struct {
	Tier          ArchiveTier   `json:"tier"`
	Credits       []CreditEntry `json:"credits"`
	LinerNotes    string        `json:"liner_notes"`
	ReleaseStatus string        `json:"release_status"`
}
