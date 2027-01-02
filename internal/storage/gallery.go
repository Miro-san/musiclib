package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/core"
)

// GalleryWorkRow mirrors one row of gallery_works (album or composition).
type GalleryWorkRow struct {
	ID                  string `json:"id"`
	Kind                string `json:"kind"`
	Title               string `json:"title"`
	TitleAliasesJSON    string `json:"title_aliases_json,omitempty"`
	PrimaryArtistID     string `json:"primary_artist_id,omitempty"`
	FirstReleaseYear    *int   `json:"first_release_year,omitempty"`
	FirstReleaseDate    string `json:"first_release_date,omitempty"`
	ReleaseType         string `json:"release_type,omitempty"`
	VinylAvailable      bool   `json:"vinyl_available"`
	StudioCatalogOrder  *int   `json:"studio_catalog_order,omitempty"`
	CatalogueSystem     string `json:"catalogue_system,omitempty"`
	CatalogueNumber     string `json:"catalogue_number,omitempty"`
	WorkForm            string `json:"work_form,omitempty"`
	KeySignature        string `json:"key_signature,omitempty"`
	OriginalTitle       string `json:"original_title,omitempty"`
	Nickname            string `json:"nickname,omitempty"`
	CompositionYearText string `json:"composition_year_text,omitempty"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
}

// GalleryRecordingRow mirrors one row of gallery_recordings.
type GalleryRecordingRow struct {
	ID                 string `json:"id"`
	WorkID             string `json:"work_id"`
	PerformersJSON     string `json:"performers_json,omitempty"`
	RecordingYearStart *int   `json:"recording_year_start,omitempty"`
	RecordingYearEnd   *int   `json:"recording_year_end,omitempty"`
	RecordingDateText  string `json:"recording_date_text,omitempty"`
	RecordingVenue     string `json:"recording_venue,omitempty"`
	AudioChannel       string `json:"audio_channel"`
	IsLive             bool   `json:"is_live"`
	IsExcerpt          bool   `json:"is_excerpt"`
	ExcerptNote        string `json:"excerpt_note,omitempty"`
	PersonalNote       string `json:"personal_note,omitempty"`
	SungLanguage       string `json:"sung_language,omitempty"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

// GalleryReleaseContentRow mirrors one row of gallery_release_contents.
type GalleryReleaseContentRow struct {
	ID          string `json:"id"`
	ReleaseID   string `json:"release_id"`
	RecordingID string `json:"recording_id"`
	Position    int    `json:"position"`
	DiscStart   *int   `json:"disc_start,omitempty"`
	TrackStart  *int   `json:"track_start,omitempty"`
	DiscEnd     *int   `json:"disc_end,omitempty"`
	TrackEnd    *int   `json:"track_end,omitempty"`
}

// GalleryReleaseContentDetail joins one release content slot with its recording
// and underlying work.
type GalleryReleaseContentDetail struct {
	Content   GalleryReleaseContentRow `json:"content"`
	Recording GalleryRecordingRow      `json:"recording"`
	Work      GalleryWorkRow           `json:"work"`
}

// GalleryRecordingReleaseRef links a recording to one release slot that carries it.
type GalleryRecordingReleaseRef struct {
	ReleaseID  string `json:"release_id"`
	ContentID  string `json:"content_id"`
	Position   int    `json:"position"`
	DiscStart  *int   `json:"disc_start,omitempty"`
	TrackStart *int   `json:"track_start,omitempty"`
	DiscEnd    *int   `json:"disc_end,omitempty"`
	TrackEnd   *int   `json:"track_end,omitempty"`
}

// GalleryWorkRecordingDetail represents one distinct recording of a work along
// with every release slot that contains it.
type GalleryWorkRecordingDetail struct {
	Recording GalleryRecordingRow          `json:"recording"`
	Releases  []GalleryRecordingReleaseRef `json:"releases"`
}

// GalleryReleaseProfileRow mirrors one row of gallery_release_profiles.
type GalleryReleaseProfileRow struct {
	ReleaseID        string `json:"release_id"`
	Repertoire       string `json:"repertoire"`
	IsBoxSet         bool   `json:"is_box_set"`
	DiscCount        *int   `json:"disc_count,omitempty"`
	TracklistJSON    string `json:"tracklist_json,omitempty"`
	CreditsJSON      string `json:"credits_json,omitempty"`
	LinerNotes       string `json:"liner_notes,omitempty"`
	ArchiveSource    string `json:"archive_source,omitempty"`
	EditionNote      string `json:"edition_note,omitempty"`
	ReviewBadgesJSON string `json:"review_badges_json,omitempty"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// GalleryReleaseClassicalPatch carries optional updates to classical release
// profile columns on gallery_release_profiles. Nil pointers preserve existing
// column values; non-nil pointers (including &"") overwrite them.
type GalleryReleaseClassicalPatch struct {
	ReleaseID        string
	Repertoire       string
	IsBoxSet         bool
	DiscCount        *int
	EditionNote      *string
	ReviewBadgesJSON *string
}

// GalleryReleaseArchiveCachePatch carries optional updates to rebuildable
// external archive cache columns on gallery_release_profiles.
// A nil pointer preserves the existing column value; a non-nil pointer
// (including &"") overwrites it (empty/whitespace becomes SQL NULL).
type GalleryReleaseArchiveCachePatch struct {
	ReleaseID     string
	TracklistJSON *string
	CreditsJSON   *string
	LinerNotes    *string
	ArchiveSource *string
}

func optionalNullString(p *string) (set int, val any) {
	if p == nil {
		return 0, nil
	}
	return 1, nullString(*p)
}

// GalleryCoverRow mirrors one row of gallery_covers.
type GalleryCoverRow struct {
	ID          string `json:"id"`
	WorkID      string `json:"work_id,omitempty"`
	ReleaseID   string `json:"release_id,omitempty"`
	RelPath     string `json:"rel_path"`
	MimeType    string `json:"mime_type"`
	Width       *int   `json:"width,omitempty"`
	Height      *int   `json:"height,omitempty"`
	DominantRGB string `json:"dominant_rgb,omitempty"`
	SHA256      string `json:"sha256"`
	CreatedAt   string `json:"created_at"`
}

// GalleryArtistProfileRow mirrors one row of gallery_artist_profiles.
type GalleryArtistProfileRow struct {
	ArtistID              string `json:"artist_id"`
	StudioTotalOverride   *int   `json:"studio_total_override,omitempty"`
	StudioTotalSource     string `json:"studio_total_source,omitempty"`
	MusicBrainzArtistID   string `json:"musicbrainz_artist_id,omitempty"`
	StudioDiscographyJSON string `json:"studio_discography_json,omitempty"`
	DiscographySyncedAt   string `json:"discography_synced_at,omitempty"`
	HeroImageRelPath      string `json:"hero_image_rel_path,omitempty"`
	BioShort              string `json:"bio_short,omitempty"`
	Era                   string `json:"era,omitempty"`
	BirthYear             *int   `json:"birth_year,omitempty"`
	DeathYear             *int   `json:"death_year,omitempty"`
	CelebratedStudioAt    string `json:"celebrated_studio_at,omitempty"`
	CelebratedVinylAt     string `json:"celebrated_vinyl_at,omitempty"`
	CelebratedLosslessAt  string `json:"celebrated_lossless_at,omitempty"`
	UpdatedAt             string `json:"updated_at"`
}

// GalleryArtistProfileManualPatch updates Pop/general artist profile fields
// explicitly supplied by the owner. Nil pointers preserve existing values.
// Setting StudioTotalOverride marks studio_total_source='manual'; ClearStudioTotal
// clears both studio_total_override and studio_total_source to NULL.
type GalleryArtistProfileManualPatch struct {
	ArtistID            string
	StudioTotalOverride *int
	ClearStudioTotal    bool
	HeroImageRelPath    *string
	BioShort            *string
	MusicBrainzArtistID *string
}

// GalleryArtistDiscographyPatch persists MusicBrainz studio discography cache
// fields. StudioTotal only overwrites studio_total_override when the existing
// value is NULL or previously written with studio_total_source='musicbrainz'.
// Legacy rows with non-NULL override and NULL source are treated as manual and
// never overwritten.
type GalleryArtistDiscographyPatch struct {
	ArtistID              string
	MusicBrainzArtistID   string
	StudioTotal           *int
	StudioDiscographyJSON string
	SyncedAt              string
}

// GalleryArtistClassicalPatch updates classical composer profile columns
// without clearing Pop Gallery fields (studio_total_override, celebrated_*_at).
// Nil pointers preserve existing column values; non-nil pointers overwrite them.
type GalleryArtistClassicalPatch struct {
	ArtistID         string
	Era              *string
	BirthYear        *int
	DeathYear        *int
	HeroImageRelPath *string
	BioShort         *string
}

func optionalNullInt(p *int) (set int, val any) {
	if p == nil {
		return 0, nil
	}
	return 1, *p
}

// GalleryWishlistRow mirrors one row of gallery_wishlist.
type GalleryWishlistRow struct {
	ID           string `json:"id"`
	ArtistID     string `json:"artist_id,omitempty"`
	WorkTitle    string `json:"work_title"`
	ReleaseYear  *int   `json:"release_year,omitempty"`
	ReleaseType  string `json:"release_type"`
	ExternalMBID string `json:"external_mbid,omitempty"`
	Note         string `json:"note,omitempty"`
	CreatedAt    string `json:"created_at"`
}

// GalleryActivityRow mirrors one row of gallery_activity.
type GalleryActivityRow struct {
	WorkID       string `json:"work_id"`
	LastViewedAt string `json:"last_viewed_at"`
	ViewCount    int    `json:"view_count"`
	UpdatedAt    string `json:"updated_at"`
}

// GalleryTrackLyricsRow mirrors one row of gallery_track_lyrics.
type GalleryTrackLyricsRow struct {
	ID          string `json:"id"`
	ReleaseID   string `json:"release_id"`
	DiscNumber  int    `json:"disc_number"`
	TrackNumber int    `json:"track_number"`
	TrackTitle  string `json:"track_title,omitempty"`
	PlainText   string `json:"plain_text,omitempty"`
	SyncedLRC   string `json:"synced_lrc,omitempty"`
	Source      string `json:"source"`
	UpdatedAt   string `json:"updated_at"`
}

// GalleryLyricTrackKey identifies a track that has stored lyrics.
type GalleryLyricTrackKey struct {
	DiscNumber  int `json:"disc_number"`
	TrackNumber int `json:"track_number"`
}

// GalleryTrackLyricTranslationRow mirrors one row of gallery_track_lyric_translations.
type GalleryTrackLyricTranslationRow struct {
	ID          string `json:"id"`
	ReleaseID   string `json:"release_id"`
	DiscNumber  int    `json:"disc_number"`
	TrackNumber int    `json:"track_number"`
	TargetLang  string `json:"target_lang"`
	SourceLang  string `json:"source_lang,omitempty"`
	PlainText   string `json:"plain_text,omitempty"`
	SyncedLRC   string `json:"synced_lrc,omitempty"`
	Provider    string `json:"provider"`
	Model       string `json:"model,omitempty"`
	SourceHash  string `json:"source_hash"`
	UpdatedAt   string `json:"updated_at"`
}

// GalleryTrackLyricTranslationMeta holds narrow translation metadata loaded in batch snapshots.
type GalleryTrackLyricTranslationMeta struct {
	Provider   string `json:"provider"`
	SourceHash string `json:"source_hash"`
}

// GalleryStore provides read/write access to the Gallery branch tables
// (gallery_*). It never writes to core ledger tables.
type GalleryStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewGalleryStore wraps an open migrated *sql.DB (schema >= v5).
func NewGalleryStore(db *sql.DB) *GalleryStore {
	return &GalleryStore{db: db, now: time.Now}
}

// SetClock overrides the clock used for timestamps when fn is non-nil.
func (s *GalleryStore) SetClock(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

func (s *GalleryStore) nowRFC3339() string {
	return formatTimestamp(s.now())
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

const galleryWorkCols = `id, kind, title, title_aliases_json, primary_artist_id,
	first_release_year, first_release_date, release_type, vinyl_available, studio_catalog_order,
	catalogue_system, catalogue_number, work_form, key_signature,
	original_title, nickname, composition_year_text, created_at, updated_at`

const galleryRecordingCols = `id, work_id, performers_json, recording_year_start, recording_year_end,
	recording_date_text, recording_venue, audio_channel, is_live, is_excerpt, excerpt_note,
	personal_note, sung_language, created_at, updated_at`

func scanGalleryWorkInto(scan func(dest ...any) error) (GalleryWorkRow, error) {
	var r GalleryWorkRow
	var aliases, artistID, releaseDate, releaseType, catSys, catNum, workForm, keySig sql.NullString
	var originalTitle, nickname, compYearText sql.NullString
	var releaseYear, catalogOrder sql.NullInt64
	var vinylAvail int
	err := scan(
		&r.ID, &r.Kind, &r.Title, &aliases, &artistID,
		&releaseYear, &releaseDate, &releaseType, &vinylAvail, &catalogOrder,
		&catSys, &catNum, &workForm, &keySig,
		&originalTitle, &nickname, &compYearText, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return r, err
	}
	r.TitleAliasesJSON = aliases.String
	r.PrimaryArtistID = artistID.String
	r.FirstReleaseYear = intPtrFromNull(releaseYear)
	r.FirstReleaseDate = releaseDate.String
	r.ReleaseType = releaseType.String
	r.VinylAvailable = vinylAvail != 0
	r.StudioCatalogOrder = intPtrFromNull(catalogOrder)
	r.CatalogueSystem = catSys.String
	r.CatalogueNumber = catNum.String
	r.WorkForm = workForm.String
	r.KeySignature = keySig.String
	r.OriginalTitle = originalTitle.String
	r.Nickname = nickname.String
	r.CompositionYearText = compYearText.String
	return r, nil
}

func scanGalleryRecordingInto(scan func(dest ...any) error) (GalleryRecordingRow, error) {
	var r GalleryRecordingRow
	var performers, recDateText, venue, excerptNote, personalNote, sungLang sql.NullString
	var yrStart, yrEnd sql.NullInt64
	var isLive, isExcerpt int
	err := scan(
		&r.ID, &r.WorkID, &performers, &yrStart, &yrEnd,
		&recDateText, &venue, &r.AudioChannel, &isLive, &isExcerpt, &excerptNote,
		&personalNote, &sungLang, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return r, err
	}
	r.PerformersJSON = performers.String
	r.RecordingYearStart = intPtrFromNull(yrStart)
	r.RecordingYearEnd = intPtrFromNull(yrEnd)
	r.RecordingDateText = recDateText.String
	r.RecordingVenue = venue.String
	r.IsLive = isLive != 0
	r.IsExcerpt = isExcerpt != 0
	r.ExcerptNote = excerptNote.String
	r.PersonalNote = personalNote.String
	r.SungLanguage = sungLang.String
	return r, nil
}

// --- gallery_works ---

func (s *GalleryStore) UpsertWork(ctx context.Context, row GalleryWorkRow) (GalleryWorkRow, error) {
	now := s.nowRFC3339()
	row.CreatedAt = now
	row.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_works
		    (id, kind, title, title_aliases_json, primary_artist_id,
		     first_release_year, first_release_date, release_type, vinyl_available, studio_catalog_order,
		     catalogue_system, catalogue_number, work_form, key_signature,
		     original_title, nickname, composition_year_text, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		    kind                  = excluded.kind,
		    title                 = excluded.title,
		    title_aliases_json    = excluded.title_aliases_json,
		    primary_artist_id     = excluded.primary_artist_id,
		    first_release_year    = excluded.first_release_year,
		    first_release_date    = excluded.first_release_date,
		    release_type          = excluded.release_type,
		    vinyl_available       = excluded.vinyl_available,
		    studio_catalog_order  = excluded.studio_catalog_order,
		    catalogue_system      = excluded.catalogue_system,
		    catalogue_number      = excluded.catalogue_number,
		    work_form             = excluded.work_form,
		    key_signature         = excluded.key_signature,
		    original_title        = excluded.original_title,
		    nickname              = excluded.nickname,
		    composition_year_text = excluded.composition_year_text,
		    updated_at            = excluded.updated_at`,
		row.ID, row.Kind, row.Title, nullString(row.TitleAliasesJSON), nullString(row.PrimaryArtistID),
		nullInt(row.FirstReleaseYear), nullString(row.FirstReleaseDate), nullString(row.ReleaseType),
		boolToInt(row.VinylAvailable), nullInt(row.StudioCatalogOrder),
		nullString(row.CatalogueSystem), nullString(row.CatalogueNumber),
		nullString(row.WorkForm), nullString(row.KeySignature),
		nullString(row.OriginalTitle), nullString(row.Nickname), nullString(row.CompositionYearText),
		row.CreatedAt, row.UpdatedAt)
	if err != nil {
		return GalleryWorkRow{}, fmt.Errorf("storage: upsert gallery_work %q: %w", row.ID, err)
	}
	return s.GetWork(ctx, row.ID)
}

