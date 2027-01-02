import type { NavEntry, NavEntryType, NavigationState, SearchHitDTO } from "./types";

export function createInitialNavState(): NavigationState {
  return { stack: [], nextNavId: 1 };
}

/**
 * Push a detail view onto the unified navigation stack with Pop-to-Existing
 * cycle prevention: if an entry with the same (type, id) already exists in the
 * stack, unwind back to that existing instance instead of creating a loop.
 */
export function navPush(
  state: NavigationState,
  type: NavEntryType,
  id: string,
  currentScrollY?: number
): { state: NavigationState; action: "pushed" | "popped-to-existing" | "noop"; top: NavEntry } {
  const existingIdx = state.stack.findIndex((e) => e.type === type && e.id === id);
  if (existingIdx !== -1) {
    if (existingIdx === state.stack.length - 1) {
      return { state, action: "noop", top: state.stack[existingIdx] };
    }
    const trimmed = state.stack.slice(0, existingIdx + 1);
    return {
      state: { ...state, stack: trimmed },
      action: "popped-to-existing",
      top: trimmed[trimmed.length - 1],
    };
  }

  const nextStack = state.stack.map((entry, idx) =>
    idx === state.stack.length - 1 && currentScrollY !== undefined
      ? { ...entry, scrollY: currentScrollY }
      : entry
  );
  const newEntry: NavEntry = { navId: state.nextNavId, type, id, scrollY: 0 };
  nextStack.push(newEntry);
  return {
    state: { stack: nextStack, nextNavId: state.nextNavId + 1 },
    action: "pushed",
    top: newEntry,
  };
}

/**
 * Replace the top entry (e.g., switching to a sibling recording or edition)
 * without growing stack depth. Still respects Pop-to-Existing if the target
 * already exists lower in the stack.
 */
export function navReplaceTop(
  state: NavigationState,
  type: NavEntryType,
  id: string
): NavigationState {
  if (state.stack.length === 0) {
    return navPush(state, type, id).state;
  }
  const existingIdx = state.stack.findIndex((e) => e.type === type && e.id === id);
  if (existingIdx !== -1) {
    return { ...state, stack: state.stack.slice(0, existingIdx + 1) };
  }
  const nextStack = state.stack.slice(0, -1);
  nextStack.push({ navId: state.nextNavId, type, id, scrollY: 0 });
  return { stack: nextStack, nextNavId: state.nextNavId + 1 };
}

export function navPop(state: NavigationState): NavigationState {
  if (state.stack.length === 0) return state;
  return { ...state, stack: state.stack.slice(0, -1) };
}

export function navClearAll(state: NavigationState): NavigationState {
  if (state.stack.length === 0) return state;
  return { ...state, stack: [] };
}

export function navTop(state: NavigationState): NavEntry | null {
  return state.stack.length > 0 ? state.stack[state.stack.length - 1] : null;
}

/**
 * Returns the clamped active slide indices to mount in an immersive horizontal
 * carousel (default radius=1 mounts at most 3 slides: current-1, current, current+1)
 * so 1,000+ albums/works never mount all DOM nodes at once.
 */
export function getWindowedIndices(current: number, total: number, radius = 1): number[] {
  if (total <= 0) return [];
  const safeCurrent = Math.max(0, Math.min(total - 1, Math.floor(current)));
  const start = Math.max(0, safeCurrent - radius);
  const end = Math.min(total - 1, safeCurrent + radius);
  const out: number[] = [];
  for (let i = start; i <= end; i++) {
    out.push(i);
  }
  return out;
}

export function formatCatalogueCode(
  system: string | null | undefined,
  number: string | null | undefined
): string {
  const s = (system ?? "").trim();
  const n = (number ?? "").trim();
  if (!s && !n) return "";
  if (!s) return n;
  if (!n) return s;
  return `${s} ${n}`;
}

/**
 * Resolves a live or synthetic /api/v1/search hit into the exact Mobile V5.3
 * detail layer target, respecting repertoire ("pop" vs "classical") and group.
 */
