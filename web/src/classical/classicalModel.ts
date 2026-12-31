/**
 * Pure domain helpers and state machines for Classical Hall P1–P3 and ⌘K.
 * Zero React or DOM dependencies so Node tests can import directly via `--experimental-strip-types`.
 */
import type {
  AudioChannel,
  ClassicalComposerSummary,
  ClassicalComposerWork,
  ClassicalComposersResponse,
  ClassicalEra,
  ClassicalPerformer,
  ClassicalRecording,
  ClassicalRecordingRelease,
  ClassicalSearchComposer,
  ClassicalSearchIndexResponse,
  ClassicalSearchNote,
  ClassicalSearchPerformer,
  ClassicalSearchRelease,
  ClassicalSearchWork,
  PerformerRole,
} from "./api-types.ts";

export type ClassicalVisualMode = "auto" | "A-day" | "A-night";
export type ResolvedClassicalVisual = "A-day" | "A-night";
export type ClassicalGoldbergScale = 2 | 5 | 20;
export type ClassicalDatasetMode = "full" | "sparse";

export type CompareState = {
  step: "off" | "picking" | "active";
  ids: string[];
};

export function resolveClassicalVisual(
  mode: ClassicalVisualMode,
  prefersDark: boolean
): ResolvedClassicalVisual {
  if (mode === "auto") {
    return prefersDark ? "A-night" : "A-day";
  }
  return mode === "A-night" ? "A-night" : "A-day";
}

/**
 * Contract §1.3: curation strip auto-hides whenever fewer than 2 works have
 * multiple recordings (`curation_works.length < 2`).
 */
export function shouldShowCurationStrip(
  resp: Pick<ClassicalComposersResponse, "curation_works">
): boolean {
  return resp.curation_works.length >= 2;
}

/**
 * Contract §1.5: 1–4 recordings expand fully by default; 5+ collapse to summary rows.
 */
export function isCompactRecordingMode(
  recordings: readonly ClassicalRecording[]
): boolean {
  return recordings.length >= 5;
}

export interface EraGroup {
  era: ClassicalEra;
  label: string;
  span: string;
  composers: ClassicalComposerSummary[];
}

const ERA_META: ReadonlyArray<{
  era: ClassicalEra;
  label: string;
  span: string;
}> = [
  { era: "baroque", label: "巴洛克 BAROQUE", span: "1600 – 1750" },
  { era: "classical", label: "古典 CLASSICAL", span: "1750 – 1820" },
  { era: "romantic", label: "浪漫 ROMANTIC", span: "1820 – 1900" },
  { era: "modern", label: "20 世纪及以后 20TH CENTURY+", span: "1900 –" },
  { era: "contemporary", label: "当代 CONTEMPORARY", span: "1945 –" },
  { era: "other", label: "其他 OTHER", span: "" },
];

export function formatEraLabel(era: ClassicalEra | null): string {
  if (!era) return "其他 OTHER";
  return ERA_META.find((m) => m.era === era)?.label ?? era.toUpperCase();
}

export function groupComposersByEra(
  composers: readonly ClassicalComposerSummary[]
): EraGroup[] {
  const buckets = new Map<ClassicalEra, ClassicalComposerSummary[]>();
  for (const c of composers) {
    const key: ClassicalEra = c.era ?? "other";
    const list = buckets.get(key) ?? [];
    list.push(c);
    buckets.set(key, list);
  }
  const out: EraGroup[] = [];
  for (const meta of ERA_META) {
    const list = buckets.get(meta.era);
    if (list && list.length > 0) {
      out.push({
        era: meta.era,
        label: meta.label,
        span: meta.span,
        composers: list,
      });
    }
  }
  return out;
}

export interface WorkFormGroup {
  form: string;
  label: string;
  works: ClassicalComposerWork[];
}

const FORM_META: Readonly<Record<string, { label: string; order: number }>> = {
  keyboard: { label: "键盘 KEYBOARD", order: 1 },
  symphony: { label: "交响曲 SYMPHONIES", order: 2 },
  concerto: { label: "协奏曲 CONCERTOS", order: 3 },
  sonata: { label: "钢琴奏鸣曲 PIANO SONATAS", order: 4 },
  chamber: { label: "室内乐与无伴奏 CHAMBER & SOLO", order: 5 },
  vocal: { label: "声乐与合唱 VOCAL & CHORAL", order: 6 },
  opera: { label: "歌剧 OPERA", order: 7 },
  other: { label: "其他作品 OTHER", order: 99 },
};