func (s *GalleryStore) GetWork(ctx context.Context, id string) (GalleryWorkRow, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+galleryWorkCols+` FROM gallery_works WHERE id = ?`, id)
	w, err := scanGalleryWorkInto(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return w, fmt.Errorf("%w: gallery_work %q", core.ErrNotFound, id)
	}
	if err != nil {
		return w, fmt.Errorf("storage: get gallery_work %q: %w", id, err)
	}
	return w, nil
}

func (s *GalleryStore) ListWorks(ctx context.Context) ([]GalleryWorkRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+galleryWorkCols+` FROM gallery_works
		  ORDER BY COALESCE(first_release_year, 9999), COALESCE(studio_catalog_order, 9999), title, id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_works: %w", err)
	}
	defer rows.Close()
	out := []GalleryWorkRow{}
	for rows.Next() {
		w, err := scanGalleryWorkInto(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("storage: scan gallery_work: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *GalleryStore) ListWorksByArtist(ctx context.Context, artistID string) ([]GalleryWorkRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+galleryWorkCols+` FROM gallery_works
		  WHERE primary_artist_id = ?
		  ORDER BY COALESCE(studio_catalog_order, 9999), COALESCE(first_release_year, 9999), title, id`, artistID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_works by artist %q: %w", artistID, err)
	}
	defer rows.Close()
	out := []GalleryWorkRow{}
	for rows.Next() {
		w, err := scanGalleryWorkInto(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("storage: scan gallery_work: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *GalleryStore) DeleteWork(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM gallery_works WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("storage: delete gallery_work %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: gallery_work %q", core.ErrNotFound, id)
	}
	return nil
}

// --- gallery_recordings ---

func (s *GalleryStore) UpsertRecording(ctx context.Context, row GalleryRecordingRow) (GalleryRecordingRow, error) {
	now := s.nowRFC3339()
	if strings.TrimSpace(row.PerformersJSON) == "" {
		row.PerformersJSON = "[]"
	}
	if row.AudioChannel == "" {
		row.AudioChannel = "unknown"
	}
	row.CreatedAt = now
	row.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_recordings
		    (id, work_id, performers_json, recording_year_start, recording_year_end,
		     recording_date_text, recording_venue, audio_channel, is_live, is_excerpt, excerpt_note,
		     personal_note, sung_language, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		    work_id              = excluded.work_id,
		    performers_json      = excluded.performers_json,
		    recording_year_start = excluded.recording_year_start,
		    recording_year_end   = excluded.recording_year_end,
		    recording_date_text  = excluded.recording_date_text,
		    recording_venue      = excluded.recording_venue,
		    audio_channel        = excluded.audio_channel,
		    is_live              = excluded.is_live,
		    is_excerpt           = excluded.is_excerpt,
		    excerpt_note         = excluded.excerpt_note,
		    personal_note        = excluded.personal_note,
		    sung_language        = excluded.sung_language,
		    updated_at           = excluded.updated_at`,
		row.ID, row.WorkID, row.PerformersJSON,
		nullInt(row.RecordingYearStart), nullInt(row.RecordingYearEnd),
		nullString(row.RecordingDateText), nullString(row.RecordingVenue), row.AudioChannel,
		boolToInt(row.IsLive), boolToInt(row.IsExcerpt),
		nullString(row.ExcerptNote), nullString(row.PersonalNote), nullString(row.SungLanguage),
		row.CreatedAt, row.UpdatedAt)
	if err != nil {
		return GalleryRecordingRow{}, fmt.Errorf("storage: upsert gallery_recording %q: %w", row.ID, err)
	}
	return s.GetRecording(ctx, row.ID)
}

func (s *GalleryStore) GetRecording(ctx context.Context, id string) (GalleryRecordingRow, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+galleryRecordingCols+` FROM gallery_recordings WHERE id = ?`, id)
	rec, err := scanGalleryRecordingInto(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, fmt.Errorf("%w: gallery_recording %q", core.ErrNotFound, id)
	}
	if err != nil {
		return rec, fmt.Errorf("storage: get gallery_recording %q: %w", id, err)
	}
	return rec, nil
}

// ListRecordingsByWork returns each distinct recording belonging to workID
// exactly once, each carrying a non-nil slice of all release slots that include it.
func (s *GalleryStore) ListRecordingsByWork(ctx context.Context, workID string) ([]GalleryWorkRecordingDetail, error) {
	recRows, err := s.db.QueryContext(ctx,
		`SELECT `+galleryRecordingCols+` FROM gallery_recordings
		  WHERE work_id = ?
		  ORDER BY COALESCE(recording_year_start, 9999), id`, workID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_recordings for work %q: %w", workID, err)
	}
	defer recRows.Close()

	details := []GalleryWorkRecordingDetail{}
	indexByRecID := map[string]int{}
	for recRows.Next() {
		rec, err := scanGalleryRecordingInto(recRows.Scan)
		if err != nil {
			return nil, fmt.Errorf("storage: scan gallery_recording: %w", err)
		}
		indexByRecID[rec.ID] = len(details)
		details = append(details, GalleryWorkRecordingDetail{
			Recording: rec,
			Releases:  []GalleryRecordingReleaseRef{},
		})
	}
	if err := recRows.Err(); err != nil {
		return nil, err
	}
	if len(details) == 0 {
		return details, nil
	}

	refRows, err := s.db.QueryContext(ctx,
		`SELECT rc.recording_id, rc.release_id, rc.id, rc.position,
		        rc.disc_start, rc.track_start, rc.disc_end, rc.track_end
		   FROM gallery_release_contents rc
		   JOIN gallery_recordings r ON r.id = rc.recording_id
		  WHERE r.work_id = ?
		  ORDER BY rc.release_id, rc.position, rc.id`, workID)
	if err != nil {
		return nil, fmt.Errorf("storage: list recording release refs for work %q: %w", workID, err)
	}
	defer refRows.Close()

	for refRows.Next() {
		var recID string
		var ref GalleryRecordingReleaseRef
		var ds, ts, de, te sql.NullInt64
		if err := refRows.Scan(&recID, &ref.ReleaseID, &ref.ContentID, &ref.Position, &ds, &ts, &de, &te); err != nil {
			return nil, fmt.Errorf("storage: scan recording release ref: %w", err)
		}
		ref.DiscStart = intPtrFromNull(ds)
		ref.TrackStart = intPtrFromNull(ts)
		ref.DiscEnd = intPtrFromNull(de)
		ref.TrackEnd = intPtrFromNull(te)
		if idx, ok := indexByRecID[recID]; ok {
			details[idx].Releases = append(details[idx].Releases, ref)
		}
	}
	return details, refRows.Err()
}

func (s *GalleryStore) DeleteRecording(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM gallery_recordings WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("storage: delete gallery_recording %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: gallery_recording %q", core.ErrNotFound, id)
	}
	return nil
}

// EnsureAlbumDefaultRecording ensures an album-kind gallery_works row has at
// least one gallery_recordings row inside a single BEGIN IMMEDIATE write
// transaction so concurrent calls never create duplicate placeholder rows.
// When no recording year evidence is available, recording_year_start and
// recording_year_end stay NULL (never fabricated from first_release_year).
func (s *GalleryStore) EnsureAlbumDefaultRecording(ctx context.Context, workID string) (GalleryRecordingRow, error) {
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return GalleryRecordingRow{}, fmt.Errorf("%w: work_id is required", core.ErrInvalidInput)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return GalleryRecordingRow{}, fmt.Errorf("storage: acquire connection for default recording: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return GalleryRecordingRow{}, fmt.Errorf("storage: begin default recording tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (GalleryRecordingRow, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return GalleryRecordingRow{}, errors.Join(cause, fmt.Errorf("storage: rollback default recording tx: %w", rbErr))
			}
		}
		return GalleryRecordingRow{}, cause
	}

	rec, created, err := s.ensureAlbumDefaultRecordingTx(ctx, conn, workID)
	if err != nil {
		return rollback(err)
	}
	if !created {
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			discardConn(conn)
		}
		return rec, nil
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit default recording tx: %w", err))
	}
	inTx = false
	return rec, nil
}

