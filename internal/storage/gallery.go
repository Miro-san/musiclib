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

// GalleryWorkRow mirrors one row of gallery_works.
type GalleryWorkRow struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	PrimaryArtistID    string `json:"primary_artist_id,omitempty"`
	Repertoire         string `json:"repertoire"`
	ReleaseType        string `json:"release_type"`
	FirstReleaseYear   *int   `json:"first_release_year,omitempty"`
	FirstReleaseDate   string `json:"first_release_date,omitempty"`
	VinylAvailable     bool   `json:"vinyl_available"`
	StudioCatalogOrder *int   `json:"studio_catalog_order,omitempty"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

// GalleryWorkReleaseRow mirrors one row of gallery_work_releases.
type GalleryWorkReleaseRow struct {
	ReleaseID     string `json:"release_id"`
	WorkID        string `json:"work_id"`
	TracklistJSON string `json:"tracklist_json,omitempty"`
	CreditsJSON   string `json:"credits_json,omitempty"`
	LinerNotes    string `json:"liner_notes,omitempty"`
	ArchiveSource string `json:"archive_source,omitempty"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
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
	ArtistID             string `json:"artist_id"`
	StudioTotalOverride  *int   `json:"studio_total_override,omitempty"`
	HeroImageRelPath     string `json:"hero_image_rel_path,omitempty"`
	BioShort             string `json:"bio_short,omitempty"`
	CelebratedStudioAt   string `json:"celebrated_studio_at,omitempty"`
	CelebratedVinylAt    string `json:"celebrated_vinyl_at,omitempty"`
	CelebratedLosslessAt string `json:"celebrated_lossless_at,omitempty"`
	UpdatedAt            string `json:"updated_at"`
}

// GalleryWishlistRow mirrors one row of gallery_wishlist.
type GalleryWishlistRow struct {
	ID           string `json:"id"`
	ArtistID     string `json:"artist_id"`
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

// GalleryStore provides read/write access to the Pop Gallery branch tables
// (gallery_*). It never writes to core ledger tables.
type GalleryStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewGalleryStore wraps an open migrated *sql.DB (schema >= v5).
func NewGalleryStore(db *sql.DB) *GalleryStore {
	return &GalleryStore{db: db, now: time.Now}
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

// --- gallery_works ---

func (s *GalleryStore) UpsertWork(ctx context.Context, row GalleryWorkRow) (GalleryWorkRow, error) {
	now := s.nowRFC3339()
	if row.Repertoire == "" {
		row.Repertoire = "pop"
	}
	if row.ReleaseType == "" {
		row.ReleaseType = "studio"
	}
	row.CreatedAt = now
	row.UpdatedAt = now

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_works
		    (id, title, primary_artist_id, repertoire, release_type, first_release_year, first_release_date, vinyl_available, studio_catalog_order, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		    title                = excluded.title,
		    primary_artist_id    = excluded.primary_artist_id,
		    repertoire           = excluded.repertoire,
		    release_type         = excluded.release_type,
		    first_release_year   = excluded.first_release_year,
		    first_release_date   = excluded.first_release_date,
		    vinyl_available      = excluded.vinyl_available,
		    studio_catalog_order = excluded.studio_catalog_order,
		    updated_at           = excluded.updated_at`,
		row.ID, row.Title, nullString(row.PrimaryArtistID), row.Repertoire, row.ReleaseType,
		nullInt(row.FirstReleaseYear), nullString(row.FirstReleaseDate),
		boolToInt(row.VinylAvailable), nullInt(row.StudioCatalogOrder),
		row.CreatedAt, row.UpdatedAt)
	if err != nil {
		return GalleryWorkRow{}, fmt.Errorf("storage: upsert gallery_work %q: %w", row.ID, err)
	}
	return s.GetWork(ctx, row.ID)
}

func (s *GalleryStore) GetWork(ctx context.Context, id string) (GalleryWorkRow, error) {
	var r GalleryWorkRow
	var artistID, releaseDate sql.NullString
	var releaseYear, catalogOrder sql.NullInt64
	var vinylAvail int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, primary_artist_id, repertoire, release_type, first_release_year, first_release_date, vinyl_available, studio_catalog_order, created_at, updated_at
		   FROM gallery_works WHERE id = ?`, id).
		Scan(&r.ID, &r.Title, &artistID, &r.Repertoire, &r.ReleaseType,
			&releaseYear, &releaseDate, &vinylAvail, &catalogOrder,
			&r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_work %q", core.ErrNotFound, id)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_work %q: %w", id, err)
	}
	r.PrimaryArtistID = artistID.String
	r.FirstReleaseYear = intPtrFromNull(releaseYear)
	r.FirstReleaseDate = releaseDate.String
	r.VinylAvailable = vinylAvail != 0
	r.StudioCatalogOrder = intPtrFromNull(catalogOrder)
	return r, nil
}

func (s *GalleryStore) ListWorks(ctx context.Context) ([]GalleryWorkRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title, primary_artist_id, repertoire, release_type, first_release_year, first_release_date, vinyl_available, studio_catalog_order, created_at, updated_at
		   FROM gallery_works
		  ORDER BY COALESCE(first_release_year, 9999), COALESCE(studio_catalog_order, 9999), title, id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_works: %w", err)
	}
	defer rows.Close()
	return scanGalleryWorks(rows)
}

