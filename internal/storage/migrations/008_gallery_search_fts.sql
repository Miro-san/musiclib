-- 008_gallery_search_fts.sql: Classical edition/review fields & SQLite FTS5 search index.
--
-- Strictly additive migration:
--   1. Adds nullable edition_note and review_badges_json to gallery_release_profiles.
--   2. Adds gallery_search_fts (FTS5 trigram virtual table) for unified Cmd+K search.
--      Maintained atomically on classical seed writes and via rebuild/CLI command.
--      No Core tables are modified; existing pop data remains fully compatible.

ALTER TABLE gallery_release_profiles ADD COLUMN edition_note TEXT;
ALTER TABLE gallery_release_profiles ADD COLUMN review_badges_json TEXT
    CHECK (review_badges_json IS NULL OR json_valid(review_badges_json));

CREATE VIRTUAL TABLE gallery_search_fts USING fts5(
    doc_key UNINDEXED,
    entity_group UNINDEXED,
    entity_id UNINDEXED,
    repertoire UNINDEXED,
    title UNINDEXED,
    subtitle UNINDEXED,
    cover_url UNINDEXED,
    nav_json UNINDEXED,
    primary_text,
    alias_text,
    catalog_text,
    people_text,
    extra_text,
    tokenize = 'trigram'
);