func (s *GalleryStore) ensureAlbumDefaultRecordingTx(ctx context.Context, conn *sql.Conn, workID string) (GalleryRecordingRow, bool, error) {
	var kind string
	err := conn.QueryRowContext(ctx, `SELECT kind FROM gallery_works WHERE id = ?`, workID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return GalleryRecordingRow{}, false, fmt.Errorf("%w: gallery_work %q", core.ErrNotFound, workID)
	}
	if err != nil {
		return GalleryRecordingRow{}, false, fmt.Errorf("storage: read gallery_work %q kind: %w", workID, err)
	}
	if kind != "album" {
		return GalleryRecordingRow{}, false, fmt.Errorf("%w: work %q has kind %q, expected album", core.ErrInvalidInput, workID, kind)
	}

	existingRow := conn.QueryRowContext(ctx,
		`SELECT `+galleryRecordingCols+`
		   FROM gallery_recordings
		  WHERE work_id = ?
		  ORDER BY COALESCE(recording_year_start, 9999), id
		  LIMIT 1`, workID)
	existing, err := scanGalleryRecordingInto(existingRow.Scan)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return GalleryRecordingRow{}, false, fmt.Errorf("storage: query existing gallery_recordings for work %q: %w", workID, err)
	}

	recID, err := core.NewUUIDv4()
	if err != nil {
		return GalleryRecordingRow{}, false, fmt.Errorf("storage: generate default recording id: %w", err)
	}
	now := s.nowRFC3339()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO gallery_recordings
		    (id, work_id, performers_json, recording_year_start, recording_year_end,
		     recording_venue, audio_channel, is_live, is_excerpt, excerpt_note, sung_language, created_at, updated_at)
		 VALUES (?, ?, '[]', NULL, NULL, NULL, 'unknown', 0, 0, NULL, NULL, ?, ?)`,
		recID, workID, now, now); err != nil {
		return GalleryRecordingRow{}, false, fmt.Errorf("storage: insert default gallery_recording for work %q: %w", workID, err)
	}
	return GalleryRecordingRow{
		ID:                 recID,
		WorkID:             workID,
		PerformersJSON:     "[]",
		RecordingYearStart: nil,
		RecordingYearEnd:   nil,
		AudioChannel:       "unknown",
		CreatedAt:          now,
		UpdatedAt:          now,
	}, true, nil
}

// --- gallery_release_contents ---

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func upsertReleaseContentExec(ctx context.Context, exec sqlExecer, row GalleryReleaseContentRow) error {
	_, err := exec.ExecContext(ctx,
		`INSERT INTO gallery_release_contents
		    (id, release_id, recording_id, position, disc_start, track_start, disc_end, track_end)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		    release_id   = excluded.release_id,
		    recording_id = excluded.recording_id,
		    position     = excluded.position,
		    disc_start   = excluded.disc_start,
		    track_start  = excluded.track_start,
		    disc_end     = excluded.disc_end,
		    track_end    = excluded.track_end`,
		row.ID, row.ReleaseID, row.RecordingID, row.Position,
		nullInt(row.DiscStart), nullInt(row.TrackStart), nullInt(row.DiscEnd), nullInt(row.TrackEnd))
	if err != nil {
		return fmt.Errorf("storage: upsert gallery_release_content %q: %w", row.ID, err)
	}
	return nil
}

// UpsertReleaseContent inserts or updates a content slot by primary key (id).
// It intentionally conflicts on id (not (release_id, position)) so duplicate
// positions on the same release are rejected by the UNIQUE constraint.
func (s *GalleryStore) UpsertReleaseContent(ctx context.Context, row GalleryReleaseContentRow) (GalleryReleaseContentRow, error) {
	if err := upsertReleaseContentExec(ctx, s.db, row); err != nil {
		return GalleryReleaseContentRow{}, err
	}
	return s.GetReleaseContent(ctx, row.ID)
}

// LinkReleaseAlbumWorkParams supplies the metadata used to find or create an
// album-kind gallery_works row when linking an unlinked release.
type LinkReleaseAlbumWorkParams struct {
	ReleaseID        string
	Title            string
	PrimaryArtistID  string
	FirstReleaseYear *int
	FirstReleaseDate string
}

// LinkReleaseAlbumWorkResult summarizes the work, default recording, and
// content slot bound to a release.
type LinkReleaseAlbumWorkResult struct {
	Work          GalleryWorkRow           `json:"work"`
	Recording     GalleryRecordingRow      `json:"recording"`
	Content       GalleryReleaseContentRow `json:"content"`
	AlreadyLinked bool                     `json:"already_linked"`
	WorkCreated   bool                     `json:"work_created"`
}

// LinkReleaseToAlbumWork atomically binds releaseID to an album-kind
// gallery_works row (reusing an existing match by normalized title and primary
// artist, or creating a new one), ensures a default gallery_recordings row with
// NULL recording years, and inserts a position=1 gallery_release_contents row.
// If the release already has any gallery_release_contents row, it is left
// unchanged and AlreadyLinked is true.
func (s *GalleryStore) LinkReleaseToAlbumWork(ctx context.Context, params LinkReleaseAlbumWorkParams) (LinkReleaseAlbumWorkResult, error) {
	releaseID := strings.TrimSpace(params.ReleaseID)
	title := strings.TrimSpace(params.Title)
	artistID := strings.TrimSpace(params.PrimaryArtistID)
	if releaseID == "" {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("%w: release_id is required", core.ErrInvalidInput)
	}
	if title == "" {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("%w: title is required", core.ErrInvalidInput)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("storage: acquire connection for link album work: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("storage: begin link album work tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (LinkReleaseAlbumWorkResult, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return LinkReleaseAlbumWorkResult{}, errors.Join(cause, fmt.Errorf("storage: rollback link album work tx: %w", rbErr))
			}
		}
		return LinkReleaseAlbumWorkResult{}, cause
	}

	// 1. Check if release is already linked.
	var existingContent GalleryReleaseContentRow
	var ds, ts, de, te sql.NullInt64
	err = conn.QueryRowContext(ctx,
		`SELECT id, release_id, recording_id, position, disc_start, track_start, disc_end, track_end
		   FROM gallery_release_contents
		  WHERE release_id = ?
		  ORDER BY position ASC, id ASC
		  LIMIT 1`, releaseID).
		Scan(&existingContent.ID, &existingContent.ReleaseID, &existingContent.RecordingID, &existingContent.Position, &ds, &ts, &de, &te)
	if err == nil {
		existingContent.DiscStart = intPtrFromNull(ds)
		existingContent.TrackStart = intPtrFromNull(ts)
		existingContent.DiscEnd = intPtrFromNull(de)
		existingContent.TrackEnd = intPtrFromNull(te)

		recRow := conn.QueryRowContext(ctx, `SELECT `+galleryRecordingCols+` FROM gallery_recordings WHERE id = ?`, existingContent.RecordingID)
		rec, rerr := scanGalleryRecordingInto(recRow.Scan)
		if rerr != nil {
			return rollback(fmt.Errorf("storage: load linked recording %q: %w", existingContent.RecordingID, rerr))
		}
		workRow := conn.QueryRowContext(ctx, `SELECT `+galleryWorkCols+` FROM gallery_works WHERE id = ?`, rec.WorkID)
		work, werr := scanGalleryWorkInto(workRow.Scan)
		if werr != nil {
			return rollback(fmt.Errorf("storage: load linked work %q: %w", rec.WorkID, werr))
		}
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			discardConn(conn)
		}
		return LinkReleaseAlbumWorkResult{
			Work:          work,
			Recording:     rec,
			Content:       existingContent,
			AlreadyLinked: true,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return rollback(fmt.Errorf("storage: check existing gallery_release_contents for %q: %w", releaseID, err))
	}

	// 2. Reuse matching album work by normalized title + primary_artist_id.
	var (
		work        GalleryWorkRow
		workCreated bool
	)
	var workQuery *sql.Row
	if artistID != "" {
		workQuery = conn.QueryRowContext(ctx,
			`SELECT `+galleryWorkCols+` FROM gallery_works
			  WHERE kind = 'album'
			    AND LOWER(TRIM(title)) = LOWER(TRIM(?))
			    AND primary_artist_id = ?
			  ORDER BY created_at, id
			  LIMIT 1`, title, artistID)
	} else {
		workQuery = conn.QueryRowContext(ctx,
			`SELECT `+galleryWorkCols+` FROM gallery_works
			  WHERE kind = 'album'
			    AND LOWER(TRIM(title)) = LOWER(TRIM(?))
			    AND primary_artist_id IS NULL
			  ORDER BY created_at, id
			  LIMIT 1`, title)
	}
	work, err = scanGalleryWorkInto(workQuery.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		workID, idErr := core.NewUUIDv4()
		if idErr != nil {
			return rollback(fmt.Errorf("storage: generate gallery_work id: %w", idErr))
		}
		now := s.nowRFC3339()
		if _, insErr := conn.ExecContext(ctx,
			`INSERT INTO gallery_works
			    (id, kind, title, primary_artist_id, first_release_year, first_release_date, vinyl_available, created_at, updated_at)
			 VALUES (?, 'album', ?, ?, ?, ?, 1, ?, ?)`,
			workID, title, nullString(artistID), nullInt(params.FirstReleaseYear), nullString(params.FirstReleaseDate), now, now); insErr != nil {
			return rollback(fmt.Errorf("storage: insert gallery_work %q: %w", workID, insErr))
		}
		work = GalleryWorkRow{
			ID:               workID,
			Kind:             "album",
			Title:            title,
			PrimaryArtistID:  artistID,
			FirstReleaseYear: params.FirstReleaseYear,
			FirstReleaseDate: strings.TrimSpace(params.FirstReleaseDate),
			VinylAvailable:   true,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		workCreated = true
	} else if err != nil {
		return rollback(fmt.Errorf("storage: find matching gallery_work for %q: %w", title, err))
	}

	// 3. Ensure default album recording (recording_year_start/end stay NULL).
	rec, _, err := s.ensureAlbumDefaultRecordingTx(ctx, conn, work.ID)
	if err != nil {
		return rollback(err)
	}

	// 4. Bind release -> recording at position 1.
	contentID, err := core.NewUUIDv4()
	if err != nil {
		return rollback(fmt.Errorf("storage: generate gallery_release_content id: %w", err))
	}
	content := GalleryReleaseContentRow{
		ID:          contentID,
		ReleaseID:   releaseID,
		RecordingID: rec.ID,
		Position:    1,
	}
	if err := upsertReleaseContentExec(ctx, conn, content); err != nil {
		return rollback(err)
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit link album work tx: %w", err))
	}
	inTx = false
	return LinkReleaseAlbumWorkResult{
		Work:        work,
		Recording:   rec,
		Content:     content,
		WorkCreated: workCreated,
	}, nil
}

// FindAlbumWorksByArtistAndTitleCI returns album-kind gallery_works rows
// matching primary_artist_id and normalized title (case-insensitive, trimmed).
func (s *GalleryStore) FindAlbumWorksByArtistAndTitleCI(ctx context.Context, artistID, title string) ([]GalleryWorkRow, error) {
	aid := strings.TrimSpace(artistID)
	t := strings.TrimSpace(title)
	if aid == "" || t == "" {
		return []GalleryWorkRow{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+galleryWorkCols+`
		   FROM gallery_works
		  WHERE kind = 'album'
		    AND primary_artist_id = ?
		    AND LOWER(TRIM(title)) = LOWER(TRIM(?))
		  ORDER BY created_at ASC, id ASC`, aid, t)
	if err != nil {
		return nil, fmt.Errorf("storage: find album gallery_works by artist/title: %w", err)
	}
	defer rows.Close()
	out := []GalleryWorkRow{}
	for rows.Next() {
		w, err := scanGalleryWorkInto(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("storage: scan album gallery_work: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// ListReleaseIDsByWork returns distinct release IDs linked to workID via
// gallery_release_contents -> gallery_recordings.
func (s *GalleryStore) ListReleaseIDsByWork(ctx context.Context, workID string) ([]string, error) {
	wid := strings.TrimSpace(workID)
	if wid == "" {
		return []string{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT rc.release_id
		   FROM gallery_release_contents rc
		   JOIN gallery_recordings r ON r.id = rc.recording_id
		  WHERE r.work_id = ?
		  ORDER BY rc.release_id ASC`, wid)
	if err != nil {
		return nil, fmt.Errorf("storage: list release ids by work %q: %w", wid, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: scan release id by work: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// LinkReleaseToSpecificWork binds releaseID to an existing gallery_works row
// (album or composition) inside a single BEGIN IMMEDIATE transaction. If the
// release is already linked to any content slot, it is returned unchanged with
// AlreadyLinked = true.
func (s *GalleryStore) LinkReleaseToSpecificWork(ctx context.Context, releaseID, workID string) (LinkReleaseAlbumWorkResult, error) {
	releaseID = strings.TrimSpace(releaseID)
	workID = strings.TrimSpace(workID)
	if releaseID == "" || workID == "" {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("%w: release_id and work_id are required", core.ErrInvalidInput)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("storage: acquire connection for link specific work: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("storage: begin link specific work tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (LinkReleaseAlbumWorkResult, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return LinkReleaseAlbumWorkResult{}, errors.Join(cause, fmt.Errorf("storage: rollback link specific work tx: %w", rbErr))
			}
		}
		return LinkReleaseAlbumWorkResult{}, cause
	}

	// 1. Check if release is already linked.
	var existingContent GalleryReleaseContentRow
	var ds, ts, de, te sql.NullInt64
	err = conn.QueryRowContext(ctx,
		`SELECT id, release_id, recording_id, position, disc_start, track_start, disc_end, track_end
		   FROM gallery_release_contents
		  WHERE release_id = ?
		  ORDER BY position ASC, id ASC
		  LIMIT 1`, releaseID).
		Scan(&existingContent.ID, &existingContent.ReleaseID, &existingContent.RecordingID, &existingContent.Position, &ds, &ts, &de, &te)
	if err == nil {
		existingContent.DiscStart = intPtrFromNull(ds)
		existingContent.TrackStart = intPtrFromNull(ts)
		existingContent.DiscEnd = intPtrFromNull(de)
		existingContent.TrackEnd = intPtrFromNull(te)
		recRow := conn.QueryRowContext(ctx, `SELECT `+galleryRecordingCols+` FROM gallery_recordings WHERE id = ?`, existingContent.RecordingID)
		rec, rerr := scanGalleryRecordingInto(recRow.Scan)
		if rerr != nil {
			return rollback(fmt.Errorf("storage: load linked recording %q: %w", existingContent.RecordingID, rerr))
		}
		workRow := conn.QueryRowContext(ctx, `SELECT `+galleryWorkCols+` FROM gallery_works WHERE id = ?`, rec.WorkID)
		work, werr := scanGalleryWorkInto(workRow.Scan)
		if werr != nil {
			return rollback(fmt.Errorf("storage: load linked work %q: %w", rec.WorkID, werr))
		}
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			discardConn(conn)
		}
		return LinkReleaseAlbumWorkResult{
			Work:          work,
			Recording:     rec,
			Content:       existingContent,
			AlreadyLinked: true,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return rollback(fmt.Errorf("storage: check existing gallery_release_contents for %q: %w", releaseID, err))
	}

	// 2. Load target work.
	workRow := conn.QueryRowContext(ctx, `SELECT `+galleryWorkCols+` FROM gallery_works WHERE id = ?`, workID)
	work, err := scanGalleryWorkInto(workRow.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return rollback(fmt.Errorf("%w: gallery_work %q", core.ErrNotFound, workID))
	}
	if err != nil {
		return rollback(fmt.Errorf("storage: load gallery_work %q: %w", workID, err))
	}

	// 3. Reuse first existing recording, or create a default placeholder recording.
	var rec GalleryRecordingRow
	existingRecRow := conn.QueryRowContext(ctx,
		`SELECT `+galleryRecordingCols+`
		   FROM gallery_recordings
		  WHERE work_id = ?
		  ORDER BY COALESCE(recording_year_start, 9999), id
		  LIMIT 1`, work.ID)
	rec, err = scanGalleryRecordingInto(existingRecRow.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		recID, idErr := core.NewUUIDv4()
		if idErr != nil {
			return rollback(fmt.Errorf("storage: generate default recording id: %w", idErr))
		}
		now := s.nowRFC3339()
		if _, insErr := conn.ExecContext(ctx,
			`INSERT INTO gallery_recordings
			    (id, work_id, performers_json, recording_year_start, recording_year_end,
			     recording_venue, audio_channel, is_live, is_excerpt, excerpt_note, sung_language, created_at, updated_at)
			 VALUES (?, ?, '[]', NULL, NULL, NULL, 'unknown', 0, 0, NULL, NULL, ?, ?)`,
			recID, work.ID, now, now); insErr != nil {
			return rollback(fmt.Errorf("storage: insert default gallery_recording for work %q: %w", work.ID, insErr))
		}
		rec = GalleryRecordingRow{
			ID:             recID,
			WorkID:         work.ID,
			PerformersJSON: "[]",
			AudioChannel:   "unknown",
			CreatedAt:      now,
			UpdatedAt:      now,
		}
	} else if err != nil {
		return rollback(fmt.Errorf("storage: query recordings for work %q: %w", work.ID, err))
	}

	// 4. Bind release -> recording at position 1.
	contentID, err := core.NewUUIDv4()
	if err != nil {
		return rollback(fmt.Errorf("storage: generate gallery_release_content id: %w", err))
	}
	content := GalleryReleaseContentRow{
		ID:          contentID,
		ReleaseID:   releaseID,
		RecordingID: rec.ID,
		Position:    1,
	}
	if err := upsertReleaseContentExec(ctx, conn, content); err != nil {
		return rollback(err)
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit link specific work tx: %w", err))
	}
	inTx = false
	return LinkReleaseAlbumWorkResult{
		Work:      work,
		Recording: rec,
		Content:   content,
	}, nil
}

// CreateAndLinkAlbumWork always creates a brand-new album-kind gallery_works
// row (unless releaseID is already linked) and binds releaseID to it with a
// default recording. Used when intake specifies resolution=new_work.
func (s *GalleryStore) CreateAndLinkAlbumWork(ctx context.Context, params LinkReleaseAlbumWorkParams, releaseType string) (LinkReleaseAlbumWorkResult, error) {
	releaseID := strings.TrimSpace(params.ReleaseID)
	title := strings.TrimSpace(params.Title)
	artistID := strings.TrimSpace(params.PrimaryArtistID)
	relType := strings.TrimSpace(releaseType)
	if releaseID == "" || title == "" {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("%w: release_id and title are required", core.ErrInvalidInput)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("storage: acquire connection for create album work: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return LinkReleaseAlbumWorkResult{}, fmt.Errorf("storage: begin create album work tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (LinkReleaseAlbumWorkResult, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return LinkReleaseAlbumWorkResult{}, errors.Join(cause, fmt.Errorf("storage: rollback create album work tx: %w", rbErr))
			}
		}
		return LinkReleaseAlbumWorkResult{}, cause
	}

	// If already linked, leave untouched.
	var existingContent GalleryReleaseContentRow
	var ds, ts, de, te sql.NullInt64
	err = conn.QueryRowContext(ctx,
		`SELECT id, release_id, recording_id, position, disc_start, track_start, disc_end, track_end
		   FROM gallery_release_contents
		  WHERE release_id = ?
		  ORDER BY position ASC, id ASC
		  LIMIT 1`, releaseID).
		Scan(&existingContent.ID, &existingContent.ReleaseID, &existingContent.RecordingID, &existingContent.Position, &ds, &ts, &de, &te)
	if err == nil {
		existingContent.DiscStart = intPtrFromNull(ds)
		existingContent.TrackStart = intPtrFromNull(ts)
		existingContent.DiscEnd = intPtrFromNull(de)
		existingContent.TrackEnd = intPtrFromNull(te)
		recRow := conn.QueryRowContext(ctx, `SELECT `+galleryRecordingCols+` FROM gallery_recordings WHERE id = ?`, existingContent.RecordingID)
		rec, rerr := scanGalleryRecordingInto(recRow.Scan)
		if rerr != nil {
			return rollback(fmt.Errorf("storage: load linked recording %q: %w", existingContent.RecordingID, rerr))
		}
		workRow := conn.QueryRowContext(ctx, `SELECT `+galleryWorkCols+` FROM gallery_works WHERE id = ?`, rec.WorkID)
		work, werr := scanGalleryWorkInto(workRow.Scan)
		if werr != nil {
			return rollback(fmt.Errorf("storage: load linked work %q: %w", rec.WorkID, werr))
		}
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			discardConn(conn)
		}
		return LinkReleaseAlbumWorkResult{
			Work:          work,
			Recording:     rec,
			Content:       existingContent,
			AlreadyLinked: true,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return rollback(fmt.Errorf("storage: check existing gallery_release_contents for %q: %w", releaseID, err))
	}

	workID, idErr := core.NewUUIDv4()
	if idErr != nil {
		return rollback(fmt.Errorf("storage: generate gallery_work id: %w", idErr))
	}
	now := s.nowRFC3339()
	if _, insErr := conn.ExecContext(ctx,
		`INSERT INTO gallery_works
		    (id, kind, title, primary_artist_id, first_release_year, first_release_date, release_type, vinyl_available, created_at, updated_at)
		 VALUES (?, 'album', ?, ?, ?, ?, ?, 1, ?, ?)`,
		workID, title, nullString(artistID), nullInt(params.FirstReleaseYear), nullString(params.FirstReleaseDate), nullString(relType), now, now); insErr != nil {
		return rollback(fmt.Errorf("storage: insert gallery_work %q: %w", workID, insErr))
	}
	work := GalleryWorkRow{
		ID:               workID,
		Kind:             "album",
		Title:            title,
		PrimaryArtistID:  artistID,
		FirstReleaseYear: params.FirstReleaseYear,
		FirstReleaseDate: strings.TrimSpace(params.FirstReleaseDate),
		ReleaseType:      relType,
		VinylAvailable:   true,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	rec, _, err := s.ensureAlbumDefaultRecordingTx(ctx, conn, work.ID)
	if err != nil {
		return rollback(err)
	}

	contentID, err := core.NewUUIDv4()
	if err != nil {
		return rollback(fmt.Errorf("storage: generate gallery_release_content id: %w", err))
	}
	content := GalleryReleaseContentRow{
		ID:          contentID,
		ReleaseID:   releaseID,
		RecordingID: rec.ID,
		Position:    1,
	}
	if err := upsertReleaseContentExec(ctx, conn, content); err != nil {
		return rollback(err)
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit create album work tx: %w", err))
	}
	inTx = false
	return LinkReleaseAlbumWorkResult{
		Work:        work,
		Recording:   rec,
		Content:     content,
		WorkCreated: true,
	}, nil
}

// SetWorkReleaseTypeIfEmpty fills gallery_works.release_type only when it is
// currently NULL or blank so existing curated classifications are never clobbered.
func (s *GalleryStore) SetWorkReleaseTypeIfEmpty(ctx context.Context, workID, releaseType string) error {
	wid := strings.TrimSpace(workID)
	rt := strings.TrimSpace(releaseType)
	if wid == "" || rt == "" {
		return nil
	}
	now := s.nowRFC3339()
	if _, err := s.db.ExecContext(ctx,
		`UPDATE gallery_works
		    SET release_type = ?, updated_at = ?
		  WHERE id = ?
		    AND (release_type IS NULL OR TRIM(release_type) = '')`,
		rt, now, wid); err != nil {
		return fmt.Errorf("storage: set gallery_work %q release_type: %w", wid, err)
	}
	return nil
}

func (s *GalleryStore) GetReleaseContent(ctx context.Context, id string) (GalleryReleaseContentRow, error) {
	var r GalleryReleaseContentRow
	var ds, ts, de, te sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, release_id, recording_id, position, disc_start, track_start, disc_end, track_end
		   FROM gallery_release_contents WHERE id = ?`, id).
		Scan(&r.ID, &r.ReleaseID, &r.RecordingID, &r.Position, &ds, &ts, &de, &te)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_release_content %q", core.ErrNotFound, id)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_release_content %q: %w", id, err)
	}
	r.DiscStart = intPtrFromNull(ds)
	r.TrackStart = intPtrFromNull(ts)
	r.DiscEnd = intPtrFromNull(de)
	r.TrackEnd = intPtrFromNull(te)
	return r, nil
}

// ListContentsByRelease returns all content slots for releaseID ordered by
// position ASC, joined with their recording and underlying work rows.
func (s *GalleryStore) ListContentsByRelease(ctx context.Context, releaseID string) ([]GalleryReleaseContentDetail, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT rc.id, rc.release_id, rc.recording_id, rc.position,
		        rc.disc_start, rc.track_start, rc.disc_end, rc.track_end,
		        r.id, r.work_id, r.performers_json, r.recording_year_start, r.recording_year_end,
		        r.recording_date_text, r.recording_venue, r.audio_channel, r.is_live, r.is_excerpt, r.excerpt_note,
		        r.personal_note, r.sung_language, r.created_at, r.updated_at,
		        w.id, w.kind, w.title, w.title_aliases_json, w.primary_artist_id,
		        w.first_release_year, w.first_release_date, w.release_type, w.vinyl_available, w.studio_catalog_order,
		        w.catalogue_system, w.catalogue_number, w.work_form, w.key_signature,
		        w.original_title, w.nickname, w.composition_year_text, w.created_at, w.updated_at
		   FROM gallery_release_contents rc
		   JOIN gallery_recordings r ON r.id = rc.recording_id
		   JOIN gallery_works w ON w.id = r.work_id
		  WHERE rc.release_id = ?
		  ORDER BY rc.position ASC, rc.id ASC`, releaseID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_release_contents for release %q: %w", releaseID, err)
	}
	defer rows.Close()

	out := []GalleryReleaseContentDetail{}
	for rows.Next() {
		var item GalleryReleaseContentDetail
		var ds, ts, de, te sql.NullInt64
		var performers, recDateText, venue, excerptNote, personalNote, sungLang sql.NullString
		var yrStart, yrEnd sql.NullInt64
		var isLive, isExcerpt int
		var aliases, artistID, releaseDate, releaseType, catSys, catNum, workForm, keySig sql.NullString
		var originalTitle, nickname, compYearText sql.NullString
		var releaseYear, catalogOrder sql.NullInt64
		var vinylAvail int

		if err := rows.Scan(
			&item.Content.ID, &item.Content.ReleaseID, &item.Content.RecordingID, &item.Content.Position,
			&ds, &ts, &de, &te,
			&item.Recording.ID, &item.Recording.WorkID, &performers, &yrStart, &yrEnd,
			&recDateText, &venue, &item.Recording.AudioChannel, &isLive, &isExcerpt, &excerptNote,
			&personalNote, &sungLang, &item.Recording.CreatedAt, &item.Recording.UpdatedAt,
			&item.Work.ID, &item.Work.Kind, &item.Work.Title, &aliases, &artistID,
			&releaseYear, &releaseDate, &releaseType, &vinylAvail, &catalogOrder,
			&catSys, &catNum, &workForm, &keySig,
			&originalTitle, &nickname, &compYearText, &item.Work.CreatedAt, &item.Work.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_release_content detail: %w", err)
		}

		item.Content.DiscStart = intPtrFromNull(ds)
		item.Content.TrackStart = intPtrFromNull(ts)
		item.Content.DiscEnd = intPtrFromNull(de)
		item.Content.TrackEnd = intPtrFromNull(te)

		item.Recording.PerformersJSON = performers.String
		item.Recording.RecordingYearStart = intPtrFromNull(yrStart)
		item.Recording.RecordingYearEnd = intPtrFromNull(yrEnd)
		item.Recording.RecordingDateText = recDateText.String
		item.Recording.RecordingVenue = venue.String
		item.Recording.IsLive = isLive != 0
		item.Recording.IsExcerpt = isExcerpt != 0
		item.Recording.ExcerptNote = excerptNote.String
		item.Recording.PersonalNote = personalNote.String
		item.Recording.SungLanguage = sungLang.String

		item.Work.TitleAliasesJSON = aliases.String
		item.Work.PrimaryArtistID = artistID.String
		item.Work.FirstReleaseYear = intPtrFromNull(releaseYear)
		item.Work.FirstReleaseDate = releaseDate.String
		item.Work.ReleaseType = releaseType.String
		item.Work.VinylAvailable = vinylAvail != 0
		item.Work.StudioCatalogOrder = intPtrFromNull(catalogOrder)
		item.Work.CatalogueSystem = catSys.String
		item.Work.CatalogueNumber = catNum.String
		item.Work.WorkForm = workForm.String
		item.Work.KeySignature = keySig.String
		item.Work.OriginalTitle = originalTitle.String
		item.Work.Nickname = nickname.String
		item.Work.CompositionYearText = compYearText.String

		out = append(out, item)
	}
	return out, rows.Err()
}

// ListFirstWorkIDByReleaseIDs batch-loads the first linked work_id (ordered by
// content position ASC, content id ASC) for each release in releaseIDs.
func (s *GalleryStore) ListFirstWorkIDByReleaseIDs(ctx context.Context, releaseIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(releaseIDs))
	if len(releaseIDs) == 0 {
		return out, nil
	}
	const chunkSize = 500
	for start := 0; start < len(releaseIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(releaseIDs) {
			end = len(releaseIDs)
		}
		chunk := releaseIDs[start:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args[i] = id
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT rc.release_id, r.work_id
			   FROM gallery_release_contents rc
			   JOIN gallery_recordings r ON r.id = rc.recording_id
			  WHERE rc.release_id IN (`+strings.Join(placeholders, ",")+`)
			  ORDER BY rc.release_id ASC, rc.position ASC, rc.id ASC`,
			args...)
		if err != nil {
			return nil, fmt.Errorf("storage: batch list first work_id by release_ids: %w", err)
		}
		for rows.Next() {
			var relID, workID string
			if err := rows.Scan(&relID, &workID); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("storage: scan first work_id by release_id: %w", err)
			}
			if _, exists := out[relID]; !exists {
				out[relID] = workID
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func (s *GalleryStore) DeleteReleaseContent(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM gallery_release_contents WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("storage: delete gallery_release_content %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: gallery_release_content %q", core.ErrNotFound, id)
	}
	return nil
}

// --- gallery_release_profiles ---

// SetReleaseRepertoire sets or updates only the repertoire of a release profile.
// It never clears or modifies tracklist_json, credits_json, liner_notes, or
// archive_source on an existing row.
func (s *GalleryStore) SetReleaseRepertoire(ctx context.Context, releaseID, repertoire string) (GalleryReleaseProfileRow, error) {
	releaseID = strings.TrimSpace(releaseID)
	repertoire = strings.TrimSpace(repertoire)
	if releaseID == "" {
		return GalleryReleaseProfileRow{}, fmt.Errorf("%w: release_id is required", core.ErrInvalidInput)
	}
	if repertoire == "" {
		return GalleryReleaseProfileRow{}, fmt.Errorf("%w: repertoire is required", core.ErrInvalidInput)
	}
	now := s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_release_profiles
		    (release_id, repertoire, created_at, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(release_id) DO UPDATE SET
		    repertoire = excluded.repertoire,
		    updated_at = excluded.updated_at`,
		releaseID, repertoire, now, now)
	if err != nil {
		return GalleryReleaseProfileRow{}, fmt.Errorf("storage: set gallery_release_profile repertoire %q: %w", releaseID, err)
	}
	return s.GetReleaseProfile(ctx, releaseID)
}

// UpsertReleaseArchiveCache creates or updates rebuildable external archive
// cache fields on gallery_release_profiles. Nil patch pointers preserve the
// existing column value; non-nil pointers overwrite it (empty/whitespace clears
// to SQL NULL). Updating an existing row never modifies repertoire; inserting a
// new row defaults repertoire to 'pop'.
func (s *GalleryStore) UpsertReleaseArchiveCache(ctx context.Context, patch GalleryReleaseArchiveCachePatch) (GalleryReleaseProfileRow, error) {
	releaseID := strings.TrimSpace(patch.ReleaseID)
	if releaseID == "" {
		return GalleryReleaseProfileRow{}, fmt.Errorf("%w: release_id is required", core.ErrInvalidInput)
	}
	setTracklist, valTracklist := optionalNullString(patch.TracklistJSON)
	setCredits, valCredits := optionalNullString(patch.CreditsJSON)
	setLinerNotes, valLinerNotes := optionalNullString(patch.LinerNotes)
	setArchiveSource, valArchiveSource := optionalNullString(patch.ArchiveSource)

	now := s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_release_profiles
		    (release_id, repertoire, tracklist_json, credits_json, liner_notes, archive_source, created_at, updated_at)
		 VALUES (?, 'pop', ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(release_id) DO UPDATE SET
		    tracklist_json = CASE WHEN ? = 1 THEN excluded.tracklist_json ELSE gallery_release_profiles.tracklist_json END,
		    credits_json   = CASE WHEN ? = 1 THEN excluded.credits_json   ELSE gallery_release_profiles.credits_json   END,
		    liner_notes    = CASE WHEN ? = 1 THEN excluded.liner_notes    ELSE gallery_release_profiles.liner_notes    END,
		    archive_source = CASE WHEN ? = 1 THEN excluded.archive_source ELSE gallery_release_profiles.archive_source END,
		    updated_at     = excluded.updated_at`,
		releaseID, valTracklist, valCredits, valLinerNotes, valArchiveSource, now, now,
		setTracklist, setCredits, setLinerNotes, setArchiveSource)
	if err != nil {
		return GalleryReleaseProfileRow{}, fmt.Errorf("storage: upsert gallery_release_profile archive cache %q: %w", releaseID, err)
	}
	return s.GetReleaseProfile(ctx, releaseID)
}

// ClearReleaseArchiveCache NULLs only rebuildable external cache columns on
// gallery_release_profiles (tracklist_json, credits_json, liner_notes,
// archive_source) without deleting rows or modifying repertoire. When releaseID
// is empty, all rows are cleared.
func (s *GalleryStore) ClearReleaseArchiveCache(ctx context.Context, releaseID string) (int64, error) {
	now := s.nowRFC3339()
	releaseID = strings.TrimSpace(releaseID)
	var (
		res sql.Result
		err error
	)
	if releaseID != "" {
		res, err = s.db.ExecContext(ctx,
			`UPDATE gallery_release_profiles
			    SET tracklist_json = NULL,
			        credits_json   = NULL,
			        liner_notes    = NULL,
			        archive_source = NULL,
			        updated_at     = ?
			  WHERE release_id = ?`,
			now, releaseID)
	} else {
		res, err = s.db.ExecContext(ctx,
			`UPDATE gallery_release_profiles
			    SET tracklist_json = NULL,
			        credits_json   = NULL,
			        liner_notes    = NULL,
			        archive_source = NULL,
			        updated_at     = ?`,
			now)
	}
	if err != nil {
		return 0, fmt.Errorf("storage: clear gallery_release_profile archive cache: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// UpsertReleaseClassicalProfile inserts or updates only classical release
// profile columns (repertoire, is_box_set, disc_count) while preserving
// existing archive cache fields (tracklist_json, credits_json, liner_notes,
// archive_source).
func (s *GalleryStore) UpsertReleaseClassicalProfile(ctx context.Context, releaseID, repertoire string, isBoxSet bool, discCount *int) (GalleryReleaseProfileRow, error) {
	releaseID = strings.TrimSpace(releaseID)
	repertoire = strings.TrimSpace(repertoire)
	if releaseID == "" {
		return GalleryReleaseProfileRow{}, fmt.Errorf("%w: release_id is required", core.ErrInvalidInput)
	}
	if repertoire == "" {
		repertoire = "classical"
	}
	now := s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_release_profiles
		    (release_id, repertoire, is_box_set, disc_count, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(release_id) DO UPDATE SET
		    repertoire = excluded.repertoire,
		    is_box_set = excluded.is_box_set,
		    disc_count = excluded.disc_count,
		    updated_at = excluded.updated_at`,
		releaseID, repertoire, boolToInt(isBoxSet), nullInt(discCount), now, now)
	if err != nil {
		return GalleryReleaseProfileRow{}, fmt.Errorf("storage: upsert classical gallery_release_profile %q: %w", releaseID, err)
	}
	return s.GetReleaseProfile(ctx, releaseID)
}

// UpsertReleaseClassicalProfileWithNotes inserts or updates classical release
// profile columns including optional edition_note and review_badges_json while
// preserving archive cache fields (tracklist_json, credits_json, liner_notes,
// archive_source).
func (s *GalleryStore) UpsertReleaseClassicalProfileWithNotes(ctx context.Context, patch GalleryReleaseClassicalPatch) (GalleryReleaseProfileRow, error) {
	releaseID := strings.TrimSpace(patch.ReleaseID)
	repertoire := strings.TrimSpace(patch.Repertoire)
	if releaseID == "" {
		return GalleryReleaseProfileRow{}, fmt.Errorf("%w: release_id is required", core.ErrInvalidInput)
	}
	if repertoire == "" {
		repertoire = "classical"
	}
	setEdition, valEdition := optionalNullString(patch.EditionNote)
	setBadges, valBadges := optionalNullString(patch.ReviewBadgesJSON)
	now := s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_release_profiles
		    (release_id, repertoire, is_box_set, disc_count, edition_note, review_badges_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(release_id) DO UPDATE SET
		    repertoire         = excluded.repertoire,
		    is_box_set         = excluded.is_box_set,
		    disc_count         = excluded.disc_count,
		    edition_note       = CASE WHEN ? = 1 THEN excluded.edition_note       ELSE gallery_release_profiles.edition_note END,
		    review_badges_json = CASE WHEN ? = 1 THEN excluded.review_badges_json ELSE gallery_release_profiles.review_badges_json END,
		    updated_at         = excluded.updated_at`,
		releaseID, repertoire, boolToInt(patch.IsBoxSet), nullInt(patch.DiscCount), valEdition, valBadges, now, now,
		setEdition, setBadges)
	if err != nil {
		return GalleryReleaseProfileRow{}, fmt.Errorf("storage: upsert classical gallery_release_profile %q: %w", releaseID, err)
	}
	return s.GetReleaseProfile(ctx, releaseID)
}

func (s *GalleryStore) GetReleaseProfile(ctx context.Context, releaseID string) (GalleryReleaseProfileRow, error) {
	var r GalleryReleaseProfileRow
	var isBoxSet int
	var discCount sql.NullInt64
	var tracklist, credits, notes, source, editionNote, reviewBadges sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT release_id, repertoire, is_box_set, disc_count, tracklist_json, credits_json, liner_notes, archive_source, edition_note, review_badges_json, created_at, updated_at
		   FROM gallery_release_profiles WHERE release_id = ?`, releaseID).
		Scan(&r.ReleaseID, &r.Repertoire, &isBoxSet, &discCount, &tracklist, &credits, &notes, &source, &editionNote, &reviewBadges, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_release_profile %q", core.ErrNotFound, releaseID)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_release_profile %q: %w", releaseID, err)
	}
	r.IsBoxSet = isBoxSet != 0
	r.DiscCount = intPtrFromNull(discCount)
	r.TracklistJSON = tracklist.String
	r.CreditsJSON = credits.String
	r.LinerNotes = notes.String
	r.ArchiveSource = source.String
	r.EditionNote = editionNote.String
	r.ReviewBadgesJSON = reviewBadges.String
	return r, nil
}

func (s *GalleryStore) ListReleaseProfiles(ctx context.Context) ([]GalleryReleaseProfileRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT release_id, repertoire, is_box_set, disc_count, tracklist_json, credits_json, liner_notes, archive_source, edition_note, review_badges_json, created_at, updated_at
		   FROM gallery_release_profiles ORDER BY release_id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_release_profiles: %w", err)
	}
	defer rows.Close()
	out := []GalleryReleaseProfileRow{}
	for rows.Next() {
		var r GalleryReleaseProfileRow
		var isBoxSet int
		var discCount sql.NullInt64
		var tracklist, credits, notes, source, editionNote, reviewBadges sql.NullString
		if err := rows.Scan(&r.ReleaseID, &r.Repertoire, &isBoxSet, &discCount, &tracklist, &credits, &notes, &source, &editionNote, &reviewBadges, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_release_profile: %w", err)
		}
		r.IsBoxSet = isBoxSet != 0
		r.DiscCount = intPtrFromNull(discCount)
		r.TracklistJSON = tracklist.String
		r.CreditsJSON = credits.String
		r.LinerNotes = notes.String
		r.ArchiveSource = source.String
		r.EditionNote = editionNote.String
		r.ReviewBadgesJSON = reviewBadges.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- gallery_covers ---

func (s *GalleryStore) CreateCover(ctx context.Context, row GalleryCoverRow) (GalleryCoverRow, error) {
	row.CreatedAt = s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_covers
		    (id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		row.ID, nullString(row.WorkID), nullString(row.ReleaseID),
		row.RelPath, row.MimeType, nullInt(row.Width), nullInt(row.Height),
		nullString(row.DominantRGB), row.SHA256, row.CreatedAt)
	if err != nil {
		return GalleryCoverRow{}, fmt.Errorf("storage: create gallery_cover %q: %w", row.ID, err)
	}
	return row, nil
}

// UpsertCoverByTargetAndSHA256 idempotently registers or updates a cover row
// scoped to exactly one target (either release_id or work_id) and its SHA-256.
// If a matching row already exists for that target and digest, its metadata is
// updated in place and created is false; otherwise a new row is inserted.
func (s *GalleryStore) UpsertCoverByTargetAndSHA256(ctx context.Context, row GalleryCoverRow) (GalleryCoverRow, bool, error) {
	relID := strings.TrimSpace(row.ReleaseID)
	workID := strings.TrimSpace(row.WorkID)
	if (relID == "") == (workID == "") {
		return GalleryCoverRow{}, false, fmt.Errorf("%w: exactly one of release_id or work_id is required", core.ErrInvalidInput)
	}
	relPath := strings.TrimSpace(row.RelPath)
	mimeType := strings.TrimSpace(row.MimeType)
	sha := strings.TrimSpace(row.SHA256)
	if relPath == "" || mimeType == "" || sha == "" {
		return GalleryCoverRow{}, false, fmt.Errorf("%w: rel_path, mime_type, and sha256 are required", core.ErrInvalidInput)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return GalleryCoverRow{}, false, fmt.Errorf("storage: acquire connection for cover upsert: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return GalleryCoverRow{}, false, fmt.Errorf("storage: begin cover upsert tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (GalleryCoverRow, bool, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return GalleryCoverRow{}, false, errors.Join(cause, fmt.Errorf("storage: rollback cover upsert tx: %w", rbErr))
			}
		}
		return GalleryCoverRow{}, false, cause
	}

	var existingID, existingCreatedAt string
	var findErr error
	if relID != "" {
		findErr = conn.QueryRowContext(ctx,
			`SELECT id, created_at FROM gallery_covers
			  WHERE release_id = ? AND work_id IS NULL AND sha256 = ?
			  ORDER BY created_at, id LIMIT 1`, relID, sha).Scan(&existingID, &existingCreatedAt)
	} else {
		findErr = conn.QueryRowContext(ctx,
			`SELECT id, created_at FROM gallery_covers
			  WHERE work_id = ? AND release_id IS NULL AND sha256 = ?
			  ORDER BY created_at, id LIMIT 1`, workID, sha).Scan(&existingID, &existingCreatedAt)
	}

	if findErr == nil {
		if _, err := conn.ExecContext(ctx,
			`UPDATE gallery_covers
			    SET rel_path = ?, mime_type = ?, width = ?, height = ?, dominant_rgb = ?
			  WHERE id = ?`,
			relPath, mimeType, nullInt(row.Width), nullInt(row.Height), nullString(row.DominantRGB), existingID); err != nil {
			return rollback(fmt.Errorf("storage: update gallery_cover %q: %w", existingID, err))
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return rollback(fmt.Errorf("storage: commit cover update tx: %w", err))
		}
		inTx = false
		return GalleryCoverRow{
			ID:          existingID,
			WorkID:      workID,
			ReleaseID:   relID,
			RelPath:     relPath,
			MimeType:    mimeType,
			Width:       row.Width,
			Height:      row.Height,
			DominantRGB: strings.TrimSpace(row.DominantRGB),
			SHA256:      sha,
			CreatedAt:   existingCreatedAt,
		}, false, nil
	}
	if !errors.Is(findErr, sql.ErrNoRows) {
		return rollback(fmt.Errorf("storage: lookup existing gallery_cover: %w", findErr))
	}

	id := strings.TrimSpace(row.ID)
	if id == "" {
		id, err = core.NewUUIDv4()
		if err != nil {
			return rollback(fmt.Errorf("storage: generate gallery_cover id: %w", err))
		}
	}
	createdAt := s.nowRFC3339()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO gallery_covers
		    (id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, nullString(workID), nullString(relID),
		relPath, mimeType, nullInt(row.Width), nullInt(row.Height),
		nullString(row.DominantRGB), sha, createdAt); err != nil {
		return rollback(fmt.Errorf("storage: insert gallery_cover %q: %w", id, err))
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit cover insert tx: %w", err))
	}
	inTx = false
	return GalleryCoverRow{
		ID:          id,
		WorkID:      workID,
		ReleaseID:   relID,
		RelPath:     relPath,
		MimeType:    mimeType,
		Width:       row.Width,
		Height:      row.Height,
		DominantRGB: strings.TrimSpace(row.DominantRGB),
		SHA256:      sha,
		CreatedAt:   createdAt,
	}, true, nil
}

// ReplaceReleaseCover atomically replaces all release-scoped cover rows for
// row.ReleaseID (where work_id IS NULL) with a newly generated cover ID so the
// replacement immediately becomes primary and busts SHA/ID-keyed caches.
func (s *GalleryStore) ReplaceReleaseCover(ctx context.Context, row GalleryCoverRow) (GalleryCoverRow, error) {
	relID := strings.TrimSpace(row.ReleaseID)
	workID := strings.TrimSpace(row.WorkID)
	if relID == "" || workID != "" {
		return GalleryCoverRow{}, fmt.Errorf("%w: release_id is required and work_id must be empty", core.ErrInvalidInput)
	}
	relPath := strings.TrimSpace(row.RelPath)
	mimeType := strings.TrimSpace(row.MimeType)
	sha := strings.TrimSpace(row.SHA256)
	if relPath == "" || mimeType == "" || sha == "" {
		return GalleryCoverRow{}, fmt.Errorf("%w: rel_path, mime_type, and sha256 are required", core.ErrInvalidInput)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return GalleryCoverRow{}, fmt.Errorf("storage: acquire connection for cover replace: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return GalleryCoverRow{}, fmt.Errorf("storage: begin cover replace tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (GalleryCoverRow, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return GalleryCoverRow{}, errors.Join(cause, fmt.Errorf("storage: rollback cover replace tx: %w", rbErr))
			}
		}
		return GalleryCoverRow{}, cause
	}

	if _, err := conn.ExecContext(ctx,
		`DELETE FROM gallery_covers WHERE release_id = ? AND work_id IS NULL`, relID); err != nil {
		return rollback(fmt.Errorf("storage: delete old release covers for %q: %w", relID, err))
	}

	id := strings.TrimSpace(row.ID)
	if id == "" {
		id, err = core.NewUUIDv4()
		if err != nil {
			return rollback(fmt.Errorf("storage: generate gallery_cover id: %w", err))
		}
	}
	createdAt := s.nowRFC3339()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO gallery_covers
		    (id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at)
		 VALUES (?, NULL, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, relID, relPath, mimeType, nullInt(row.Width), nullInt(row.Height),
		nullString(row.DominantRGB), sha, createdAt); err != nil {
		return rollback(fmt.Errorf("storage: insert replacement gallery_cover %q: %w", id, err))
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit cover replace tx: %w", err))
	}
	inTx = false
	return GalleryCoverRow{
		ID:          id,
		ReleaseID:   relID,
		RelPath:     relPath,
		MimeType:    mimeType,
		Width:       row.Width,
		Height:      row.Height,
		DominantRGB: strings.TrimSpace(row.DominantRGB),
		SHA256:      sha,
		CreatedAt:   createdAt,
	}, nil
}

// GalleryIngestStatus summarizes gallery readiness across all active releases.
type GalleryIngestStatus struct {
	ActiveReleases          int `json:"active_releases"`
	LinkedWorkReleases      int `json:"linked_work_releases"`
	ReleasesWithCover       int `json:"releases_with_cover"`
	ReleasesWithDominantRGB int `json:"releases_with_dominant_rgb"`
	ReleasesWithTracklist   int `json:"releases_with_tracklist"`
	ReleasesWithCredits     int `json:"releases_with_credits"`
	ReleasesWithLyrics      int `json:"releases_with_lyrics"`
	LyricTracks             int `json:"lyric_tracks"`
	TranslatedLyricTracks   int `json:"translated_lyric_tracks"`
}

// GetGalleryIngestStatus computes gallery coverage counts over active releases
// inside a single read-only transaction.
func (s *GalleryStore) GetGalleryIngestStatus(ctx context.Context) (GalleryIngestStatus, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return GalleryIngestStatus{}, fmt.Errorf("storage: begin read-only tx for gallery ingest status: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var st GalleryIngestStatus
	err = tx.QueryRowContext(ctx, `
		WITH active_rels AS (
			SELECT DISTINCT release_id
			  FROM collection_items
			 WHERE status = 'active'
		)
		SELECT
			(SELECT COUNT(*) FROM active_rels),
			(SELECT COUNT(DISTINCT rc.release_id)
			   FROM gallery_release_contents rc
			   JOIN active_rels ar ON ar.release_id = rc.release_id),
			(SELECT COUNT(*) FROM active_rels ar
			  WHERE EXISTS (
				SELECT 1 FROM gallery_covers c WHERE c.release_id = ar.release_id
			  ) OR EXISTS (
				SELECT 1 FROM gallery_release_contents rc
				  JOIN gallery_recordings r ON r.id = rc.recording_id
				  JOIN gallery_covers c ON c.work_id = r.work_id
				 WHERE rc.release_id = ar.release_id
			  )),
			(SELECT COUNT(*) FROM active_rels ar
			  WHERE EXISTS (
				SELECT 1 FROM gallery_covers c
				 WHERE c.release_id = ar.release_id AND length(trim(coalesce(c.dominant_rgb, ''))) > 0
			  ) OR EXISTS (
				SELECT 1 FROM gallery_release_contents rc
				  JOIN gallery_recordings r ON r.id = rc.recording_id
				  JOIN gallery_covers c ON c.work_id = r.work_id
				 WHERE rc.release_id = ar.release_id AND length(trim(coalesce(c.dominant_rgb, ''))) > 0
			  )),
			(SELECT COUNT(*)
			   FROM gallery_release_profiles p
			   JOIN active_rels ar ON ar.release_id = p.release_id
			  WHERE p.tracklist_json IS NOT NULL
			    AND json_valid(p.tracklist_json)
			    AND json_type(p.tracklist_json) = 'array'
			    AND json_array_length(p.tracklist_json) > 0),
			(SELECT COUNT(*)
			   FROM gallery_release_profiles p
			   JOIN active_rels ar ON ar.release_id = p.release_id
			  WHERE p.credits_json IS NOT NULL
			    AND json_valid(p.credits_json)
			    AND (
					(json_type(p.credits_json) = 'array' AND json_array_length(p.credits_json) > 0)
					OR (json_type(p.credits_json) = 'object' AND EXISTS (SELECT 1 FROM json_each(p.credits_json)))
				)),
			(SELECT COUNT(DISTINCT tl.release_id)
			   FROM gallery_track_lyrics tl
			   JOIN active_rels ar ON ar.release_id = tl.release_id
			  WHERE length(trim(coalesce(tl.plain_text, ''), ' ' || char(9) || char(10) || char(13))) > 0
			     OR length(trim(coalesce(tl.synced_lrc, ''), ' ' || char(9) || char(10) || char(13))) > 0),
			(SELECT COUNT(*)
			   FROM gallery_track_lyrics tl
			   JOIN active_rels ar ON ar.release_id = tl.release_id
			  WHERE length(trim(coalesce(tl.plain_text, ''), ' ' || char(9) || char(10) || char(13))) > 0
			     OR length(trim(coalesce(tl.synced_lrc, ''), ' ' || char(9) || char(10) || char(13))) > 0),
			(SELECT COUNT(DISTINCT t.release_id || char(31) || t.disc_number || char(31) || t.track_number)
			   FROM gallery_track_lyric_translations t
			   JOIN active_rels ar ON ar.release_id = t.release_id
			  WHERE length(trim(coalesce(t.plain_text, ''), ' ' || char(9) || char(10) || char(13))) > 0
			     OR length(trim(coalesce(t.synced_lrc, ''), ' ' || char(9) || char(10) || char(13))) > 0)
	`).Scan(
		&st.ActiveReleases,
		&st.LinkedWorkReleases,
		&st.ReleasesWithCover,
		&st.ReleasesWithDominantRGB,
		&st.ReleasesWithTracklist,
		&st.ReleasesWithCredits,
		&st.ReleasesWithLyrics,
		&st.LyricTracks,
		&st.TranslatedLyricTracks,
	)
	if err != nil {
		return GalleryIngestStatus{}, fmt.Errorf("storage: query gallery ingest status: %w", err)
	}
	return st, nil
}

func (s *GalleryStore) GetCover(ctx context.Context, id string) (GalleryCoverRow, error) {
	var r GalleryCoverRow
	var workID, releaseID, rgb sql.NullString
	var width, height sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at
		   FROM gallery_covers WHERE id = ?`, id).
		Scan(&r.ID, &workID, &releaseID, &r.RelPath, &r.MimeType, &width, &height, &rgb, &r.SHA256, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_cover %q", core.ErrNotFound, id)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_cover %q: %w", id, err)
	}
	r.WorkID = workID.String
	r.ReleaseID = releaseID.String
	r.Width = intPtrFromNull(width)
	r.Height = intPtrFromNull(height)
	r.DominantRGB = rgb.String
	return r, nil
}

func (s *GalleryStore) ListCoversByWork(ctx context.Context, workID string) ([]GalleryCoverRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at
		   FROM gallery_covers WHERE work_id = ? ORDER BY created_at, id`, workID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_covers by work %q: %w", workID, err)
	}
	defer rows.Close()
	return scanGalleryCovers(rows)
}

func (s *GalleryStore) ListCoversByRelease(ctx context.Context, releaseID string) ([]GalleryCoverRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at
		   FROM gallery_covers WHERE release_id = ? ORDER BY created_at, id`, releaseID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_covers by release %q: %w", releaseID, err)
	}
	defer rows.Close()
	return scanGalleryCovers(rows)
}

func (s *GalleryStore) ListAllCovers(ctx context.Context) ([]GalleryCoverRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at
		   FROM gallery_covers ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list all gallery_covers: %w", err)
	}
	defer rows.Close()
	return scanGalleryCovers(rows)
}

func (s *GalleryStore) DeleteCover(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM gallery_covers WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("storage: delete gallery_cover %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: gallery_cover %q", core.ErrNotFound, id)
	}
	return nil
}

func scanGalleryCovers(rows *sql.Rows) ([]GalleryCoverRow, error) {
	out := []GalleryCoverRow{}
	for rows.Next() {
		var r GalleryCoverRow
		var workID, releaseID, rgb sql.NullString
		var width, height sql.NullInt64
		if err := rows.Scan(&r.ID, &workID, &releaseID, &r.RelPath, &r.MimeType, &width, &height, &rgb, &r.SHA256, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_cover: %w", err)
		}
		r.WorkID = workID.String
		r.ReleaseID = releaseID.String
		r.Width = intPtrFromNull(width)
		r.Height = intPtrFromNull(height)
		r.DominantRGB = rgb.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- gallery_artist_profiles ---

// UpsertArtistProfile inserts or updates an artist's gallery profile. Existing
// celebrated_*_at timestamps are preserved whenever the incoming value is empty
// so metadata updates never erase recorded celebrations. Discography cache
// columns are also preserved when omitted.
func (s *GalleryStore) UpsertArtistProfile(ctx context.Context, row GalleryArtistProfileRow) (GalleryArtistProfileRow, error) {
	now := s.nowRFC3339()
	row.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_artist_profiles
		    (artist_id, studio_total_override, studio_total_source, musicbrainz_artist_id,
		     studio_discography_json, discography_synced_at,
		     hero_image_rel_path, bio_short, era, birth_year, death_year,
		     celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(artist_id) DO UPDATE SET
		    studio_total_override   = excluded.studio_total_override,
		    studio_total_source     = COALESCE(NULLIF(excluded.studio_total_source, ''), gallery_artist_profiles.studio_total_source),
		    musicbrainz_artist_id   = COALESCE(NULLIF(excluded.musicbrainz_artist_id, ''), gallery_artist_profiles.musicbrainz_artist_id),
		    studio_discography_json = COALESCE(NULLIF(excluded.studio_discography_json, ''), gallery_artist_profiles.studio_discography_json),
		    discography_synced_at   = COALESCE(NULLIF(excluded.discography_synced_at, ''), gallery_artist_profiles.discography_synced_at),
		    hero_image_rel_path     = excluded.hero_image_rel_path,
		    bio_short               = excluded.bio_short,
		    era                     = excluded.era,
		    birth_year              = excluded.birth_year,
		    death_year              = excluded.death_year,
		    celebrated_studio_at    = COALESCE(NULLIF(gallery_artist_profiles.celebrated_studio_at, ''), excluded.celebrated_studio_at),
		    celebrated_vinyl_at     = COALESCE(NULLIF(gallery_artist_profiles.celebrated_vinyl_at, ''), excluded.celebrated_vinyl_at),
		    celebrated_lossless_at  = COALESCE(NULLIF(gallery_artist_profiles.celebrated_lossless_at, ''), excluded.celebrated_lossless_at),
		    updated_at              = excluded.updated_at`,
		row.ArtistID, nullInt(row.StudioTotalOverride), nullString(row.StudioTotalSource),
		nullString(row.MusicBrainzArtistID), nullString(row.StudioDiscographyJSON), nullString(row.DiscographySyncedAt),
		nullString(row.HeroImageRelPath), nullString(row.BioShort), nullString(row.Era),
		nullInt(row.BirthYear), nullInt(row.DeathYear),
		nullString(row.CelebratedStudioAt), nullString(row.CelebratedVinylAt), nullString(row.CelebratedLosslessAt),
		row.UpdatedAt)
	if err != nil {
		return GalleryArtistProfileRow{}, fmt.Errorf("storage: upsert gallery_artist_profile %q: %w", row.ArtistID, err)
	}
	return s.GetArtistProfile(ctx, row.ArtistID)
}

// UpsertArtistManualProfile applies explicit owner edits to an artist profile,
// marking manual studio_total_override writes with studio_total_source='manual'
// (or clearing both columns when ClearStudioTotal is true) while preserving
// classical metadata, celebrations, and discography cache columns.
func (s *GalleryStore) UpsertArtistManualProfile(ctx context.Context, patch GalleryArtistProfileManualPatch) (GalleryArtistProfileRow, error) {
	artistID := strings.TrimSpace(patch.ArtistID)
	if artistID == "" {
		return GalleryArtistProfileRow{}, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	if patch.StudioTotalOverride != nil && *patch.StudioTotalOverride < 0 {
		return GalleryArtistProfileRow{}, fmt.Errorf("%w: studio_total_override must be >= 0", core.ErrInvalidInput)
	}
	setStudio := 0
	var valStudio any
	var valSource any
	if patch.ClearStudioTotal {
		setStudio = 1
		valStudio = nil
		valSource = nil
	} else if patch.StudioTotalOverride != nil {
		setStudio = 1
		valStudio = *patch.StudioTotalOverride
		valSource = "manual"
	}
	setHero, valHero := optionalNullString(patch.HeroImageRelPath)
	setBio, valBio := optionalNullString(patch.BioShort)
	setMBID, valMBID := optionalNullString(patch.MusicBrainzArtistID)

	now := s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_artist_profiles
		    (artist_id, studio_total_override, studio_total_source, hero_image_rel_path, bio_short, musicbrainz_artist_id, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(artist_id) DO UPDATE SET
		    studio_total_override = CASE WHEN ? = 1 THEN excluded.studio_total_override ELSE gallery_artist_profiles.studio_total_override END,
		    studio_total_source   = CASE WHEN ? = 1 THEN excluded.studio_total_source   ELSE gallery_artist_profiles.studio_total_source   END,
		    hero_image_rel_path   = CASE WHEN ? = 1 THEN excluded.hero_image_rel_path   ELSE gallery_artist_profiles.hero_image_rel_path   END,
		    bio_short             = CASE WHEN ? = 1 THEN excluded.bio_short             ELSE gallery_artist_profiles.bio_short             END,
		    musicbrainz_artist_id = CASE WHEN ? = 1 THEN excluded.musicbrainz_artist_id ELSE gallery_artist_profiles.musicbrainz_artist_id END,
		    updated_at            = excluded.updated_at`,
		artistID, valStudio, valSource, valHero, valBio, valMBID, now,
		setStudio, setStudio, setHero, setBio, setMBID)
	if err != nil {
		return GalleryArtistProfileRow{}, fmt.Errorf("storage: upsert manual gallery_artist_profile %q: %w", artistID, err)
	}
	return s.GetArtistProfile(ctx, artistID)
}

// UpsertArtistDiscographyCache writes MusicBrainz studio discography cache data.
// It updates studio_total_override and sets studio_total_source='musicbrainz'
// ONLY when StudioTotal is non-nil and the existing override is NULL or was
// previously written with studio_total_source='musicbrainz'. Manual overrides
// and legacy rows (non-NULL override with NULL source) are never overwritten.
func (s *GalleryStore) UpsertArtistDiscographyCache(ctx context.Context, patch GalleryArtistDiscographyPatch) (GalleryArtistProfileRow, bool, error) {
	artistID := strings.TrimSpace(patch.ArtistID)
	if artistID == "" {
		return GalleryArtistProfileRow{}, false, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	if patch.StudioTotal != nil && *patch.StudioTotal < 0 {
		return GalleryArtistProfileRow{}, false, fmt.Errorf("%w: studio_total must be >= 0", core.ErrInvalidInput)
	}
	syncedAt := strings.TrimSpace(patch.SyncedAt)
	if syncedAt == "" {
		syncedAt = s.nowRFC3339()
	}
	now := s.nowRFC3339()
	var insSource any
	if patch.StudioTotal != nil {
		insSource = "musicbrainz"
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return GalleryArtistProfileRow{}, false, fmt.Errorf("storage: acquire connection for discography cache: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return GalleryArtistProfileRow{}, false, fmt.Errorf("storage: begin discography cache tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (GalleryArtistProfileRow, bool, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return GalleryArtistProfileRow{}, false, errors.Join(cause, fmt.Errorf("storage: rollback discography cache tx: %w", rbErr))
			}
		}
		return GalleryArtistProfileRow{}, false, cause
	}

	var prevOverride sql.NullInt64
	var prevSource sql.NullString
	readErr := conn.QueryRowContext(ctx,
		`SELECT studio_total_override, studio_total_source FROM gallery_artist_profiles WHERE artist_id = ?`,
		artistID).Scan(&prevOverride, &prevSource)
	if readErr != nil && !errors.Is(readErr, sql.ErrNoRows) {
		return rollback(fmt.Errorf("storage: read existing artist profile %q: %w", artistID, readErr))
	}

	canUpdateOverride := patch.StudioTotal != nil && (!prevOverride.Valid || prevSource.String == "musicbrainz")
	updatedOverride := canUpdateOverride && (!prevOverride.Valid || prevOverride.Int64 != int64(*patch.StudioTotal) || prevSource.String != "musicbrainz")

	if _, err := conn.ExecContext(ctx,
		`INSERT INTO gallery_artist_profiles
		    (artist_id, studio_total_override, studio_total_source, musicbrainz_artist_id,
		     studio_discography_json, discography_synced_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(artist_id) DO UPDATE SET
		    studio_total_override   = CASE
		        WHEN excluded.studio_total_override IS NOT NULL
		         AND (gallery_artist_profiles.studio_total_override IS NULL
		              OR gallery_artist_profiles.studio_total_source = 'musicbrainz')
		        THEN excluded.studio_total_override
		        ELSE gallery_artist_profiles.studio_total_override
		    END,
		    studio_total_source     = CASE
		        WHEN excluded.studio_total_override IS NOT NULL
		         AND (gallery_artist_profiles.studio_total_override IS NULL
		              OR gallery_artist_profiles.studio_total_source = 'musicbrainz')
		        THEN 'musicbrainz'
		        ELSE gallery_artist_profiles.studio_total_source
		    END,
		    musicbrainz_artist_id   = COALESCE(NULLIF(excluded.musicbrainz_artist_id, ''), gallery_artist_profiles.musicbrainz_artist_id),
		    studio_discography_json = excluded.studio_discography_json,
		    discography_synced_at   = excluded.discography_synced_at,
		    updated_at              = excluded.updated_at`,
		artistID, nullInt(patch.StudioTotal), insSource, nullString(patch.MusicBrainzArtistID),
		nullString(patch.StudioDiscographyJSON), nullString(syncedAt), now); err != nil {
		return rollback(fmt.Errorf("storage: upsert discography cache %q: %w", artistID, err))
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit discography cache tx: %w", err))
	}
	inTx = false
	row, err := scanArtistProfileRow(conn.QueryRowContext(ctx, artistProfileSelectSQL+` WHERE artist_id = ?`, artistID))
	if err != nil {
		return GalleryArtistProfileRow{}, updatedOverride, fmt.Errorf("storage: reload gallery_artist_profile %q: %w", artistID, err)
	}
	return row, updatedOverride, nil
}

// GetArtistExternalMusicBrainzID returns the active MusicBrainz MBID linked to
// an artist in external_identities (or empty string if absent).
func (s *GalleryStore) GetArtistExternalMusicBrainzID(ctx context.Context, artistID string) (string, error) {
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return "", nil
	}
	var mbid string
	err := s.db.QueryRowContext(ctx,
		`SELECT external_id FROM external_identities
		  WHERE entity_type = 'artist' AND entity_id = ?
		    AND provider = 'musicbrainz' AND status = 'active'
		    AND length(trim(external_id)) > 0
		  ORDER BY created_at ASC, id ASC
		  LIMIT 1`, artistID).Scan(&mbid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("storage: query artist external musicbrainz id %q: %w", artistID, err)
	}
	return strings.TrimSpace(mbid), nil
}

// ListReleaseExternalIDs returns the first active MusicBrainz release MBID and
// Discogs release ID linked to releaseID in external_identities.
func (s *GalleryStore) ListReleaseExternalIDs(ctx context.Context, releaseID string) (mbid string, discogsID int64, err error) {
	releaseID = strings.TrimSpace(releaseID)
	if releaseID == "" {
		return "", 0, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT provider, external_id FROM external_identities
		  WHERE entity_type = 'release' AND entity_id = ?
		    AND status = 'active' AND provider IN ('musicbrainz', 'discogs')
		    AND length(trim(external_id)) > 0
		  ORDER BY created_at ASC, id ASC`, releaseID)
	if err != nil {
		return "", 0, fmt.Errorf("storage: query release external ids %q: %w", releaseID, err)
	}
	defer rows.Close()
	for rows.Next() {
		var provider, extID string
		if serr := rows.Scan(&provider, &extID); serr != nil {
			return "", 0, fmt.Errorf("storage: scan release external id: %w", serr)
		}
		trimmed := strings.TrimSpace(extID)
		switch strings.ToLower(strings.TrimSpace(provider)) {
		case "musicbrainz":
			if mbid == "" {
				mbid = trimmed
			}
		case "discogs":
			if discogsID == 0 {
				var parsed int64
				if _, perr := fmt.Sscanf(trimmed, "%d", &parsed); perr == nil && parsed > 0 {
					discogsID = parsed
				}
			}
		}
	}
	return mbid, discogsID, rows.Err()
}

// ListArtistReleaseMusicBrainzIDs returns active MusicBrainz release MBIDs
// belonging to active releases of artistID (for resolving artist MBID).
func (s *GalleryStore) ListArtistReleaseMusicBrainzIDs(ctx context.Context, artistID string) ([]string, error) {
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return []string{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT ei.external_id
		   FROM external_identities ei
		   JOIN release_artists ra ON ra.release_id = ei.entity_id
		  WHERE ei.entity_type = 'release'
		    AND ei.provider = 'musicbrainz'
		    AND ei.status = 'active'
		    AND length(trim(ei.external_id)) > 0
		    AND ra.artist_id = ?
		    AND EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = ra.release_id AND ci.status = 'active')
		  ORDER BY ei.external_id ASC`, artistID)
	if err != nil {
		return nil, fmt.Errorf("storage: list artist release musicbrainz ids %q: %w", artistID, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: scan artist release mbid: %w", err)
		}
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out, rows.Err()
}

// ListArtistAliases returns all recorded aliases for artistID.
func (s *GalleryStore) ListArtistAliases(ctx context.Context, artistID string) ([]string, error) {
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return []string{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT alias FROM artist_aliases WHERE artist_id = ? ORDER BY alias ASC, id ASC`, artistID)
	if err != nil {
		return nil, fmt.Errorf("storage: list artist aliases %q: %w", artistID, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var alias string
		if err := rows.Scan(&alias); err != nil {
			return nil, fmt.Errorf("storage: scan artist alias: %w", err)
		}
		if trimmed := strings.TrimSpace(alias); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out, rows.Err()
}

// UpsertArtistClassicalProfile updates only classical profile fields while
// preserving Pop Gallery fields (studio_total_override, celebrated_*_at, and
// any column whose patch pointer is nil).
func (s *GalleryStore) UpsertArtistClassicalProfile(ctx context.Context, patch GalleryArtistClassicalPatch) (GalleryArtistProfileRow, error) {
	artistID := strings.TrimSpace(patch.ArtistID)
	if artistID == "" {
		return GalleryArtistProfileRow{}, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	setEra, valEra := optionalNullString(patch.Era)
	setBirth, valBirth := optionalNullInt(patch.BirthYear)
	setDeath, valDeath := optionalNullInt(patch.DeathYear)
	setHero, valHero := optionalNullString(patch.HeroImageRelPath)
	setBio, valBio := optionalNullString(patch.BioShort)

	now := s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_artist_profiles
		    (artist_id, era, birth_year, death_year, hero_image_rel_path, bio_short, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(artist_id) DO UPDATE SET
		    era                 = CASE WHEN ? = 1 THEN excluded.era                 ELSE gallery_artist_profiles.era END,
		    birth_year          = CASE WHEN ? = 1 THEN excluded.birth_year          ELSE gallery_artist_profiles.birth_year END,
		    death_year          = CASE WHEN ? = 1 THEN excluded.death_year          ELSE gallery_artist_profiles.death_year END,
		    hero_image_rel_path = CASE WHEN ? = 1 THEN excluded.hero_image_rel_path ELSE gallery_artist_profiles.hero_image_rel_path END,
		    bio_short           = CASE WHEN ? = 1 THEN excluded.bio_short           ELSE gallery_artist_profiles.bio_short END,
		    updated_at          = excluded.updated_at`,
		artistID, valEra, valBirth, valDeath, valHero, valBio, now,
		setEra, setBirth, setDeath, setHero, setBio)
	if err != nil {
		return GalleryArtistProfileRow{}, fmt.Errorf("storage: upsert classical gallery_artist_profile %q: %w", artistID, err)
	}
	return s.GetArtistProfile(ctx, artistID)
}

const artistProfileSelectSQL = `SELECT artist_id, studio_total_override, studio_total_source, musicbrainz_artist_id,
		        studio_discography_json, discography_synced_at,
		        hero_image_rel_path, bio_short, era, birth_year, death_year,
		        celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at
		   FROM gallery_artist_profiles`

func scanArtistProfileRow(row *sql.Row) (GalleryArtistProfileRow, error) {
	var r GalleryArtistProfileRow
	var override, birthYear, deathYear sql.NullInt64
	var totalSource, mbid, discogJSON, syncedAt sql.NullString
	var hero, bio, era, cStudio, cVinyl, cLossless sql.NullString
	if err := row.Scan(&r.ArtistID, &override, &totalSource, &mbid, &discogJSON, &syncedAt,
		&hero, &bio, &era, &birthYear, &deathYear, &cStudio, &cVinyl, &cLossless, &r.UpdatedAt); err != nil {
		return r, err
	}
	r.StudioTotalOverride = intPtrFromNull(override)
	r.StudioTotalSource = totalSource.String
	r.MusicBrainzArtistID = mbid.String
	r.StudioDiscographyJSON = discogJSON.String
	r.DiscographySyncedAt = syncedAt.String
	r.HeroImageRelPath = hero.String
	r.BioShort = bio.String
	r.Era = era.String
	r.BirthYear = intPtrFromNull(birthYear)
	r.DeathYear = intPtrFromNull(deathYear)
	r.CelebratedStudioAt = cStudio.String
	r.CelebratedVinylAt = cVinyl.String
	r.CelebratedLosslessAt = cLossless.String
	return r, nil
}

func (s *GalleryStore) GetArtistProfile(ctx context.Context, artistID string) (GalleryArtistProfileRow, error) {
	r, err := scanArtistProfileRow(s.db.QueryRowContext(ctx, artistProfileSelectSQL+` WHERE artist_id = ?`, artistID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_artist_profile %q", core.ErrNotFound, artistID)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_artist_profile %q: %w", artistID, err)
	}
	return r, nil
}

func (s *GalleryStore) ListArtistProfiles(ctx context.Context) ([]GalleryArtistProfileRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT artist_id, studio_total_override, studio_total_source, musicbrainz_artist_id,
		        studio_discography_json, discography_synced_at,
		        hero_image_rel_path, bio_short, era, birth_year, death_year,
		        celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at
		   FROM gallery_artist_profiles ORDER BY artist_id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_artist_profiles: %w", err)
	}
	defer rows.Close()
	out := []GalleryArtistProfileRow{}
	for rows.Next() {
		var r GalleryArtistProfileRow
		var override, birthYear, deathYear sql.NullInt64
		var totalSource, mbid, discogJSON, syncedAt sql.NullString
		var hero, bio, era, cStudio, cVinyl, cLossless sql.NullString
		if err := rows.Scan(&r.ArtistID, &override, &totalSource, &mbid, &discogJSON, &syncedAt,
			&hero, &bio, &era, &birthYear, &deathYear, &cStudio, &cVinyl, &cLossless, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_artist_profile: %w", err)
		}
		r.StudioTotalOverride = intPtrFromNull(override)
		r.StudioTotalSource = totalSource.String
		r.MusicBrainzArtistID = mbid.String
		r.StudioDiscographyJSON = discogJSON.String
		r.DiscographySyncedAt = syncedAt.String
		r.HeroImageRelPath = hero.String
		r.BioShort = bio.String
		r.Era = era.String
		r.BirthYear = intPtrFromNull(birthYear)
		r.DeathYear = intPtrFromNull(deathYear)
		r.CelebratedStudioAt = cStudio.String
		r.CelebratedVinylAt = cVinyl.String
		r.CelebratedLosslessAt = cLossless.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordCelebration idempotently records a badge completion timestamp for an
// artist. If the given celebration kind ("studio", "vinyl", or "lossless")
// already has a timestamp, it is never overwritten and newlyRecorded is false.
func (s *GalleryStore) RecordCelebration(ctx context.Context, artistID, kind string) (timestamp string, newlyRecorded bool, err error) {
	var col string
	switch strings.TrimSpace(kind) {
	case "studio":
		col = "celebrated_studio_at"
	case "vinyl":
		col = "celebrated_vinyl_at"
	case "lossless":
		col = "celebrated_lossless_at"
	default:
		return "", false, fmt.Errorf("%w: invalid celebration kind %q", core.ErrInvalidInput, kind)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return "", false, fmt.Errorf("storage: acquire connection for celebration: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return "", false, fmt.Errorf("storage: begin record celebration tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) (string, bool, error) {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return "", false, errors.Join(cause, fmt.Errorf("storage: rollback record celebration tx: %w", rbErr))
			}
		}
		return "", false, cause
	}

	now := s.nowRFC3339()
	if _, err := conn.ExecContext(ctx,
		`INSERT OR IGNORE INTO gallery_artist_profiles (artist_id, updated_at) VALUES (?, ?)`,
		artistID, now); err != nil {
		return rollback(fmt.Errorf("storage: ensure gallery_artist_profile %q: %w", artistID, err))
	}

	var existing sql.NullString
	if err := conn.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM gallery_artist_profiles WHERE artist_id = ?`, col),
		artistID).Scan(&existing); err != nil {
		return rollback(fmt.Errorf("storage: read celebration %s for artist %q: %w", kind, artistID, err))
	}
	if strings.TrimSpace(existing.String) != "" {
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return rollback(fmt.Errorf("storage: commit record celebration tx: %w", err))
		}
		inTx = false
		return existing.String, false, nil
	}

	if _, err := conn.ExecContext(ctx,
		fmt.Sprintf(`UPDATE gallery_artist_profiles SET %s = ?, updated_at = ? WHERE artist_id = ?`, col),
		now, now, artistID); err != nil {
		return rollback(fmt.Errorf("storage: update celebration %s for artist %q: %w", kind, artistID, err))
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit record celebration tx: %w", err))
	}
	inTx = false
	return now, true, nil
}

// --- gallery_wishlist ---

func (s *GalleryStore) CreateWishlistItem(ctx context.Context, row GalleryWishlistRow) (GalleryWishlistRow, error) {
	if row.ReleaseType == "" {
		row.ReleaseType = "studio"
	}
	row.CreatedAt = s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_wishlist
		    (id, artist_id, work_title, release_year, release_type, external_mbid, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		row.ID, nullString(row.ArtistID), row.WorkTitle, nullInt(row.ReleaseYear),
		row.ReleaseType, nullString(row.ExternalMBID), nullString(row.Note), row.CreatedAt)
	if err != nil {
		return GalleryWishlistRow{}, fmt.Errorf("storage: create gallery_wishlist %q: %w", row.ID, err)
	}
	return row, nil
}

// UpsertWishlistItem inserts or updates a wishlist entry by id while preserving
// its original created_at timestamp on update.
func (s *GalleryStore) UpsertWishlistItem(ctx context.Context, row GalleryWishlistRow) (GalleryWishlistRow, error) {
	if row.ReleaseType == "" {
		row.ReleaseType = "studio"
	}
	row.CreatedAt = s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_wishlist
		    (id, artist_id, work_title, release_year, release_type, external_mbid, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		    artist_id     = excluded.artist_id,
		    work_title    = excluded.work_title,
		    release_year  = excluded.release_year,
		    release_type  = excluded.release_type,
		    external_mbid = excluded.external_mbid,
		    note          = excluded.note`,
		row.ID, nullString(row.ArtistID), row.WorkTitle, nullInt(row.ReleaseYear),
		row.ReleaseType, nullString(row.ExternalMBID), nullString(row.Note), row.CreatedAt)
	if err != nil {
		return GalleryWishlistRow{}, fmt.Errorf("storage: upsert gallery_wishlist %q: %w", row.ID, err)
	}
	return s.GetWishlistItem(ctx, row.ID)
}

func (s *GalleryStore) GetWishlistItem(ctx context.Context, id string) (GalleryWishlistRow, error) {
	var r GalleryWishlistRow
	var artistID, mbid, note sql.NullString
	var releaseYear sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, artist_id, work_title, release_year, release_type, external_mbid, note, created_at
		   FROM gallery_wishlist WHERE id = ?`, id).
		Scan(&r.ID, &artistID, &r.WorkTitle, &releaseYear, &r.ReleaseType, &mbid, &note, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_wishlist %q", core.ErrNotFound, id)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_wishlist %q: %w", id, err)
	}
	r.ArtistID = artistID.String
	r.ReleaseYear = intPtrFromNull(releaseYear)
	r.ExternalMBID = mbid.String
	r.Note = note.String
	return r, nil
}

func (s *GalleryStore) ListWishlistByArtist(ctx context.Context, artistID string) ([]GalleryWishlistRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, artist_id, work_title, release_year, release_type, external_mbid, note, created_at
		   FROM gallery_wishlist
		  WHERE artist_id = ?
		  ORDER BY COALESCE(release_year, 9999), work_title, id`, artistID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_wishlist by artist %q: %w", artistID, err)
	}
	defer rows.Close()
	return scanGalleryWishlist(rows)
}

func (s *GalleryStore) ListAllWishlist(ctx context.Context) ([]GalleryWishlistRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, artist_id, work_title, release_year, release_type, external_mbid, note, created_at
		   FROM gallery_wishlist
		  ORDER BY COALESCE(release_year, 9999), work_title, id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list all gallery_wishlist: %w", err)
	}
	defer rows.Close()
	return scanGalleryWishlist(rows)
}

func scanGalleryWishlist(rows *sql.Rows) ([]GalleryWishlistRow, error) {
	out := []GalleryWishlistRow{}
	for rows.Next() {
		var r GalleryWishlistRow
		var artistID, mbid, note sql.NullString
		var releaseYear sql.NullInt64
		if err := rows.Scan(&r.ID, &artistID, &r.WorkTitle, &releaseYear, &r.ReleaseType, &mbid, &note, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_wishlist: %w", err)
		}
		r.ArtistID = artistID.String
		r.ReleaseYear = intPtrFromNull(releaseYear)
		r.ExternalMBID = mbid.String
		r.Note = note.String
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *GalleryStore) DeleteWishlistItem(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM gallery_wishlist WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("storage: delete gallery_wishlist %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: gallery_wishlist %q", core.ErrNotFound, id)
	}
	return nil
}

// --- gallery_activity ---

// TouchWorkView records a view of workID, atomically inserting view_count=1 or
// incrementing view_count and updating last_viewed_at on gallery_activity only.
// It uses SQLite RETURNING so the caller receives the exact row written by this
// statement even under concurrent writers, and gallery_works.updated_at is
// intentionally untouched.
func (s *GalleryStore) TouchWorkView(ctx context.Context, workID string) (GalleryActivityRow, error) {
	now := s.nowRFC3339()
	var r GalleryActivityRow
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at)
		 VALUES (?, ?, 1, ?)
		 ON CONFLICT(work_id) DO UPDATE SET
		    last_viewed_at = excluded.last_viewed_at,
		    view_count     = gallery_activity.view_count + 1,
		    updated_at     = excluded.updated_at
		 RETURNING work_id, last_viewed_at, view_count, updated_at`,
		workID, now, now).
		Scan(&r.WorkID, &r.LastViewedAt, &r.ViewCount, &r.UpdatedAt)
	if err != nil {
		return GalleryActivityRow{}, fmt.Errorf("storage: touch gallery_activity %q: %w", workID, err)
	}
	return r, nil
}

func (s *GalleryStore) GetWorkActivity(ctx context.Context, workID string) (GalleryActivityRow, error) {
	var r GalleryActivityRow
	err := s.db.QueryRowContext(ctx,
		`SELECT work_id, last_viewed_at, view_count, updated_at
		   FROM gallery_activity WHERE work_id = ?`, workID).
		Scan(&r.WorkID, &r.LastViewedAt, &r.ViewCount, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_activity %q", core.ErrNotFound, workID)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_activity %q: %w", workID, err)
	}
	return r, nil
}

