-- 002_ledger_decisions.sql
-- Branch-agnostic append-only audit table for core ledger decisions (K-2).
-- Covers explicit human collection claims and release edition confirmations
-- without coupling the core schema to any branch concept (e.g. archive proposals).

CREATE TABLE ledger_decisions (
    id                 TEXT PRIMARY KEY,
    action             TEXT NOT NULL CHECK (action IN ('claim_collection','confirm_release')),
    entity_type        TEXT NOT NULL CHECK (entity_type IN ('collection_item','release')),
    entity_id          TEXT NOT NULL,
    release_id         TEXT NOT NULL REFERENCES releases(id) ON DELETE RESTRICT,
    reason             TEXT NOT NULL CHECK (length(trim(reason)) > 0),
    evidence_json      TEXT NOT NULL CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'object'),
    decided_by         TEXT NOT NULL CHECK (length(trim(decided_by)) > 0),
    decided_at         TEXT NOT NULL CHECK (length(trim(decided_at)) > 0),
    source_metadata_id TEXT REFERENCES source_metadata(id) ON DELETE RESTRICT,
    created_at         TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    CHECK (
        (action = 'claim_collection' AND entity_type = 'collection_item') OR
        (action = 'confirm_release' AND entity_type = 'release' AND entity_id = release_id)
    )
);

CREATE INDEX ix_ledger_decisions_entity  ON ledger_decisions(entity_type, entity_id);
CREATE INDEX ix_ledger_decisions_release ON ledger_decisions(release_id);
CREATE INDEX ix_ledger_decisions_decided ON ledger_decisions(decided_at);
CREATE UNIQUE INDEX ux_ledger_decisions_claim_item
    ON ledger_decisions(entity_id)
    WHERE action = 'claim_collection';

CREATE TRIGGER trg_ledger_decisions_no_update
BEFORE UPDATE ON ledger_decisions
BEGIN SELECT RAISE(ABORT, 'ledger_decisions is append-only'); END;

CREATE TRIGGER trg_ledger_decisions_no_delete
BEFORE DELETE ON ledger_decisions
BEGIN SELECT RAISE(ABORT, 'ledger_decisions is append-only'); END;

CREATE TRIGGER trg_ledger_decisions_ref_ins
BEFORE INSERT ON ledger_decisions
FOR EACH ROW
BEGIN
  SELECT CASE
    WHEN NEW.entity_type = 'collection_item' AND NOT EXISTS (
        SELECT 1 FROM collection_items WHERE id = NEW.entity_id AND release_id = NEW.release_id
    )
      THEN RAISE(ABORT, 'ledger_decisions: collection_item not found or release_id mismatch')
    WHEN NEW.entity_type = 'release' AND NOT EXISTS (
        SELECT 1 FROM releases WHERE id = NEW.entity_id
    )
      THEN RAISE(ABORT, 'ledger_decisions: release entity_id not found')
  END;
END;

CREATE TRIGGER trg_items_del_protect_ledger_decisions
BEFORE DELETE ON collection_items
FOR EACH ROW
BEGIN
  SELECT CASE
    WHEN EXISTS (
        SELECT 1 FROM ledger_decisions
        WHERE entity_type = 'collection_item' AND entity_id = OLD.id
    )
      THEN RAISE(ABORT, 'collection_item referenced by ledger_decisions')
  END;
END;

CREATE TRIGGER trg_collection_items_immutable_identity
BEFORE UPDATE OF kind, release_id ON collection_items
BEGIN
  SELECT RAISE(ABORT, 'collection_items.kind and release_id are immutable');
END;
