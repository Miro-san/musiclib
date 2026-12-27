-- 003_core_k6.sql
-- K-6 core maintenance migration:
--   1. Soft-revocation columns and terminal immutability triggers on collection_items.
--   2. Expand ledger_decisions actions to include revoke_collection and
--      amend_confirmed_release (preserving all existing append-only audit rows).

ALTER TABLE collection_items
    ADD COLUMN status TEXT NOT NULL DEFAULT 'active'
    CHECK (status IN ('active','revoked'));

ALTER TABLE collection_items
    ADD COLUMN revoked_at TEXT
    CHECK (revoked_at IS NULL OR length(trim(revoked_at)) > 0);

CREATE INDEX ix_items_status ON collection_items(status);

CREATE TRIGGER trg_collection_items_revoked_immutable
BEFORE UPDATE ON collection_items
FOR EACH ROW
WHEN OLD.status = 'revoked'
BEGIN
  SELECT RAISE(ABORT, 'collection_items: revoked item is immutable');
END;

CREATE TRIGGER trg_collection_items_status_revoked_at
BEFORE UPDATE OF status, revoked_at ON collection_items
FOR EACH ROW
BEGIN
  SELECT CASE
    WHEN NEW.status = 'revoked' AND (NEW.revoked_at IS NULL OR length(trim(NEW.revoked_at)) = 0)
      THEN RAISE(ABORT, 'collection_items: revoked_at is required when status is revoked')
    WHEN NEW.status = 'active' AND NEW.revoked_at IS NOT NULL
      THEN RAISE(ABORT, 'collection_items: active item must not have revoked_at')
  END;
END;

-- Rebuild ledger_decisions to broaden CHECK constraints cleanly (no table FKs
-- reference ledger_decisions; executes inside Migrate's single transaction).
CREATE TABLE ledger_decisions_new (
    id                 TEXT PRIMARY KEY,
    action             TEXT NOT NULL CHECK (action IN ('claim_collection','confirm_release','revoke_collection','amend_confirmed_release')),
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
        (action IN ('claim_collection','revoke_collection') AND entity_type = 'collection_item') OR
        (action IN ('confirm_release','amend_confirmed_release') AND entity_type = 'release' AND entity_id = release_id)
    )
);

INSERT INTO ledger_decisions_new
    (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, source_metadata_id, created_at)
SELECT
    id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, source_metadata_id, created_at
FROM ledger_decisions;

DROP TRIGGER trg_items_del_protect_ledger_decisions;
DROP TABLE ledger_decisions;
ALTER TABLE ledger_decisions_new RENAME TO ledger_decisions;

CREATE INDEX ix_ledger_decisions_entity  ON ledger_decisions(entity_type, entity_id);
CREATE INDEX ix_ledger_decisions_release ON ledger_decisions(release_id);
CREATE INDEX ix_ledger_decisions_decided ON ledger_decisions(decided_at);
CREATE UNIQUE INDEX ux_ledger_decisions_claim_item
    ON ledger_decisions(entity_id)
    WHERE action = 'claim_collection';
CREATE UNIQUE INDEX ux_ledger_decisions_revoke_item
    ON ledger_decisions(entity_id)
    WHERE action = 'revoke_collection';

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
