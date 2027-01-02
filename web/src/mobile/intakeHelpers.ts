import type {
  IntakePreviewResponse,
  IntakePullCommitResponse,
  IntakePullPreviewResponse,
} from "./types";

export const MAX_INTAKE_FILE_BYTES = 15 * 1024 * 1024;

export interface IntakeTextCount {
  lineCount: number;
  recordCount: number;
}

/**
 * Counts non-empty lines and detected intake records in JSON object, JSON array,
 * {"items": [...]} envelope, or NDJSON text.
 */
export function countIntakeTextRecords(raw: string): IntakeTextCount {
  const trimmed = raw.trim();
  if (!trimmed) {
    return { lineCount: 0, recordCount: 0 };
  }
  const nonEmptyLines = trimmed
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
  const lineCount = nonEmptyLines.length;

  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (Array.isArray(parsed)) {
      return { lineCount, recordCount: parsed.length };
    }
    if (parsed && typeof parsed === "object" && Array.isArray((parsed as { items?: unknown }).items)) {
      return { lineCount, recordCount: (parsed as { items: unknown[] }).items.length };
    }
    if (parsed && typeof parsed === "object") {
      return { lineCount, recordCount: 1 };
    }
  } catch {
    // Fall back to NDJSON line count.
  }
  return { lineCount, recordCount: lineCount };
}

export interface IntakePreviewSummary {
  total: number;
  willAdd: number;
  replayed: number;
  blocked: number;
  linkedExistingWork: number;
  reasons: string[];
  text: string;
}

interface PreviewEntryLike {
  status?: string;
  replayed?: boolean;
  conflict_kind?: string;
  warnings?: string[];
  reasons?: string[];
  preview?: {
    status?: string;
    replayed?: boolean;
    conflict_kind?: string;
    warnings?: string[];
  };
  error?: {
    code?: string;
    message?: string;
  };
}

function classifySingleEntry(entry: PreviewEntryLike): {
  bucket: "add" | "replay" | "block";
  linkedWork: boolean;
  reason?: string;
} {
  const pv = entry.preview ?? entry;
  if (pv.replayed || entry.replayed) {
    return { bucket: "replay", linkedWork: false };
  }
  if (entry.status === "error" || entry.error) {
    return {
      bucket: "block",
      linkedWork: false,
      reason: entry.error?.message || "输入或幂等校验失败",
    };
  }
  const conflict = pv.conflict_kind ?? "";
  if (pv.status === "needs_decision") {
    if (conflict === "existing_work_match") {
      return { bucket: "add", linkedWork: true };
    }
    const detail = pv.warnings?.[0] || entry.reasons?.[0] || conflict || "需要人工决策";
    return { bucket: "block", linkedWork: false, reason: detail };
  }
  return {
    bucket: "add",
    linkedWork: conflict === "existing_work_match",
  };
}

/**
 * Summarizes single-item or batch POST /api/v1/intake/preview responses into
 * `将新增 X / 重复重放 Y / 阻断 Z`.
 */
export function summarizeIntakePreview(res: IntakePreviewResponse): IntakePreviewSummary {
  const entries: PreviewEntryLike[] = Array.isArray(res.items) ? res.items : [res];
  let willAdd = 0;
  let replayed = 0;
  let blocked = 0;
  let linkedExistingWork = 0;
  const reasons: string[] = [];

  for (const entry of entries) {
    const out = classifySingleEntry(entry);
    if (out.bucket === "replay") replayed += 1;
    else if (out.bucket === "block") blocked += 1;
    else willAdd += 1;
    if (out.linkedWork) linkedExistingWork += 1;
    if (out.reason && reasons.length < 3 && !reasons.includes(out.reason)) {
      reasons.push(out.reason);
    }
  }

  const total = typeof res.total === "number" ? res.total : entries.length;
  let text = `预览完成（共 ${total} 条）：将新增 ${willAdd} / 重复重放 ${replayed} / 阻断 ${blocked}`;
  if (linkedExistingWork > 0) {
    text += `（含 ${linkedExistingWork} 条将自动关联已有专辑）`;
  }
  return {
    total,
    willAdd,
    replayed,
    blocked,
    linkedExistingWork,
    reasons,
    text,
  };
}

export type IntakeTabId = "cloud" | "lookup" | "ndjson";

export function resolveDefaultIntakeTab(intakeQueueConfigured: boolean): IntakeTabId {
  return intakeQueueConfigured ? "cloud" : "lookup";
}

export function formatCloudPullPreviewSummary(res: IntakePullPreviewResponse): string {
  if (res.total === 0) {
    return "云端待入库队列为空。";
  }
  const blockedTotal = res.blocked + res.failed;
  let text = `已拉取 ${res.total} 条待入库：将新增 ${res.will_add} / 重复重放 ${res.replayed} / 阻断 ${blockedTotal}`;
  if ((res.linked_existing_work ?? 0) > 0) {
    text += `（含 ${res.linked_existing_work} 条将自动关联已有专辑）`;
  }
  return text;
}

export function formatCloudPullCommitSummary(res: IntakePullCommitResponse): string {
  const blockedTotal = res.blocked + res.failed;
  let text = `云端同步完成：新增 ${res.committed}，重放 ${res.replayed}，阻断 ${blockedTotal}，已出队 ${res.acked}`;
  if (res.ack_warning) {
    text += `（${res.ack_warning}）`;
  }
  return text;
}