export function formatWorkFormLabel(workForm: string | null): string {
  const key = (workForm ?? "other").trim().toLowerCase() || "other";
  return FORM_META[key]?.label ?? key.toUpperCase();
}

export function groupWorksByForm(
  works: readonly ClassicalComposerWork[]
): WorkFormGroup[] {
  const buckets = new Map<string, ClassicalComposerWork[]>();
  for (const w of works) {
    const key = (w.work_form ?? "other").trim().toLowerCase() || "other";
    const list = buckets.get(key) ?? [];
    list.push(w);
    buckets.set(key, list);
  }
  return Array.from(buckets.entries())
    .sort((a, b) => {
      const oa = FORM_META[a[0]]?.order ?? 50;
      const ob = FORM_META[b[0]]?.order ?? 50;
      if (oa !== ob) return oa - ob;
      return a[0].localeCompare(b[0]);
    })
    .map(([form, list]) => ({
      form,
      label: formatWorkFormLabel(form),
      works: list,
    }));
}

export function formatCatalogue(
  system: string | null,
  number: string | null
): string {
  return [system?.trim(), number?.trim()].filter(Boolean).join(" ");
}

export function formatLifeSpan(
  birthYear: number | null,
  deathYear: number | null
): string {
  if (birthYear === null && deathYear === null) return "";
  if (birthYear !== null && deathYear !== null) {
    return `${birthYear} – ${deathYear}`;
  }
  if (birthYear !== null) return `${birthYear} –`;
  return `– ${deathYear}`;
}

export function formatAudioChannel(channel: AudioChannel): string {
  if (channel === "mono") return "Mono";
  if (channel === "stereo") return "Stereo";
  return "声道未知";
}

const ROLE_LABEL: Readonly<Record<PerformerRole, string>> = {
  conductor: "指挥",
  orchestra: "乐团",
  soloist: "独奏",
  ensemble: "重奏/合唱",
  vocalist: "声乐",
  artist: "演绎",
};

export function formatPerformersText(
  performers: readonly ClassicalPerformer[]
): string {
  if (performers.length === 0) return "演奏者未详";
  return performers
    .map((p) => {
      if (p.role === "orchestra" || p.role === "ensemble" || p.role === "artist") {
        return p.name;
      }
      return `${p.name}（${ROLE_LABEL[p.role] ?? p.role}）`;
    })
    .join(" · ");
}

export function formatBoxSetHint(rel: ClassicalRecordingRelease): string | null {
  if (!rel.is_box_set) return null;
  const discSpan =
    rel.disc_start !== null && rel.disc_end !== null
      ? rel.disc_start === rel.disc_end
        ? `Disc ${rel.disc_start}`
        : `Disc ${rel.disc_start}–${rel.disc_end}`
      : rel.disc_start !== null
        ? `Disc ${rel.disc_start}`
        : null;
  const totalPart = rel.disc_count !== null ? ` / ${rel.disc_count}` : "";
  if (discSpan) {
    return `套装收录 · ${discSpan}${totalPart}`;
  }
  if (rel.disc_count !== null) {
    return `套装收录 · ${rel.disc_count} 碟装`;
  }
  return "套装收录";
}

export function recordingDecade(
  rec: Pick<ClassicalRecording, "recording_year_start">
): string {
  if (rec.recording_year_start === null) return "年份未详";
  const decade = Math.floor(rec.recording_year_start / 10) * 10;
  return `${decade}s`;
}

export function extractDecades(
  recordings: readonly ClassicalRecording[]
): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const r of recordings) {
    const d = recordingDecade(r);
    if (!seen.has(d)) {
      seen.add(d);
      out.push(d);
    }
  }
  return out;
}

export function filterRecordingsByDecade(
  recordings: readonly ClassicalRecording[],
  decade: string
): ClassicalRecording[] {
  if (decade === "ALL") return [...recordings];
  return recordings.filter((r) => recordingDecade(r) === decade);
}

// ── Summary expand/collapse guard (fixes prototype bug) ──────────────────────

export function toggleExpandedId(
  current: ReadonlySet<string>,
  recId: string
): Set<string> {
  const next = new Set(current);
  if (next.has(recId)) next.delete(recId);
  else next.add(recId);
  return next;
}

/**
 * In compact mode (5+ recordings), ONLY clicking the header button toggles
 * collapse/expand; clicking inside the release area below MUST NOT collapse.
 */
export function shouldHeaderToggleExpand(
  targetIsHeader: boolean,
  isCompactMode: boolean,
  compareStep: CompareState["step"]
): boolean {
  return targetIsHeader && isCompactMode && compareStep === "off";
}

