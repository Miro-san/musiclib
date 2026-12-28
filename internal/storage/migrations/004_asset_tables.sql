-- 004_asset_tables.sql
-- Branch B2: Digital asset, file set, storage location, provenance, and
-- append-only verification logs. All tables carry the asset_ prefix.
-- Core tables are NOT modified and never reference branch tables (CORE.md §5).

CREATE TABLE asset_storage_locations (
    id         TEXT PRIMARY KEY,
    root_id    TEXT NOT NULL UNIQUE CHECK (length(trim(root_id)) > 0),
    name       TEXT NOT NULL CHECK (length(trim(name)) > 0),
    kind       TEXT NOT NULL CHECK (kind IN ('primary_library','backup','inbox','portable','other')),
    mount_hint TEXT,
    notes      TEXT,
    created_at TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    updated_at TEXT NOT NULL CHECK (length(trim(updated_at)) > 0)
);

CREATE TABLE asset_digital_copies (
    id                 TEXT PRIMARY KEY,
    collection_item_id TEXT NOT NULL REFERENCES collection_items(id) ON DELETE RESTRICT,
    provenance         TEXT NOT NULL CHECK (provenance IN ('cd_rip','vinyl_rip','digital_purchase','tidy_archive','legacy_import','other')),
    format_summary     TEXT,
    album_fingerprint  TEXT,
    cover_rel_path     TEXT,
    source_notes       TEXT,
    created_at         TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    updated_at         TEXT NOT NULL CHECK (length(trim(updated_at)) > 0)
);
CREATE INDEX ix_asset_copies_item ON asset_digital_copies(collection_item_id);

CREATE TABLE asset_file_sets (
    id                  TEXT PRIMARY KEY,
    digital_copy_id     TEXT NOT NULL REFERENCES asset_digital_copies(id) ON DELETE RESTRICT,
    storage_location_id TEXT NOT NULL REFERENCES asset_storage_locations(id) ON DELETE RESTRICT,
    rel_dir             TEXT NOT NULL CHECK (length(trim(rel_dir)) > 0),
    role                TEXT NOT NULL CHECK (role IN ('primary','backup','staging','other')),
    manifest_sha256     TEXT,
    verify_status       TEXT NOT NULL DEFAULT 'unverified'
                        CHECK (verify_status IN ('unverified','verified','failed')),
    last_verified_at    TEXT,
    verify_detail       TEXT,
    physical_identity   TEXT,
    created_at          TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    updated_at          TEXT NOT NULL CHECK (length(trim(updated_at)) > 0),
    UNIQUE (storage_location_id, rel_dir)
);
CREATE INDEX ix_asset_sets_copy ON asset_file_sets(digital_copy_id);
CREATE INDEX ix_asset_sets_loc  ON asset_file_sets(storage_location_id);

CREATE TABLE asset_files (
    id             TEXT PRIMARY KEY,
    file_set_id    TEXT NOT NULL REFERENCES asset_file_sets(id) ON DELETE CASCADE,
    rel_path       TEXT NOT NULL CHECK (length(trim(rel_path)) > 0),
    file_role      TEXT NOT NULL CHECK (file_role IN ('audio','cover','lyrics','booklet','manifest','other')),
    size_bytes     INTEGER NOT NULL CHECK (size_bytes >= 0),
    sha256         TEXT NOT NULL CHECK (length(trim(sha256)) > 0),
    pcm_sha256     TEXT,
    streaminfo_md5 TEXT,
    disc_number    INTEGER CHECK (disc_number IS NULL OR disc_number >= 1),
    track_number   INTEGER CHECK (track_number IS NULL OR track_number >= 1),
    track_title    TEXT,
    created_at     TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    UNIQUE (file_set_id, rel_path)
);
CREATE INDEX ix_asset_files_set ON asset_files(file_set_id);

CREATE TABLE asset_verify_logs (
    id            TEXT PRIMARY KEY,
    file_set_id   TEXT NOT NULL REFERENCES asset_file_sets(id) ON DELETE RESTRICT,
    result        TEXT NOT NULL CHECK (result IN ('passed','failed')),
    checked_files INTEGER NOT NULL CHECK (checked_files >= 0),
    failed_files  INTEGER NOT NULL CHECK (failed_files >= 0),
    detail_json   TEXT NOT NULL CHECK (json_valid(detail_json) AND json_type(detail_json) = 'object'),
    verified_at   TEXT NOT NULL CHECK (length(trim(verified_at)) > 0)
);
CREATE INDEX ix_asset_verify_set ON asset_verify_logs(file_set_id);

CREATE TRIGGER trg_asset_verify_logs_no_update
BEFORE UPDATE ON asset_verify_logs
BEGIN SELECT RAISE(ABORT, 'asset_verify_logs is append-only'); END;

CREATE TRIGGER trg_asset_verify_logs_no_delete
BEFORE DELETE ON asset_verify_logs
BEGIN SELECT RAISE(ABORT, 'asset_verify_logs is append-only'); END;