func (s *GalleryStore) ListWorksByArtist(ctx context.Context, artistID string) ([]GalleryWorkRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title, primary_artist_id, repertoire, release_type, first_release_year, first_release_date, vinyl_available, studio_catalog_order, created_at, updated_at
		   FROM gallery_works
		  WHERE primary_artist_id = ?
		  ORDER BY COALESCE(studio_catalog_order, 9999), COALESCE(first_release_year, 9999), title, id`, artistID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_works by artist %q: %w", artistID, err)
	}
	defer rows.Close()
	return scanGalleryWorks(rows)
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

func scanGalleryWorks(rows *sql.Rows) ([]GalleryWorkRow, error) {
	out := []GalleryWorkRow{}
	for rows.Next() {
		var r GalleryWorkRow
		var artistID, releaseDate sql.NullString
		var releaseYear, catalogOrder sql.NullInt64
		var vinylAvail int
		if err := rows.Scan(&r.ID, &r.Title, &artistID, &r.Repertoire, &r.ReleaseType,
			&releaseYear, &releaseDate, &vinylAvail, &catalogOrder,
			&r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_work: %w", err)
		}
		r.PrimaryArtistID = artistID.String
		r.FirstReleaseYear = intPtrFromNull(releaseYear)
		r.FirstReleaseDate = releaseDate.String
		r.VinylAvailable = vinylAvail != 0
		r.StudioCatalogOrder = intPtrFromNull(catalogOrder)
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- gallery_work_releases ---

func (s *GalleryStore) UpsertWorkRelease(ctx context.Context, row GalleryWorkReleaseRow) (GalleryWorkReleaseRow, error) {
	now := s.nowRFC3339()
	row.CreatedAt = now
	row.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_work_releases
		    (release_id, work_id, tracklist_json, credits_json, liner_notes, archive_source, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(release_id) DO UPDATE SET
		    work_id        = excluded.work_id,
		    tracklist_json = excluded.tracklist_json,
		    credits_json   = excluded.credits_json,
		    liner_notes    = excluded.liner_notes,
		    archive_source = excluded.archive_source,
		    updated_at     = excluded.updated_at`,
		row.ReleaseID, row.WorkID,
		nullString(row.TracklistJSON), nullString(row.CreditsJSON),
		nullString(row.LinerNotes), nullString(row.ArchiveSource),
		row.CreatedAt, row.UpdatedAt)
	if err != nil {
		return GalleryWorkReleaseRow{}, fmt.Errorf("storage: upsert gallery_work_release %q: %w", row.ReleaseID, err)
	}
	return s.GetWorkRelease(ctx, row.ReleaseID)
}

