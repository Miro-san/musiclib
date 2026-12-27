-- =============================================================
-- MusicLib 拟议迁移 002（待审文本；未放入 internal/storage/migrations，未执行）
-- 文件拟名：internal/storage/migrations/002_collection_claim_decisions.sql
-- 目的：R-003b 收藏入库的 append-only 审计表（collection_claim_decisions）
-- 约束：
--   * 仅新增 1 张表 + 2 个索引 + 3 个触发器（2 个 append-only + 1 个 v0.2 审计一致性
--     trg_collection_claim_decisions_item_consistency）；不改任何现有表/列/数据
--   * v0.2（2026-12-26）：evidence_json CHECK 改为 json_valid(evidence_json) AND
--     json_type(evidence_json) = 'object'，并追加一致性触发器（见 §5.1）；未执行
--   * 依赖 001_initial.sql 中的 collection_items / releases 表
--   * 迁移框架为 forward-only：本文件无 DOWN；失败由事务回滚，恢复见 R-003b 任务卡验证/恢复方案
--   * 必须经独立复审与 Owner 明确批准后，才可复制到 internal/storage/migrations/ 并执行
-- =============================================================

CREATE TABLE collection_claim_decisions (
    id                     TEXT PRIMARY KEY,
    collection_item_id     TEXT NOT NULL UNIQUE REFERENCES collection_items(id) ON DELETE RESTRICT,
    release_id             TEXT NOT NULL REFERENCES releases(id) ON DELETE RESTRICT,
    claim_id               TEXT NOT NULL UNIQUE,
    proposal_id            TEXT NOT NULL UNIQUE,
    request_hash           TEXT NOT NULL CHECK (length(request_hash) = 64),
    claim_kind             TEXT NOT NULL CHECK (claim_kind IN ('physical','digital')),
    claim_intent           TEXT NOT NULL CHECK (claim_intent IN ('initial','additional')),
    existing_count         INTEGER NOT NULL CHECK (existing_count >= 0),
    claim_ordinal          INTEGER NOT NULL CHECK (claim_ordinal >= 1),
    release_resolution     TEXT NOT NULL CHECK (release_resolution IN (
                               'existing_confirmed','existing_pending','new_pending'
                           )),
    edition_evidence_level TEXT NOT NULL CHECK (edition_evidence_level IN (
                               'local_evidence_consistent',
                               'human_selected_candidate',
                               'human_selected_pending',
                               'new_local_pending'
                           )),
    year_mismatch_overridden INTEGER NOT NULL DEFAULT 0 CHECK (year_mismatch_overridden IN (0,1)),
    mismatch_reason        TEXT,
    decided_by             TEXT NOT NULL CHECK (length(trim(decided_by)) > 0),
    decided_at             TEXT NOT NULL CHECK (length(trim(decided_at)) > 0),
    evidence_json          TEXT NOT NULL CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'object'),
    notes                  TEXT,
    created_at             TEXT NOT NULL CHECK (length(trim(created_at)) > 0),
    CHECK (claim_ordinal = existing_count + 1),
    CHECK (
        (claim_intent = 'initial' AND existing_count = 0) OR
        (claim_intent = 'additional' AND existing_count >= 1)
    ),
    CHECK (
        (year_mismatch_overridden = 1 AND mismatch_reason IS NOT NULL AND length(trim(mismatch_reason)) > 0) OR
        (year_mismatch_overridden = 0 AND mismatch_reason IS NULL)
    )
);

CREATE INDEX ix_collection_claim_decisions_release
    ON collection_claim_decisions(release_id);
CREATE INDEX ix_collection_claim_decisions_decided
    ON collection_claim_decisions(decided_at);

-- append-only: forbid UPDATE and DELETE (same pattern as 001 append-only tables)
CREATE TRIGGER trg_collection_claim_decisions_no_update
BEFORE UPDATE ON collection_claim_decisions
BEGIN SELECT RAISE(ABORT, 'collection_claim_decisions is append-only'); END;

CREATE TRIGGER trg_collection_claim_decisions_no_delete
BEFORE DELETE ON collection_claim_decisions
BEGIN SELECT RAISE(ABORT, 'collection_claim_decisions is append-only'); END;

-- audit consistency (v0.2): the referenced collection_items row must carry the
-- same release_id and kind as this audit row (defense in depth; storage also
-- re-reads the item inside the same transaction before inserting). Added as a
-- minimal 002-only diff: no change to 001_initial.sql or collection_items and
-- no composite FK/index on existing tables.
CREATE TRIGGER trg_collection_claim_decisions_item_consistency
BEFORE INSERT ON collection_claim_decisions
WHEN NOT EXISTS (
    SELECT 1 FROM collection_items ci
    WHERE ci.id = NEW.collection_item_id
      AND ci.release_id = NEW.release_id
      AND ci.kind = NEW.claim_kind
)
BEGIN
    SELECT RAISE(ABORT, 'collection_claim_decisions must match its collection_items row (release_id, claim_kind)');
END;
