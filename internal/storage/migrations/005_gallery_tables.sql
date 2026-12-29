-- 005_gallery_tables.sql
-- Branch: Gallery (Pop & Classical, 3-layer model: Work -> Recording -> Release).
-- All tables carry the gallery_ prefix. Core tables are NOT modified and never
-- reference branch tables (CORE.md §5).
--
-- Table responsibility boundaries (backup & cache hygiene):
--   1. asset_* tables: authoritative raw local digital file asset and
--      verification facts (defined in 004_asset_tables.sql).
--   2. gallery_* catalog & user state (UPSERT only; MUST be preserved in
--      backups; NEVER bulk-DELETE / truncate):
--        - gallery_works
--        - gallery_recordings
--        - gallery_release_contents
--        - gallery_artist_profiles
--        - gallery_activity
--        - gallery_wishlist
--   3. gallery_* clearable / rebuildable caches:
--        - gallery_covers
--        - gallery_track_lyrics (rows WHERE source <> 'manual')
--        - external editorial / credits cache fields on gallery_release_profiles
--          (tracklist_json, credits_json, liner_notes, archive_source)

CREATE TABLE gallery_works (
    id                   TEXT PRIMARY KEY,
    kind                 TEXT NOT NULL CHECK (kind IN ('album','composition')),
    title                TEXT NOT NULL CHECK (length(trim(title)) > 0),
    title_aliases_json   TEXT CHECK (title_aliases_json IS NULL OR json_valid(title_aliases_json)),
    primary_artist_id    TEXT REFERENCES artists(id) ON DELETE SET NULL,
    first_release_year   INTEGER CHECK (first_release_year IS NULL OR (first_release_year BETWEEN 1000 AND 2100)),
    first_release_date   TEXT,
    release_type         TEXT CHECK (release_type IS NULL OR release_type IN ('studio','live','compilation','ep','single','soundtrack')),
    vinyl_available      INTEGER NOT NULL DEFAULT 1 CHECK (vinyl_available IN (0,1)),
    studio_catalog_order INTEGER,
    catalogue_system     TEXT,
    catalogue_number     TEXT,
    work_form            TEXT,
    key_signature        TEXT,
    created_at           TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    updated_at           TEXT NOT NULL CHECK (length(trim(updated_at)) > 0)
);
CREATE INDEX ix_gallery_works_artist    ON gallery_works(primary_artist_id);
CREATE INDEX ix_gallery_works_kind      ON gallery_works(kind);
CREATE INDEX ix_gallery_works_catalogue ON gallery_works(primary_artist_id, catalogue_system, catalogue_number);

CREATE TABLE gallery_recordings (
    id                   TEXT PRIMARY KEY,
    work_id              TEXT NOT NULL REFERENCES gallery_works(id) ON DELETE CASCADE,
    performers_json      TEXT DEFAULT '[]' CHECK (performers_json IS NULL OR json_valid(performers_json)),
    recording_year_start INTEGER CHECK (recording_year_start IS NULL OR (recording_year_start BETWEEN 1000 AND 2100)),
    recording_year_end   INTEGER CHECK (recording_year_end IS NULL OR (recording_year_end BETWEEN 1000 AND 2100)),
    recording_venue      TEXT,
    audio_channel        TEXT NOT NULL DEFAULT 'unknown' CHECK (audio_channel IN ('mono','stereo','unknown')),
    is_live              INTEGER NOT NULL DEFAULT 0 CHECK (is_live IN (0,1)),
    is_excerpt           INTEGER NOT NULL DEFAULT 0 CHECK (is_excerpt IN (0,1)),
    excerpt_note         TEXT,
    sung_language        TEXT,
    created_at           TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    updated_at           TEXT NOT NULL CHECK (length(trim(updated_at)) > 0),
    CHECK (recording_year_end IS NULL OR recording_year_start IS NULL OR recording_year_end >= recording_year_start)
);
CREATE INDEX ix_gallery_recordings_work ON gallery_recordings(work_id);

CREATE TABLE gallery_release_contents (
    id           TEXT PRIMARY KEY,
    release_id   TEXT NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
    recording_id TEXT NOT NULL REFERENCES gallery_recordings(id) ON DELETE CASCADE,
    position     INTEGER NOT NULL CHECK (position >= 1),
    disc_start   INTEGER CHECK (disc_start IS NULL OR disc_start >= 1),
    track_start  INTEGER CHECK (track_start IS NULL OR track_start >= 1),
    disc_end     INTEGER CHECK (disc_end IS NULL OR disc_end >= 1),
    track_end    INTEGER CHECK (track_end IS NULL OR track_end >= 1),
    UNIQUE (release_id, position),
    CHECK (NOT (disc_start IS NOT NULL AND track_start IS NOT NULL AND disc_end IS NOT NULL AND track_end IS NOT NULL) OR (disc_end > disc_start) OR (disc_end = disc_start AND track_end >= track_start)),
    CHECK (NOT ((disc_start IS NULL OR disc_end IS NULL) AND track_start IS NOT NULL AND track_end IS NOT NULL) OR (track_end >= track_start)),
    CHECK (NOT (disc_start IS NOT NULL AND disc_end IS NOT NULL AND (track_start IS NULL OR track_end IS NULL)) OR (disc_end >= disc_start))
);
CREATE INDEX ix_gallery_release_contents_release   ON gallery_release_contents(release_id);
CREATE INDEX ix_gallery_release_contents_recording ON gallery_release_contents(recording_id);