// ── Side-by-side comparison state machine ────────────────────────────────────

export const EMPTY_COMPARE_STATE: CompareState = {
  step: "off",
  ids: [],
};

export function handleCompareToggle(
  current: CompareState,
  recordings: readonly Pick<ClassicalRecording, "recording_id">[]
): CompareState {
  if (current.step !== "off") {
    return EMPTY_COMPARE_STATE;
  }
  if (recordings.length < 2) {
    return EMPTY_COMPARE_STATE;
  }
  if (recordings.length === 2) {
    return {
      step: "active",
      ids: [recordings[0].recording_id, recordings[1].recording_id],
    };
  }
  return { step: "picking", ids: [] };
}

export function toggleCompareSelection(
  current: CompareState,
  recordingId: string
): CompareState {
  if (current.step !== "picking") return current;
  if (current.ids.includes(recordingId)) {
    return {
      step: "picking",
      ids: current.ids.filter((id) => id !== recordingId),
    };
  }
  if (current.ids.length >= 2) {
    return current;
  }
  const nextIds = [...current.ids, recordingId];
  return {
    step: nextIds.length === 2 ? "active" : "picking",
    ids: nextIds,
  };
}

export function isCompareOptionDisabled(
  current: CompareState,
  slot: 0 | 1,
  candidateId: string
): boolean {
  if (current.ids.length < 2) return false;
  const otherId = current.ids[slot === 0 ? 1 : 0];
  return candidateId === otherId;
}

export function swapCompareRecording(
  current: CompareState,
  slot: 0 | 1,
  newId: string
): CompareState {
  if (current.step !== "active" || current.ids.length < 2) return current;
  const otherId = current.ids[slot === 0 ? 1 : 0];
  if (newId === otherId) return current;
  const nextIds: [string, string] = [current.ids[0], current.ids[1]];
  nextIds[slot] = newId;
  return { step: "active", ids: nextIds };
}

// ── ⌘K Classical Search Matcher (aliases match ONLY, never displayed) ────────

export function normalizeClassicalSearchKey(raw: string): string {
  return raw.toLowerCase().replace(/[\s\-_·./()「」『』“”"'`.,:：]+/g, "");
}

function matchesTextOrAliases(
  rawQuery: string,
  primaryFields: ReadonlyArray<string | null | undefined>,
  aliases: ReadonlyArray<string> = []
): boolean {
  const qLower = rawQuery.trim().toLowerCase();
  if (!qLower) return true;
  const qNorm = normalizeClassicalSearchKey(qLower);

  const check = (val: string | null | undefined): boolean => {
    if (!val) return false;
    const lower = val.toLowerCase();
    if (lower.includes(qLower)) return true;
    if (qNorm.length > 0 && normalizeClassicalSearchKey(lower).includes(qNorm)) {
      return true;
    }
    return false;
  };

  for (const field of primaryFields) {
    if (check(field)) return true;
  }
  for (const alias of aliases) {
    if (check(alias)) return true;
  }
  return false;
}

export interface ClassicalSearchMatches {
  releases: ClassicalSearchRelease[];
  works: ClassicalSearchWork[];
  composers: ClassicalSearchComposer[];
  performers: ClassicalSearchPerformer[];
  notes: ClassicalSearchNote[];
}

export function searchClassicalIndex(
  index: ClassicalSearchIndexResponse,
  rawQuery: string
): ClassicalSearchMatches {
  const q = rawQuery.trim();
  if (!q) {
    return {
      releases: [],
      works: [],
      composers: [],
      performers: [],
      notes: [],
    };
  }

  const releases = index.releases.filter((r) =>
    matchesTextOrAliases(q, [r.catalog_number, r.label, r.title], [])
  );

  const works = index.works.filter((w) =>
    matchesTextOrAliases(
      q,
      [
        w.title,
        w.original_title,
        w.nickname,
        w.composer_display_name,
        formatCatalogue(w.catalogue_system, w.catalogue_number),
      ],
      w.aliases
    )
  );

  const composers = index.composers.filter((c) =>
    matchesTextOrAliases(q, [c.display_name, c.canonical_name], c.aliases)
  );

  const performers = index.performers.filter((p) =>
    matchesTextOrAliases(q, [p.name], p.aliases)
  );

  const notes = index.notes.filter((n) =>
    matchesTextOrAliases(q, [n.snippet, n.work_title], [])
  );

  return { releases, works, composers, performers, notes };
}