func (s *GalleryStore) GetWorkRelease(ctx context.Context, releaseID string) (GalleryWorkReleaseRow, error) {
	var r GalleryWorkReleaseRow
	var tracklist, credits, notes, source sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT release_id, work_id, tracklist_json, credits_json, liner_notes, archive_source, created_at, updated_at
		   FROM gallery_work_releases WHERE release_id = ?`, releaseID).
		Scan(&r.ReleaseID, &r.WorkID, &tracklist, &credits, &notes, &source, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_work_release %q", core.ErrNotFound, releaseID)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_work_release %q: %w", releaseID, err)
	}
	r.TracklistJSON = tracklist.String
	r.CreditsJSON = credits.String
	r.LinerNotes = notes.String
	r.ArchiveSource = source.String
	return r, nil
}

func (s *GalleryStore) ListWorkReleasesByWork(ctx context.Context, workID string) ([]GalleryWorkReleaseRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT release_id, work_id, tracklist_json, credits_json, liner_notes, archive_source, created_at, updated_at
		   FROM gallery_work_releases
		  WHERE work_id = ?
		  ORDER BY created_at, release_id`, workID)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_work_releases for work %q: %w", workID, err)
	}
	defer rows.Close()
	out := []GalleryWorkReleaseRow{}
	for rows.Next() {
		var r GalleryWorkReleaseRow
		var tracklist, credits, notes, source sql.NullString
		if err := rows.Scan(&r.ReleaseID, &r.WorkID, &tracklist, &credits, &notes, &source, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_work_release: %w", err)
		}
		r.TracklistJSON = tracklist.String
		r.CreditsJSON = credits.String
		r.LinerNotes = notes.String
		r.ArchiveSource = source.String
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *GalleryStore) DeleteWorkRelease(ctx context.Context, releaseID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM gallery_work_releases WHERE release_id = ?`, releaseID)
	if err != nil {
		return fmt.Errorf("storage: delete gallery_work_release %q: %w", releaseID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: gallery_work_release %q", core.ErrNotFound, releaseID)
	}
	return nil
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
// so metadata updates never erase recorded celebrations.
func (s *GalleryStore) UpsertArtistProfile(ctx context.Context, row GalleryArtistProfileRow) (GalleryArtistProfileRow, error) {
	now := s.nowRFC3339()
	row.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_artist_profiles
		    (artist_id, studio_total_override, hero_image_rel_path, bio_short, celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(artist_id) DO UPDATE SET
		    studio_total_override  = excluded.studio_total_override,
		    hero_image_rel_path    = excluded.hero_image_rel_path,
		    bio_short              = excluded.bio_short,
		    celebrated_studio_at   = COALESCE(NULLIF(gallery_artist_profiles.celebrated_studio_at, ''), excluded.celebrated_studio_at),
		    celebrated_vinyl_at    = COALESCE(NULLIF(gallery_artist_profiles.celebrated_vinyl_at, ''), excluded.celebrated_vinyl_at),
		    celebrated_lossless_at = COALESCE(NULLIF(gallery_artist_profiles.celebrated_lossless_at, ''), excluded.celebrated_lossless_at),
		    updated_at             = excluded.updated_at`,
		row.ArtistID, nullInt(row.StudioTotalOverride), nullString(row.HeroImageRelPath),
		nullString(row.BioShort),
		nullString(row.CelebratedStudioAt), nullString(row.CelebratedVinylAt), nullString(row.CelebratedLosslessAt),
		row.UpdatedAt)
	if err != nil {
		return GalleryArtistProfileRow{}, fmt.Errorf("storage: upsert gallery_artist_profile %q: %w", row.ArtistID, err)
	}
	return s.GetArtistProfile(ctx, row.ArtistID)
}

