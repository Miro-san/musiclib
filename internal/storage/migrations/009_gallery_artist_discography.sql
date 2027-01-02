-- 009_gallery_artist_discography.sql
-- Branch: Gallery (Artist studio discography cache & override provenance).
-- Strictly additive gallery_* alterations; Core tables (001-003) are untouched.

ALTER TABLE gallery_artist_profiles
    ADD COLUMN studio_total_source TEXT
    CHECK (studio_total_source IS NULL OR studio_total_source IN ('manual', 'musicbrainz'));

ALTER TABLE gallery_artist_profiles
    ADD COLUMN musicbrainz_artist_id TEXT;

ALTER TABLE gallery_artist_profiles
    ADD COLUMN studio_discography_json TEXT
    CHECK (studio_discography_json IS NULL OR json_valid(studio_discography_json));

ALTER TABLE gallery_artist_profiles
    ADD COLUMN discography_synced_at TEXT;
