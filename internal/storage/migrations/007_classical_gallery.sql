-- 007_classical_gallery.sql
-- Branch: Gallery (Classical Hall P1-P3 extensions).
-- Pure gallery_* branch alterations. Core tables (001-003) and Core triggers are NOT modified.
-- Maintains 100% backward compatibility with Pop Gallery (repertoire = 'pop', kind = 'album').

ALTER TABLE gallery_artist_profiles
    ADD COLUMN era TEXT CHECK (era IS NULL OR era IN ('baroque','classical','romantic','modern','contemporary','other'));
ALTER TABLE gallery_artist_profiles
    ADD COLUMN birth_year INTEGER;
ALTER TABLE gallery_artist_profiles
    ADD COLUMN death_year INTEGER;

ALTER TABLE gallery_works
    ADD COLUMN original_title TEXT;
ALTER TABLE gallery_works
    ADD COLUMN nickname TEXT;
ALTER TABLE gallery_works
    ADD COLUMN composition_year_text TEXT;

CREATE INDEX ix_gallery_works_kind_artist ON gallery_works(kind, primary_artist_id);

ALTER TABLE gallery_recordings
    ADD COLUMN personal_note TEXT;
ALTER TABLE gallery_recordings
    ADD COLUMN recording_date_text TEXT;

ALTER TABLE gallery_release_profiles
    ADD COLUMN is_box_set INTEGER NOT NULL DEFAULT 0 CHECK (is_box_set IN (0, 1));
ALTER TABLE gallery_release_profiles
    ADD COLUMN disc_count INTEGER CHECK (disc_count IS NULL OR disc_count >= 1);