export function resolveSearchHitTarget(
  hit: SearchHitDTO
): { type: NavEntryType; id: string } | null {
  const nav = hit.nav ?? {};
  const isPop =
    hit.repertoire === "pop" ||
    hit.repertoire === "popular" ||
    nav.view === "pop";

  if (hit.group === "works") {
    const id = nav.work_id || hit.id;
    return id ? { type: "classical-work", id } : null;
  }

  if (hit.group === "albums" || hit.group === "catalogs") {
    if (isPop) {
      const id = nav.work_id || nav.album_id || nav.release_id || hit.id;
      return id ? { type: "pop-album", id } : null;
    }
    if (nav.work_id) {
      return { type: "classical-work", id: nav.work_id };
    }
    if (nav.artist_id) {
      return { type: "classical-composer", id: nav.artist_id };
    }
    return hit.id ? { type: "classical-work", id: hit.id } : null;
  }

  if (hit.group === "people") {
    if (isPop) {
      const id = nav.artist_id || hit.id;
      return id ? { type: "pop-artist", id } : null;
    }
    if (nav.performer_key) {
      return { type: "classical-performer", id: nav.performer_key };
    }
    if (nav.composer_id) {
      return { type: "classical-composer", id: nav.composer_id };
    }
    // Live /api/v1/search sets recording_id on classical performers, while composers only have artist_id.
    if (nav.artist_id && nav.recording_id) {
      return { type: "classical-performer", id: nav.artist_id };
    }
    if (nav.artist_id) {
      return { type: "classical-composer", id: nav.artist_id };
    }
    // Unbound classical performers have hit.id === "" and map to performer_key "name:<lower>".
    if (hit.title.trim()) {
      return { type: "classical-performer", id: `name:${hit.title.trim().toLowerCase()}` };
    }
    if (nav.work_id) {
      return { type: "classical-work", id: nav.work_id };
    }
    return null;
  }

  if (nav.album_id) return { type: "pop-album", id: nav.album_id };
  if (nav.work_id) return { type: isPop ? "pop-album" : "classical-work", id: nav.work_id };
  if (nav.artist_id) return { type: isPop ? "pop-artist" : "classical-composer", id: nav.artist_id };
  return null;
}

/**
 * Validates and builds query params for GET /api/v1/intake/search, which
 * strictly requires exactly one of: barcode, catno+label, or artist+title.
 */
export function buildIntakeSearchParams(input: {
  barcode?: string;
  catno?: string;
  label?: string;
  artist?: string;
  title?: string;
}): { params?: { barcode?: string; catno?: string; label?: string; artist?: string; title?: string }; error?: string } {
  const barcode = (input.barcode ?? "").trim();
  const catno = (input.catno ?? "").trim();
  const label = (input.label ?? "").trim();
  const artist = (input.artist ?? "").trim();
  const title = (input.title ?? "").trim();

  const hasBarcode = barcode !== "";
  const hasCatLabel = catno !== "" || label !== "";
  const hasArtistTitle = artist !== "" || title !== "";
  const modeCount = Number(hasBarcode) + Number(hasCatLabel) + Number(hasArtistTitle);

  if (modeCount === 0) {
    return { error: "请填写以下三组检索条件之一：条码、厂牌+目录编号，或艺人+专辑标题。" };
  }
  if (modeCount > 1) {
    return { error: "后端检索仅支持三选一：请仅保留「条码」、「厂牌+编号」或「艺人+标题」其中一组。" };
  }
  if (hasBarcode) {
    return { params: { barcode } };
  }
  if (hasCatLabel) {
    if (!catno || !label) {
      return { error: "按编号检索需同时填写厂牌（Label）与目录编号（CatNo）。" };
    }
    return { params: { catno, label } };
  }
  if (!artist || !title) {
    return { error: "按名称检索需同时填写艺人（Artist）与专辑标题（Title）。" };
  }
  return { params: { artist, title } };
}

/**
 * Strips [mm:ss.xx] LRC timestamps for clean reading when plain_text is absent.
 */
export function stripMobileLrcTimestamps(lrc: string): string {
  return lrc
    .split(/\r?\n/)
    .map((line) => line.replace(/^\s*(?:\[\d{1,2}:\d{2}(?:[.:]\d{1,3})?\]\s*)+/, ""))
    .join("\n")
    .trim();
}

/**
 * Picks a cold-start initial stage index in [0, total - 1]. Accepts an
 * optional rng in [0, 1) so unit tests remain fully deterministic.
 */
export function pickInitialStageIndex(
  total: number,
  rng: () => number = Math.random
): number {
  if (!Number.isFinite(total) || total <= 1) return 0;
  const raw = rng();
  const clamped = Number.isFinite(raw) ? Math.max(0, Math.min(0.9999999, raw)) : 0;
  return Math.max(0, Math.min(total - 1, Math.floor(clamped * total)));
}
