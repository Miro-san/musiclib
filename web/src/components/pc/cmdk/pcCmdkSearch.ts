import { appendCoverThumbWidth } from "../../../lib/coverThumb.ts";
import type { CmdkResultItem, PcRecordAlbum } from "../types.ts";
import type { ResolvedCmdkSection } from "./sectionRegistry.ts";

export type PcSearchHitDTO = {
  id: string;
  group: "works" | "albums" | "people" | "catalogs";
  repertoire: string;
  title: string;
  subtitle?: string;
  matched_field: string;
  cover_url: string | null;
  nav: Record<string, string>;
};

export type PcSearchResponseDTO = {
  query: string;
  mode: "empty" | "fts5_trigram" | "like_fallback";
  limit: number;
  works: PcSearchHitDTO[];
  albums: PcSearchHitDTO[];
  people: PcSearchHitDTO[];
  catalogs: PcSearchHitDTO[];
};

export type PcSearchNavigationContext = {
  albums: PcRecordAlbum[];
  onOpenAlbum: (album: PcRecordAlbum) => void;
  onOpenCopy: (
    album: PcRecordAlbum,
    copyId: string,
    revealRipPath?: boolean
  ) => void;
  onOpenArtist: (
    artistName: string,
    artistId?: string,
    firstAlbum?: PcRecordAlbum
  ) => void;
  onOpenClassicalWork: (
    workId: string,
    opts?: {
      expandRecordingId?: string;
      highlightReleaseId?: string;
    }
  ) => void;
  onOpenClassicalComposer: (artistId: string) => void;
};

export type PcCmdkSearchState =
  | { status: "idle"; query: string }
  | { status: "loading"; query: string }
  | { status: "ok"; query: string; response: PcSearchResponseDTO }
  | { status: "fallback"; query: string; error: string };

export type PcCmdkSearchControllerOptions = {
  fetchFn?: typeof fetch;
  debounceMs?: number;
  limit?: number;
  onStateChange: (state: PcCmdkSearchState) => void;
};

export type PcCmdkSearchController = {
  schedule: (rawQuery: string) => void;
  cancel: () => void;
};

function isAbortError(err: unknown): boolean {
  return (
    (err instanceof Error && err.name === "AbortError") ||
    (typeof DOMException !== "undefined" &&
      err instanceof DOMException &&
      err.name === "AbortError")
  );
}

/**
 * Debounced (default 180ms) `/api/v1/search` controller with AbortController
 * cancellation and monotonic sequence guarding against out-of-order responses.
 */
export function createPcCmdkSearchController(
  opts: PcCmdkSearchControllerOptions
): PcCmdkSearchController {
  const fetchFn = opts.fetchFn ?? fetch;
  const debounceMs = opts.debounceMs ?? 180;
  const limit = opts.limit ?? 8;

  let timer: ReturnType<typeof setTimeout> | null = null;
  let activeAbort: AbortController | null = null;
  let seq = 0;

  const cancel = () => {
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
    if (activeAbort !== null) {
      activeAbort.abort();
      activeAbort = null;
    }
    seq += 1;
  };

  const schedule = (rawQuery: string) => {
    cancel();
    const q = rawQuery.trim();
    if (!q) {
      opts.onStateChange({ status: "idle", query: "" });
      return;
    }

    const requestSeq = seq;
    opts.onStateChange({ status: "loading", query: q });

    timer = setTimeout(() => {
      timer = null;
      const controller = new AbortController();
      activeAbort = controller;
      const url = `/api/v1/search?q=${encodeURIComponent(q)}&limit=${limit}`;

      Promise.resolve()
        .then(() =>
          fetchFn(url, {
            headers: { Accept: "application/json" },
            signal: controller.signal,
          })
        )
        .then(async (res) => {
          if (requestSeq !== seq) return;
          if (!res.ok) {
            opts.onStateChange({
              status: "fallback",
              query: q,
              error: `HTTP ${res.status}`,
            });
            return;
          }
          const data = (await res.json()) as PcSearchResponseDTO;
          if (requestSeq !== seq) return;
          if (
            !data ||
            !Array.isArray(data.works) ||
            !Array.isArray(data.albums) ||
            !Array.isArray(data.people) ||
            !Array.isArray(data.catalogs)
          ) {
            opts.onStateChange({
              status: "fallback",
              query: q,
              error: "invalid search payload",
            });
            return;
          }
          opts.onStateChange({ status: "ok", query: q, response: data });
        })
        .catch((err: unknown) => {
          if (requestSeq !== seq || isAbortError(err)) return;
          opts.onStateChange({
            status: "fallback",
            query: q,
            error: err instanceof Error ? err.message : "network error",
          });
        })
        .finally(() => {
          if (activeAbort === controller) {
            activeAbort = null;
          }
        });
    }, debounceMs);
  };

  return { schedule, cancel };
}