func (s *GalleryStore) ListWorkActivities(ctx context.Context) ([]GalleryActivityRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT work_id, last_viewed_at, view_count, updated_at
		   FROM gallery_activity ORDER BY last_viewed_at DESC, work_id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_activity: %w", err)
	}
	defer rows.Close()
	out := []GalleryActivityRow{}
	for rows.Next() {
		var r GalleryActivityRow
		if err := rows.Scan(&r.WorkID, &r.LastViewedAt, &r.ViewCount, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_activity: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- gallery_track_lyrics ---

// UpsertTrackLyrics inserts or updates lyrics keyed by (release_id, disc_number, track_number).
// Blank plain_text/synced_lrc pairs are rejected by the table's CHECK constraint.
// Source precedence is strictly enforced: manual > local_file > embedded_tag > lrclib.
// A lower-precedence source never overwrites or downgrades a higher-precedence row.
func (s *GalleryStore) UpsertTrackLyrics(ctx context.Context, row GalleryTrackLyricsRow) (GalleryTrackLyricsRow, error) {
	now := s.nowRFC3339()
	row.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_track_lyrics
		    (id, release_id, disc_number, track_number, track_title, plain_text, synced_lrc, source, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(release_id, disc_number, track_number) DO UPDATE SET
		    track_title = excluded.track_title,
		    plain_text  = excluded.plain_text,
		    synced_lrc  = excluded.synced_lrc,
		    source      = excluded.source,
		    updated_at  = excluded.updated_at
		 WHERE (CASE excluded.source
		          WHEN 'manual'       THEN 4
		          WHEN 'local_file'   THEN 3
		          WHEN 'embedded_tag' THEN 2
		          WHEN 'lrclib'       THEN 1
		          ELSE 0
		        END) >= (CASE gallery_track_lyrics.source
		          WHEN 'manual'       THEN 4
		          WHEN 'local_file'   THEN 3
		          WHEN 'embedded_tag' THEN 2
		          WHEN 'lrclib'       THEN 1
		          ELSE 0
		        END)`,
		row.ID, row.ReleaseID, row.DiscNumber, row.TrackNumber,
		nullString(row.TrackTitle), nullString(row.PlainText), nullString(row.SyncedLRC),
		row.Source, row.UpdatedAt)
	if err != nil {
		return GalleryTrackLyricsRow{}, fmt.Errorf("storage: upsert gallery_track_lyrics (%s d%d t%d): %w",
			row.ReleaseID, row.DiscNumber, row.TrackNumber, err)
	}
	return s.GetTrackLyrics(ctx, row.ReleaseID, row.DiscNumber, row.TrackNumber)
}

// ClearCachedTrackLyrics deletes only non-manual cached lyrics rows
// (source <> 'manual'), preserving manual lyrics intact. When releaseID is
// empty, cached lyrics across all releases are cleared.
func (s *GalleryStore) ClearCachedTrackLyrics(ctx context.Context, releaseID string) (int64, error) {
	releaseID = strings.TrimSpace(releaseID)
	var (
		res sql.Result
		err error
	)
	if releaseID != "" {
		res, err = s.db.ExecContext(ctx,
			`DELETE FROM gallery_track_lyrics WHERE release_id = ? AND source <> 'manual'`,
			releaseID)
	} else {
		res, err = s.db.ExecContext(ctx,
			`DELETE FROM gallery_track_lyrics WHERE source <> 'manual'`)
	}
	if err != nil {
		return 0, fmt.Errorf("storage: clear cached gallery_track_lyrics: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *GalleryStore) GetTrackLyrics(ctx context.Context, releaseID string, discNumber, trackNumber int) (GalleryTrackLyricsRow, error) {
	var r GalleryTrackLyricsRow
	var title, plain, synced sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, release_id, disc_number, track_number, track_title, plain_text, synced_lrc, source, updated_at
		   FROM gallery_track_lyrics
		  WHERE release_id = ? AND disc_number = ? AND track_number = ?`,
		releaseID, discNumber, trackNumber).
		Scan(&r.ID, &r.ReleaseID, &r.DiscNumber, &r.TrackNumber, &title, &plain, &synced, &r.Source, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_track_lyrics (%s d%d t%d)", core.ErrNotFound, releaseID, discNumber, trackNumber)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_track_lyrics (%s d%d t%d): %w", releaseID, discNumber, trackNumber, err)
	}
	r.TrackTitle = title.String
	r.PlainText = plain.String
	r.SyncedLRC = synced.String
	return r, nil
}

// ListReleaseLyricTracks returns the sorted (disc_number, track_number) keys
// that have non-empty lyrics stored for releaseID.
func (s *GalleryStore) ListReleaseLyricTracks(ctx context.Context, releaseID string) ([]GalleryLyricTrackKey, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT disc_number, track_number
		   FROM gallery_track_lyrics
		  WHERE release_id = ?
		    AND (length(trim(coalesce(plain_text, ''), ' ' || char(9) || char(10) || char(13))) > 0 OR length(trim(coalesce(synced_lrc, ''), ' ' || char(9) || char(10) || char(13))) > 0)
		  ORDER BY disc_number, track_number`, releaseID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_track_lyrics keys for release %q: %w", releaseID, err)
	}
	defer rows.Close()
	out := []GalleryLyricTrackKey{}
	for rows.Next() {
		var k GalleryLyricTrackKey
		if err := rows.Scan(&k.DiscNumber, &k.TrackNumber); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_track_lyrics key: %w", err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *GalleryStore) DeleteTrackLyrics(ctx context.Context, releaseID string, discNumber, trackNumber int) error {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM gallery_track_lyrics WHERE release_id = ? AND disc_number = ? AND track_number = ?`,
		releaseID, discNumber, trackNumber)
	if err != nil {
		return fmt.Errorf("storage: delete gallery_track_lyrics (%s d%d t%d): %w", releaseID, discNumber, trackNumber, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: gallery_track_lyrics (%s d%d t%d)", core.ErrNotFound, releaseID, discNumber, trackNumber)
	}
	return nil
}

// --- gallery_track_lyric_translations ---

// UpsertTrackLyricTranslation inserts or updates a lyric translation keyed by
// (release_id, disc_number, track_number, target_lang). Existing rows with
// provider='manual' are never overwritten unless excluded.provider='manual'.
func (s *GalleryStore) UpsertTrackLyricTranslation(ctx context.Context, row GalleryTrackLyricTranslationRow) (GalleryTrackLyricTranslationRow, error) {
	now := s.nowRFC3339()
	row.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_track_lyric_translations
		    (id, release_id, disc_number, track_number, target_lang, source_lang, plain_text, synced_lrc, provider, model, source_hash, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(release_id, disc_number, track_number, target_lang) DO UPDATE SET
		    source_lang = excluded.source_lang,
		    plain_text  = excluded.plain_text,
		    synced_lrc  = excluded.synced_lrc,
		    provider    = excluded.provider,
		    model       = excluded.model,
		    source_hash = excluded.source_hash,
		    updated_at  = excluded.updated_at
		 WHERE gallery_track_lyric_translations.provider <> 'manual'
		    OR excluded.provider = 'manual'`,
		row.ID, row.ReleaseID, row.DiscNumber, row.TrackNumber,
		row.TargetLang, nullString(row.SourceLang), nullString(row.PlainText), nullString(row.SyncedLRC),
		row.Provider, nullString(row.Model), row.SourceHash, row.UpdatedAt)
	if err != nil {
		return GalleryTrackLyricTranslationRow{}, fmt.Errorf("storage: upsert gallery_track_lyric_translations (%s d%d t%d %s): %w",
			row.ReleaseID, row.DiscNumber, row.TrackNumber, row.TargetLang, err)
	}
	return s.GetTrackLyricTranslation(ctx, row.ReleaseID, row.DiscNumber, row.TrackNumber, row.TargetLang)
}

func (s *GalleryStore) GetTrackLyricTranslation(ctx context.Context, releaseID string, discNumber, trackNumber int, targetLang string) (GalleryTrackLyricTranslationRow, error) {
	var r GalleryTrackLyricTranslationRow
	var sourceLang, plain, synced, model sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, release_id, disc_number, track_number, target_lang, source_lang, plain_text, synced_lrc, provider, model, source_hash, updated_at
		   FROM gallery_track_lyric_translations
		  WHERE release_id = ? AND disc_number = ? AND track_number = ? AND target_lang = ?`,
		releaseID, discNumber, trackNumber, targetLang).
		Scan(&r.ID, &r.ReleaseID, &r.DiscNumber, &r.TrackNumber, &r.TargetLang, &sourceLang, &plain, &synced, &r.Provider, &model, &r.SourceHash, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_track_lyric_translations (%s d%d t%d %s)", core.ErrNotFound, releaseID, discNumber, trackNumber, targetLang)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_track_lyric_translations (%s d%d t%d %s): %w", releaseID, discNumber, trackNumber, targetLang, err)
	}
	r.SourceLang = sourceLang.String
	r.PlainText = plain.String
	r.SyncedLRC = synced.String
	r.Model = model.String
	return r, nil
}

