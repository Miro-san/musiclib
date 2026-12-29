-- 006_gallery_lyric_translations.sql
-- Branch: Gallery (isolated non-Chinese lyric translations).
-- Pure gallery_ branch table. Core tables and gallery_track_lyrics are NOT modified.
--
-- Table responsibility boundary (backup & cache hygiene):
--   - Rows with provider = 'manual' MUST be preserved in backups and are never
--     overwritten by automated translation providers.
--   - Rows with provider <> 'manual' (e.g. 'openai_compat') are rebuildable caches.

CREATE TABLE gallery_track_lyric_translations (
    id           TEXT PRIMARY KEY,
    release_id   TEXT NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
    disc_number  INTEGER NOT NULL DEFAULT 1 CHECK (disc_number >= 1),
    track_number INTEGER NOT NULL CHECK (track_number >= 1),
    target_lang  TEXT NOT NULL CHECK (length(trim(target_lang)) > 0),
    source_lang  TEXT,
    plain_text   TEXT,
    synced_lrc   TEXT,
    provider     TEXT NOT NULL CHECK (provider IN ('openai_compat','manual')),
    model        TEXT,
    source_hash  TEXT NOT NULL CHECK (length(trim(source_hash)) > 0),
    updated_at   TEXT NOT NULL CHECK (length(trim(updated_at)) > 0),
    UNIQUE (release_id, disc_number, track_number, target_lang),
    CHECK (
        length(trim(coalesce(plain_text, ''), ' ' || char(9) || char(10) || char(13))) > 0
        OR length(trim(coalesce(synced_lrc, ''), ' ' || char(9) || char(10) || char(13))) > 0
    )
);
CREATE INDEX ix_gallery_lyric_trans_release
    ON gallery_track_lyric_translations(release_id, target_lang);