func (s *GalleryStore) GetArtistProfile(ctx context.Context, artistID string) (GalleryArtistProfileRow, error) {
	var r GalleryArtistProfileRow
	var override sql.NullInt64
	var hero, bio, cStudio, cVinyl, cLossless sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT artist_id, studio_total_override, hero_image_rel_path, bio_short, celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at
		   FROM gallery_artist_profiles WHERE artist_id = ?`, artistID).
		Scan(&r.ArtistID, &override, &hero, &bio, &cStudio, &cVinyl, &cLossless, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: gallery_artist_profile %q", core.ErrNotFound, artistID)
	}
	if err != nil {
		return r, fmt.Errorf("storage: get gallery_artist_profile %q: %w", artistID, err)
	}
	r.StudioTotalOverride = intPtrFromNull(override)
	r.HeroImageRelPath = hero.String
	r.BioShort = bio.String
	r.CelebratedStudioAt = cStudio.String
	r.CelebratedVinylAt = cVinyl.String
	r.CelebratedLosslessAt = cLossless.String
	return r, nil
}

func (s *GalleryStore) ListArtistProfiles(ctx context.Context) ([]GalleryArtistProfileRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT artist_id, studio_total_override, hero_image_rel_path, bio_short, celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at
		   FROM gallery_artist_profiles ORDER BY artist_id`)
	if err != nil {
		return nil, fmt.Errorf("storage: list gallery_artist_profiles: %w", err)
	}
	defer rows.Close()
	out := []GalleryArtistProfileRow{}
	for rows.Next() {
		var r GalleryArtistProfileRow
		var override sql.NullInt64
		var hero, bio, cStudio, cVinyl, cLossless sql.NullString
		if err := rows.Scan(&r.ArtistID, &override, &hero, &bio, &cStudio, &cVinyl, &cLossless, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_artist_profile: %w", err)
		}
		r.StudioTotalOverride = intPtrFromNull(override)
		r.HeroImageRelPath = hero.String
		r.BioShort = bio.String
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf("storage: begin record celebration tx: %w", err)
	}
	defer tx.Rollback()

	now := s.nowRFC3339()
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO gallery_artist_profiles (artist_id, updated_at) VALUES (?, ?)`,
		artistID, now); err != nil {
		return "", false, fmt.Errorf("storage: ensure gallery_artist_profile %q: %w", artistID, err)
	}

	var existing sql.NullString
	if err := tx.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM gallery_artist_profiles WHERE artist_id = ?`, col),
		artistID).Scan(&existing); err != nil {
		return "", false, fmt.Errorf("storage: read celebration %s for artist %q: %w", kind, artistID, err)
	}
	if strings.TrimSpace(existing.String) != "" {
		if err := tx.Commit(); err != nil {
			return "", false, fmt.Errorf("storage: commit record celebration tx: %w", err)
		}
		return existing.String, false, nil
	}

	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(`UPDATE gallery_artist_profiles SET %s = ?, updated_at = ? WHERE artist_id = ?`, col),
		now, now, artistID); err != nil {
		return "", false, fmt.Errorf("storage: update celebration %s for artist %q: %w", kind, artistID, err)
	}
	if err := tx.Commit(); err != nil {
		return "", false, fmt.Errorf("storage: commit record celebration tx: %w", err)
	}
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
		row.ID, row.ArtistID, row.WorkTitle, nullInt(row.ReleaseYear),
		row.ReleaseType, nullString(row.ExternalMBID), nullString(row.Note), row.CreatedAt)
	if err != nil {
		return GalleryWishlistRow{}, fmt.Errorf("storage: create gallery_wishlist %q: %w", row.ID, err)
	}
	return row, nil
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
	out := []GalleryWishlistRow{}
	for rows.Next() {
		var r GalleryWishlistRow
		var releaseYear sql.NullInt64
		var mbid, note sql.NullString
		if err := rows.Scan(&r.ID, &r.ArtistID, &r.WorkTitle, &releaseYear, &r.ReleaseType, &mbid, &note, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_wishlist: %w", err)
		}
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
// incrementing view_count and updating last_viewed_at.
func (s *GalleryStore) TouchWorkView(ctx context.Context, workID string) (GalleryActivityRow, error) {
	now := s.nowRFC3339()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at)
		 VALUES (?, ?, 1, ?)
		 ON CONFLICT(work_id) DO UPDATE SET
		    last_viewed_at = excluded.last_viewed_at,
		    view_count     = gallery_activity.view_count + 1,
		    updated_at     = excluded.updated_at`,
		workID, now, now)
	if err != nil {
		return GalleryActivityRow{}, fmt.Errorf("storage: touch gallery_activity %q: %w", workID, err)
	}
	return s.GetWorkActivity(ctx, workID)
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
		    updated_at  = excluded.updated_at`,
		row.ID, row.ReleaseID, row.DiscNumber, row.TrackNumber,
		nullString(row.TrackTitle), nullString(row.PlainText), nullString(row.SyncedLRC),
		row.Source, row.UpdatedAt)
	if err != nil {
		return GalleryTrackLyricsRow{}, fmt.Errorf("storage: upsert gallery_track_lyrics (%s d%d t%d): %w",
			row.ReleaseID, row.DiscNumber, row.TrackNumber, err)
	}
	return s.GetTrackLyrics(ctx, row.ReleaseID, row.DiscNumber, row.TrackNumber)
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