// ListTrackLyricTranslations returns stored translations for releaseID,
// optionally filtered by targetLang, ordered deterministically.
func (s *GalleryStore) ListTrackLyricTranslations(ctx context.Context, releaseID, targetLang string) ([]GalleryTrackLyricTranslationRow, error) {
	releaseID = strings.TrimSpace(releaseID)
	targetLang = strings.TrimSpace(targetLang)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, release_id, disc_number, track_number, target_lang, source_lang, plain_text, synced_lrc, provider, model, source_hash, updated_at
		   FROM gallery_track_lyric_translations
		  WHERE release_id = ?
		    AND (? = '' OR target_lang = ?)
		  ORDER BY disc_number, track_number, target_lang`,
		releaseID, targetLang, targetLang)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_track_lyric_translations for release %q: %w", releaseID, err)
	}
	defer rows.Close()
	out := []GalleryTrackLyricTranslationRow{}
	for rows.Next() {
		var r GalleryTrackLyricTranslationRow
		var sourceLang, plain, synced, model sql.NullString
		if err := rows.Scan(&r.ID, &r.ReleaseID, &r.DiscNumber, &r.TrackNumber, &r.TargetLang, &sourceLang, &plain, &synced, &r.Provider, &model, &r.SourceHash, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_track_lyric_translations: %w", err)
		}
		r.SourceLang = sourceLang.String
		r.PlainText = plain.String
		r.SyncedLRC = synced.String
		r.Model = model.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListTrackLyricTranslationsForTrack returns stored translations for a single
// track, optionally filtered case-insensitively by targetLang. Always returns
// a non-nil slice.
func (s *GalleryStore) ListTrackLyricTranslationsForTrack(ctx context.Context, releaseID string, discNumber, trackNumber int, targetLang string) ([]GalleryTrackLyricTranslationRow, error) {
	releaseID = strings.TrimSpace(releaseID)
	targetLang = strings.TrimSpace(targetLang)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, release_id, disc_number, track_number, target_lang, source_lang, plain_text, synced_lrc, provider, model, source_hash, updated_at
		   FROM gallery_track_lyric_translations
		  WHERE release_id = ?
		    AND disc_number = ?
		    AND track_number = ?
		    AND (? = '' OR LOWER(target_lang) = LOWER(?))
		  ORDER BY target_lang ASC, id ASC`,
		releaseID, discNumber, trackNumber, targetLang, targetLang)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_track_lyric_translations for (%s d%d t%d): %w", releaseID, discNumber, trackNumber, err)
	}
	defer rows.Close()
	out := []GalleryTrackLyricTranslationRow{}
	for rows.Next() {
		var r GalleryTrackLyricTranslationRow
		var sourceLang, plain, synced, model sql.NullString
		if err := rows.Scan(&r.ID, &r.ReleaseID, &r.DiscNumber, &r.TrackNumber, &r.TargetLang, &sourceLang, &plain, &synced, &r.Provider, &model, &r.SourceHash, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_track_lyric_translations: %w", err)
		}
		r.SourceLang = sourceLang.String
		r.PlainText = plain.String
		r.SyncedLRC = synced.String
		r.Model = model.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClearCachedTrackLyricTranslations deletes only non-manual cached translation
// rows (provider <> 'manual'), preserving manual translations intact.
func (s *GalleryStore) ClearCachedTrackLyricTranslations(ctx context.Context, releaseID string) (int64, error) {
	releaseID = strings.TrimSpace(releaseID)
	var (
		res sql.Result
		err error
	)
	if releaseID != "" {
		res, err = s.db.ExecContext(ctx,
			`DELETE FROM gallery_track_lyric_translations WHERE release_id = ? AND provider <> 'manual'`,
			releaseID)
	} else {
		res, err = s.db.ExecContext(ctx,
			`DELETE FROM gallery_track_lyric_translations WHERE provider <> 'manual'`)
	}
	if err != nil {
		return 0, fmt.Errorf("storage: clear cached gallery_track_lyric_translations: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