CREATE TABLE gallery_release_profiles (
    release_id     TEXT PRIMARY KEY REFERENCES releases(id) ON DELETE CASCADE,
    repertoire     TEXT NOT NULL DEFAULT 'pop' CHECK (repertoire IN ('pop','classical','other')),
    tracklist_json TEXT CHECK (tracklist_json IS NULL OR json_valid(tracklist_json)),
    credits_json   TEXT CHECK (credits_json IS NULL OR json_valid(credits_json)),
    liner_notes    TEXT,
    archive_source TEXT,
    created_at     TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    updated_at     TEXT NOT NULL CHECK (length(trim(updated_at)) > 0)
);

CREATE TABLE gallery_activity (
    work_id        TEXT PRIMARY KEY REFERENCES gallery_works(id) ON DELETE CASCADE,
    last_viewed_at TEXT NOT NULL CHECK (length(trim(last_viewed_at)) > 0),
    view_count     INTEGER NOT NULL DEFAULT 1 CHECK (view_count >= 0),
    updated_at     TEXT NOT NULL CHECK (length(trim(updated_at)) > 0)
);

CREATE TABLE gallery_artist_profiles (
    artist_id              TEXT PRIMARY KEY REFERENCES artists(id) ON DELETE CASCADE,
    studio_total_override  INTEGER CHECK (studio_total_override IS NULL OR studio_total_override >= 0),
    hero_image_rel_path    TEXT,
    bio_short              TEXT,
    celebrated_studio_at   TEXT,
    celebrated_vinyl_at    TEXT,
    celebrated_lossless_at TEXT,
    updated_at             TEXT NOT NULL CHECK (length(trim(updated_at)) > 0)
);

CREATE TABLE gallery_wishlist (
    id            TEXT PRIMARY KEY,
    artist_id     TEXT REFERENCES artists(id) ON DELETE SET NULL,
    work_title    TEXT NOT NULL CHECK (length(trim(work_title)) > 0),
    release_year  INTEGER CHECK (release_year IS NULL OR (release_year BETWEEN 1000 AND 2100)),
    release_type  TEXT NOT NULL DEFAULT 'studio'
                  CHECK (release_type IN ('studio','live','compilation','ep','single','soundtrack')),
    external_mbid TEXT,
    note          TEXT,
    created_at    TEXT NOT NULL CHECK (length(trim(created_at)) > 0)
);
CREATE INDEX ix_gallery_wishlist_artist ON gallery_wishlist(artist_id);

CREATE TABLE gallery_covers (
    id           TEXT PRIMARY KEY,
    work_id      TEXT REFERENCES gallery_works(id) ON DELETE CASCADE,
    release_id   TEXT REFERENCES releases(id) ON DELETE CASCADE,
    rel_path     TEXT NOT NULL CHECK (length(trim(rel_path)) > 0),
    mime_type    TEXT NOT NULL CHECK (length(trim(mime_type)) > 0),
    width        INTEGER CHECK (width IS NULL OR width >= 0),
    height       INTEGER CHECK (height IS NULL OR height >= 0),
    dominant_rgb TEXT,
    sha256       TEXT NOT NULL CHECK (length(trim(sha256)) > 0),
    created_at   TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    CHECK (work_id IS NOT NULL OR release_id IS NOT NULL)
);
CREATE INDEX ix_gallery_covers_work    ON gallery_covers(work_id);
CREATE INDEX ix_gallery_covers_release ON gallery_covers(release_id);

CREATE TABLE gallery_track_lyrics (
    id           TEXT PRIMARY KEY,
    release_id   TEXT NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
    disc_number  INTEGER NOT NULL DEFAULT 1 CHECK (disc_number >= 1),
    track_number INTEGER NOT NULL CHECK (track_number >= 1),
    track_title  TEXT,
    plain_text   TEXT,
    synced_lrc   TEXT,
    source       TEXT NOT NULL CHECK (source IN ('local_file','embedded_tag','lrclib','manual')),
    updated_at   TEXT NOT NULL CHECK (length(trim(updated_at)) > 0),
    UNIQUE (release_id, disc_number, track_number),
    CHECK (length(trim(coalesce(plain_text, ''), ' ' || char(9) || char(10) || char(13))) > 0 OR length(trim(coalesce(synced_lrc, ''), ' ' || char(9) || char(10) || char(13))) > 0)
);