function isPopRepertoire(hit: PcSearchHitDTO): boolean {
  const nav = hit.nav ?? {};
  return (
    hit.repertoire === "pop" ||
    hit.repertoire === "popular" ||
    nav.view === "pop"
  );
}

function findPopAlbum(
  albums: PcRecordAlbum[],
  workId?: string,
  releaseId?: string
): PcRecordAlbum | undefined {
  if (workId) {
    const byWork = albums.find((a) => a.id === workId || a.workId === workId);
    if (byWork) return byWork;
  }
  if (releaseId) {
    return albums.find((a) => a.copies.some((c) => c.releaseId === releaseId));
  }
  return undefined;
}

function findFirstArtistAlbum(
  albums: PcRecordAlbum[],
  artistId?: string,
  name?: string
): PcRecordAlbum | undefined {
  if (artistId) {
    const byId = albums.find((a) => a.artistId === artistId);
    if (byId) return byId;
  }
  const lowered = (name ?? "").trim().toLowerCase();
  if (lowered) {
    return albums.find((a) => a.artist.trim().toLowerCase() === lowered);
  }
  return undefined;
}

export type ResolvedSearchHitAction = {
  actionLabel: string;
  onSelect: () => void;
};

/**
 * Resolves a single `/api/v1/search` hit into its cross-hall navigation action.
 * Pop albums map by `nav.work_id` first and fall back to matching `release_id`
 * across copies. Classical hits route into Classical Hall views directly.
 */
export function resolvePcSearchHitAction(
  hit: PcSearchHitDTO,
  ctx: PcSearchNavigationContext
): ResolvedSearchHitAction | null {
  const nav = hit.nav ?? {};
  const pop = isPopRepertoire(hit);

  if (hit.group === "works") {
    const workId = nav.work_id || hit.id;
    if (!workId) return null;
    return {
      actionLabel: "打开作品 ↵",
      onSelect: () => ctx.onOpenClassicalWork(workId),
    };
  }

  if (hit.group === "albums") {
    if (pop) {
      const releaseId = nav.release_id || hit.id;
      const album = findPopAlbum(ctx.albums, nav.work_id, releaseId);
      if (!album) return null;
      return {
        actionLabel: "打开专辑 ↵",
        onSelect: () => ctx.onOpenAlbum(album),
      };
    }
    const workId = nav.work_id || hit.id;
    if (!workId) return null;
    return {
      actionLabel: "打开作品 ↵",
      onSelect: () =>
        ctx.onOpenClassicalWork(workId, {
          expandRecordingId: nav.recording_id || undefined,
          highlightReleaseId: (nav.release_id || hit.id) || undefined,
        }),
    };
  }

  if (hit.group === "people") {
    if (pop) {
      const artistId = nav.artist_id || hit.id || undefined;
      const firstAlbum = findFirstArtistAlbum(ctx.albums, artistId, hit.title);
      return {
        actionLabel: "查看艺人 ↵",
        onSelect: () => ctx.onOpenArtist(hit.title, artistId, firstAlbum),
      };
    }
    if (nav.recording_id && nav.work_id) {
      return {
        actionLabel: "打开作品 ↵",
        onSelect: () =>
          ctx.onOpenClassicalWork(nav.work_id, {
            expandRecordingId: nav.recording_id,
          }),
      };
    }
    if (nav.artist_id) {
      return {
        actionLabel: "查看作品 ↵",
        onSelect: () => ctx.onOpenClassicalComposer(nav.artist_id),
      };
    }
    if (nav.work_id) {
      return {
        actionLabel: "打开作品 ↵",
        onSelect: () => ctx.onOpenClassicalWork(nav.work_id),
      };
    }
    return null;
  }

  if (hit.group === "catalogs") {
    if (pop) {
      const releaseId = nav.release_id || hit.id;
      const album = findPopAlbum(ctx.albums, nav.work_id, releaseId);
      if (!album) return null;
      const copy = album.copies.find((c) => c.releaseId === releaseId);
      if (copy) {
        return {
          actionLabel: "定位藏品 ↵",
          onSelect: () => ctx.onOpenCopy(album, copy.copyId, false),
        };
      }
      return {
        actionLabel: "打开专辑 ↵",
        onSelect: () => ctx.onOpenAlbum(album),
      };
    }
    const workId = nav.work_id || hit.id;
    if (!workId) return null;
    return {
      actionLabel: "定位发行 ↵",
      onSelect: () =>
        ctx.onOpenClassicalWork(workId, {
          expandRecordingId: nav.recording_id || undefined,
          highlightReleaseId: nav.release_id || undefined,
        }),
    };
  }

  return null;
}

const FTS_GROUP_META: ReadonlyArray<{
  key: "works" | "albums" | "people" | "catalogs";
  id: string;
  title: string;
  cap: number;
}> = [
  { key: "works", id: "fts-works", title: "古典作品", cap: 5 },
  { key: "albums", id: "fts-albums", title: "专辑", cap: 5 },
  { key: "people", id: "fts-people", title: "艺人 / 作曲家 / 演奏家", cap: 5 },
  { key: "catalogs", id: "fts-catalogs", title: "厂牌 / 目录号", cap: 5 },
];

/**
 * Converts a live `/api/v1/search` response into grouped PC ⌘K sections.
 * Applies `?w=300` strictly to backend gallery cover / hero thumbnails.
 */
export function buildUnifiedFtsSections(
  resp: PcSearchResponseDTO,
  ctx: PcSearchNavigationContext,
  expandedSections: Readonly<Record<string, boolean>> = {}
): ResolvedCmdkSection[] {
  const sections: ResolvedCmdkSection[] = [];
  for (const meta of FTS_GROUP_META) {
    const rawHits = resp[meta.key] ?? [];
    const items: CmdkResultItem[] = [];
    for (let i = 0; i < rawHits.length; i += 1) {
      const hit = rawHits[i];
      const action = resolvePcSearchHitAction(hit, ctx);
      if (!action) continue;
      const rightMeta = hit.repertoire === "classical" ? "古典" : "流行";
      items.push({
        id: `${meta.id}-${hit.id || hit.title}-${i}`,
        title: hit.title,
        subtitle: hit.subtitle || undefined,
        monoSubtitle: hit.group === "catalogs",
        rightMeta,
        coverUrl: appendCoverThumbWidth(hit.cover_url ?? undefined, 300),
        actionLabel: action.actionLabel,
        onSelect: action.onSelect,
      });
    }
    if (items.length === 0) continue;
    const expanded = Boolean(expandedSections[meta.id]);
    const visibleItems = expanded ? items : items.slice(0, meta.cap);
    sections.push({
      id: meta.id,
      title: meta.title,
      totalCount: items.length,
      visibleItems,
      hasMore: !expanded && items.length > meta.cap,
    });
  }
  return sections;
}
