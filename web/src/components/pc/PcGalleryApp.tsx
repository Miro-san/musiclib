import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ApiMeta, DataSourceMode } from "../../types/collection";
import { ErrorBoundary } from "../ErrorBoundary.tsx";
import "../../styles/pc-tokens.css";
import "../../styles/pc-gallery.css";
import "../../styles/classical-hall.css";
import { ClassicalHallApp } from "../../classical/ClassicalHallApp.tsx";
import {
  registerClassicalCmdkSections,
  type ClassicalCmdkContext,
} from "../../classical/classicalCmdk.ts";
import { createMockClassicalDataSource } from "../../classical/classicalDataSource.ts";
import {
  EMPTY_CLASSICAL_SEARCH_INDEX,
  fetchClassicalSearchIndex,
} from "../../classical/classicalLiveApi.ts";
import type { ClassicalSearchIndexResponse } from "../../classical/api-types.ts";
import {
  resolveClassicalVisual,
  type ClassicalDatasetMode,
  type ClassicalGoldbergScale,
  type ClassicalVisualMode,
} from "../../classical/classicalModel.ts";
import { GalleryShell } from "./GalleryShell.tsx";
import { recentAlbumIds as getRecentAlbumIds, rememberPcView } from "./adapter/pcRecentViews.ts";
import { loadPcRecordAlbums } from "./adapter/pcRecordAdapter.ts";
import { useGalleryHistory } from "./hooks/useGalleryHistory.ts";
import { EMPTY_SCOPE_FILTERS } from "./hooks/galleryHistoryCore.ts";
import { EntityRowView } from "./record/EntityRowView.tsx";
import { RecordBooth } from "./record/RecordBooth.tsx";
import { RecordDetailOverlay } from "./record/RecordDetailOverlay.tsx";
import { RecordDetailView } from "./record/RecordDetailView.tsx";
import { RecordWallView } from "./record/RecordWallView.tsx";
import {
  SharedCoverFlight,
  type CoverFlightRequest,
} from "./record/SharedCoverFlight.tsx";
import { createDefaultRecordCmdkRegistry } from "./cmdk/sectionRegistry.ts";
import {
  buildCopyRevealSelector,
  resolveInitialDetailRevealSelector,
  scheduleCmdkReveal,
} from "./cmdk/revealTarget.ts";
import { PcCmdkPalette } from "./cmdk/PcCmdkPalette.tsx";
import {
  computeDecadeCounts,
  computeVisibleAlbums,
  hasActiveScopeFilters,
  matchesScopeFilters,
  resolveScopeFilterTransition,
} from "./record/recordWallModel.ts";
import { WallHeader } from "./record/WallHeader.tsx";
import type {
  GalleryHall,
  GalleryHistoryEntry,
  PcDetailOverlayState,
  PcMediaFormat,
  PcPreFilterSnapshot,
  PcRecordAlbum,
  PcScopeFilters,
  PcSortMode,
  PcSyntheticTier,
  PcThemePreset,
} from "./types.ts";

const THEME_BG: Record<PcThemePreset, string> = {
  "purple-ink": "#15131C",
  "warm-gallery": "#F4F1EA",
  "warm-charcoal": "#1C1B1A",
};

const CLASSICAL_BG_DAY = "#F4EFE4";
const CLASSICAL_BG_NIGHT = "#1A1815";

export type PcGalleryAppProps = {
  dataSource: DataSourceMode;
  backendMeta: ApiMeta | null;
  onDataSourceChange: (next: DataSourceMode) => void;
};

function snapshotInViewportWallRects(): Map<string, DOMRect> {
  const map = new Map<string, DOMRect>();
  if (typeof document === "undefined" || typeof window === "undefined") {
    return map;
  }
  document
    .querySelectorAll<HTMLElement>(".pc-album-card[data-album-id]")
    .forEach((el) => {
      const rect = el.getBoundingClientRect();
      if (
        rect.bottom > 0 &&
        rect.top < window.innerHeight &&
        rect.width > 0 &&
        rect.height > 0
      ) {
        const id = el.dataset.albumId;
        if (id) map.set(id, rect);
      }
    });
  return map;
}

/**
 * Top-level mount for `/pc` PC Gallery V4.0.
 * Keeps `<html>` background/theme-color/scrollbar-gutter synced only while mounted,
 * restoring legacy values cleanly on unmount so `/`, `/wall`, `/exhibit`, `/pop` stay untouched.
 */
export default function PcGalleryApp({
  dataSource,
  backendMeta,
  onDataSourceChange,
}: PcGalleryAppProps) {
  const [themePreset, setThemePreset] = useState<PcThemePreset>("purple-ink");
  const [classicalVisualMode, setClassicalVisualMode] =
    useState<ClassicalVisualMode>("auto");
  const [systemPrefersDark, setSystemPrefersDark] = useState<boolean>(() =>
    typeof window !== "undefined"
      ? window.matchMedia("(prefers-color-scheme: dark)").matches
      : false
  );
  const [classicalScale, setClassicalScale] =
    useState<ClassicalGoldbergScale>(2);
  const [classicalDataset, setClassicalDataset] =
    useState<ClassicalDatasetMode>("full");
  const [curtainClass, setCurtainClass] = useState<string>("");
  const [curtainActive, setCurtainActive] = useState(false);
  const classicalHighlightNonceRef = useRef(1);
  const curtainTimerRef = useRef<number | null>(null);
  const [syntheticTier, setSyntheticTier] =
    useState<PcSyntheticTier>("visual-12");
  const [albums, setAlbums] = useState<PcRecordAlbum[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const ready = !loading && error === null;
  const [selectedAlbumId, setSelectedAlbumId] = useState<string | null>(null);
  const [highlightedCopyId, setHighlightedCopyId] = useState<string | null>(
    null
  );
  const [revealRipCopyId, setRevealRipCopyId] = useState<string | null>(null);
  const [revealRipNonce, setRevealRipNonce] = useState(0);
  const [detailOverlay, setDetailOverlay] =
    useState<PcDetailOverlayState | null>(null);
  const [cmdkOpen, setCmdkOpen] = useState(false);
  const [recentAlbumIds, setRecentAlbumIds] = useState<string[]>([]);
  const [pendingRevealSelector, setPendingRevealSelector] = useState<
    string | null
  >(null);
  const [sort, setSort] = useState<PcSortMode>("added");
  const [filters, setFilters] = useState<PcScopeFilters>(EMPTY_SCOPE_FILTERS);
  const [pendingScrollY, setPendingScrollY] = useState<number | null>(null);
  const [activeFlight, setActiveFlight] = useState<CoverFlightRequest | null>(
    null
  );
  const [isCompactViewport, setIsCompactViewport] = useState<boolean>(() =>
    typeof window !== "undefined"
      ? window.matchMedia("(max-width: 1023px)").matches
      : false
  );

  const preFilterRef = useRef<PcPreFilterSnapshot | null>(null);
  const initialDetailRevealDoneRef = useRef(false);
  const flipSnapshotRef = useRef<Map<string, DOMRect>>(new Map());
  const flightSeqRef = useRef(1);
  const cmdkRegistry = useMemo(() => {
    const reg = createDefaultRecordCmdkRegistry();
    registerClassicalCmdkSections(reg);
    return reg;
  }, []);

  const classicalVisual = resolveClassicalVisual(
    classicalVisualMode,
    systemPrefersDark
  );

  const classicalDataSource = useMemo(
    () =>
      createMockClassicalDataSource({
        dataset: classicalDataset,
        scale: classicalScale,
      }),
    [classicalDataset, classicalScale]
  );

  const [liveClassicalSearchIndex, setLiveClassicalSearchIndex] =
    useState<ClassicalSearchIndexResponse | null>(null);

  const classicalSearchIndex = useMemo(
    () =>
      dataSource === "live"
        ? liveClassicalSearchIndex ?? EMPTY_CLASSICAL_SEARCH_INDEX
        : classicalDataSource.getSearchIndex(),
    [dataSource, liveClassicalSearchIndex, classicalDataSource]
  );

  useEffect(() => {
    if (typeof window === "undefined") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const sync = () => setSystemPrefersDark(mq.matches);
    sync();
    mq.addEventListener("change", sync);
    return () => mq.removeEventListener("change", sync);
  }, []);

  useEffect(() => {
    return () => {
      if (curtainTimerRef.current !== null) {
        window.clearTimeout(curtainTimerRef.current);
      }
    };
  }, []);

  const pushRecentAlbum = useCallback((albumId: string) => {
    if (dataSource === "live") rememberPcView(albumId);
    setRecentAlbumIds((prev) =>
      [albumId, ...prev.filter((id) => id !== albumId)].slice(0, 5)
    );
  }, [dataSource]);

  // Global ⌘K / Ctrl+K shortcut (0ms instant toggle).
  useEffect(() => {
    if (typeof window === "undefined") return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === "k"
      ) {
        event.preventDefault();
        if (ready) setCmdkOpen((cur) => !cur);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [ready]);

  const launchCoverFlight = useCallback(
    (album: PcRecordAlbum, fromRect: DOMRect | null, toSelector: string) => {
      if (!fromRect || fromRect.width <= 0 || fromRect.height <= 0) {
        setActiveFlight(null);
        return;
      }
      setActiveFlight({
        id: flightSeqRef.current++,
        album,
        fromRect: {
          left: fromRect.left,
          top: fromRect.top,
          width: fromRect.width,
          height: fromRect.height,
        },
        toSelector,
      });
    },
    []
  );

  const handleFlightComplete = useCallback((flightId: number) => {
    setActiveFlight((cur) => (cur?.id === flightId ? null : cur));
  }, []);

  // Track <1024px Plan B viewport reactively.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const mq = window.matchMedia("(max-width: 1023px)");
    const sync = () => {
      setIsCompactViewport(mq.matches);
      if (mq.matches) {
        setActiveFlight(null);
      }
    };
    sync();
    mq.addEventListener("change", sync);
    return () => mq.removeEventListener("change", sync);
  }, []);

  // Keep scrollbar gutter stable only while /pc is mounted (zero CLS 12 <-> 320).
  useEffect(() => {
    const html = document.documentElement;
    const prevGutter = html.style.scrollbarGutter;
    html.style.scrollbarGutter = "stable";
    return () => {
      html.style.scrollbarGutter = prevGutter;
    };
  }, []);

  const handleRestoreEntry = useCallback((entry: GalleryHistoryEntry) => {
    setActiveFlight(null);
    setRevealRipCopyId(null);
    setDetailOverlay(null);
    setSelectedAlbumId(entry.selectedAlbumId);
    setHighlightedCopyId(entry.highlightedCopyId);
    setSort(entry.sort);
    setFilters(entry.filters);
    preFilterRef.current = entry.preFilterSnapshot;
  }, []);

  const history = useGalleryHistory({
    getCurrentSnapshot: () => {
      const route = stateRef.current.route;
      const defaultLabel =
        stateRef.current.hall === "classical"
          ? route.type === "classical-composer"
            ? dataSource === "live"
              ? "作曲家"
              : classicalDataSource.getComposerWorks(route.artistId)?.composer
                  .display_name ||
                classicalDataSource.getComposerWorks(route.artistId)?.composer
                  .canonical_name ||
                "作曲家"
            : route.type === "classical-work"
              ? dataSource === "live"
                ? "作品"
                : classicalDataSource.getWorkDetail(route.workId)?.work.title ??
                  "作品"
              : "古典馆"
          : route.type === "wall"
            ? "唱片墙"
            : route.type === "artist" || route.type === "label"
              ? route.name
              : route.type === "detail"
                ? albums.find((a) => a.id === route.albumId)?.title ?? "详情"
                : "古典馆";
      return {
        label: defaultLabel,
        scrollY: typeof window !== "undefined" ? window.scrollY : 0,
        selectedAlbumId,
        highlightedCopyId,
        sort,
        filters,
        preFilterSnapshot: preFilterRef.current,
        focusSelector:
          stateRef.current.hall === "record" && selectedAlbumId
            ? `.pc-card-select[data-album-id="${CSS.escape(selectedAlbumId)}"]`
            : null,
      };
    },
    onRestoreEntry: handleRestoreEntry,
  });

  const stateRef = useRef({ hall: history.hall, route: history.route });
  stateRef.current.hall = history.hall;
  stateRef.current.route = history.route;

  // Lazily fetch live classical search index when ⌘K opens or Classical Hall is entered.
  useEffect(() => {
    if (dataSource !== "live" || liveClassicalSearchIndex !== null) return;
    if (!cmdkOpen && history.hall !== "classical") return;
    const controller = new AbortController();
    fetchClassicalSearchIndex(controller.signal)
      .then((res) => {
        if (!controller.signal.aborted) setLiveClassicalSearchIndex(res);
      })
      .catch(() => {
        // leave EMPTY_CLASSICAL_SEARCH_INDEX cleanly; /api/v1/search still works
      });
    return () => controller.abort();
  }, [dataSource, liveClassicalSearchIndex, cmdkOpen, history.hall]);

  // Deterministic post-commit scroll & focus restoration after popstate / back.
  useEffect(() => {
    if (!history.pendingRestore) return;
    const { scrollY, focusSelector } = history.pendingRestore;
    window.scrollTo({ top: scrollY, behavior: "instant" });
    if (focusSelector) {
      const el = document.querySelector<HTMLElement>(focusSelector);
      el?.focus({ preventScroll: true });
    }
    history.clearPendingRestore();
  }, [history.pendingRestore, history.clearPendingRestore]);

  // Post-commit scroll restoration after clearing scope filters.
  useEffect(() => {
    if (pendingScrollY === null) return;
    window.scrollTo({ top: pendingScrollY, behavior: "instant" });
    setPendingScrollY(null);
  }, [pendingScrollY]);

  useEffect(() => {
    if (initialDetailRevealDoneRef.current || !ready) return;
    initialDetailRevealDoneRef.current = true;
    const selector = resolveInitialDetailRevealSelector({
      ready,
      alreadyTriggered: false,
      isCompactViewport,
      hall: history.hall,
      route: history.route,
    });
    if (selector) {
      setPendingRevealSelector(selector);
    }
  }, [ready, isCompactViewport, history.hall, history.route]);

  // Desktop deep link `/pc?view=detail&album=xxx(&copy=yyy)`:
  // render wall + booth underneath and open the non-fullscreen detail overlay.
  useEffect(() => {
    if (!ready) return;
    if (
      !isCompactViewport &&
      history.hall === "record" &&
      history.route.type === "detail"
    ) {
      const target = history.route;
      if (albums.some((a) => a.id === target.albumId)) {
        setSelectedAlbumId(target.albumId);
        setDetailOverlay((cur) =>
          cur?.openedFromDeepLink &&
          cur.albumId === target.albumId &&
          cur.highlightCopyId === target.highlightCopyId
            ? cur
            : {
                albumId: target.albumId,
                highlightCopyId: target.highlightCopyId,
                revealRipCopyId: target.revealRipCopyId,
                openedFromDeepLink: true,
              }
        );
      }
      return;
    }
    if (isCompactViewport) {
      setDetailOverlay(null);
    }
  }, [ready, isCompactViewport, history.hall, history.route, albums]);

  useEffect(() => {
    if (!pendingRevealSelector) return;
    return scheduleCmdkReveal(pendingRevealSelector, () => setPendingRevealSelector(null));
  }, [pendingRevealSelector]);

  // Sync html background-color & meta theme-color ONLY while /pc is mounted.
  useEffect(() => {
    const html = document.documentElement;
    const prevBg = html.style.backgroundColor;
    const metaTheme = document.querySelector('meta[name="theme-color"]');
    const prevMeta = metaTheme?.getAttribute("content") ?? null;

    const activeBg =
      history.hall === "classical"
        ? classicalVisual === "A-night"
          ? CLASSICAL_BG_NIGHT
          : CLASSICAL_BG_DAY
        : THEME_BG[themePreset];
    html.style.backgroundColor = activeBg;
    if (metaTheme) {
      metaTheme.setAttribute("content", activeBg);
    }

    return () => {
      html.style.backgroundColor = prevBg;
      if (metaTheme && prevMeta !== null) {
        metaTheme.setAttribute("content", prevMeta);
      }
    };
  }, [history.hall, themePreset, classicalVisual]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    setAlbums([]);
    setRecentAlbumIds([]);
    setCmdkOpen(false);
    loadPcRecordAlbums({ dataSource, syntheticTier })
      .then((list) => {
        if (cancelled) return;
        setAlbums(list);
        setSelectedAlbumId((prev) => {
          if (prev && list.some((a) => a.id === prev)) return prev;
          const lastViewed = list.find((a) => a.factLabel === "上次看到这里");
          return lastViewed?.id ?? list[0]?.id ?? null;
        });
        setRecentAlbumIds(getRecentAlbumIds(list));
        setLoading(false);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setError((err instanceof Error && err.message) || "加载失败");
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [dataSource, syntheticTier]);

  const decadeStats = useMemo(() => computeDecadeCounts(albums), [albums]);

  const visibleAlbums = useMemo(
    () => computeVisibleAlbums(albums, sort, filters),
    [albums, sort, filters]
  );

  const captureWallFlipSnapshot = useCallback(() => {
    flipSnapshotRef.current = snapshotInViewportWallRects();
  }, []);

  const handleSortChange = useCallback(
    (nextSort: PcSortMode) => {
      if (nextSort === sort) return;
      captureWallFlipSnapshot();
      setSort(nextSort);
    },
    [sort, captureWallFlipSnapshot]
  );

  const applyScopeFilters = useCallback(
    (nextFilters: PcScopeFilters) => {
      captureWallFlipSnapshot();
      setHighlightedCopyId(null);
      setRevealRipCopyId(null);

      const res = resolveScopeFilterTransition({
        albums,
        currentFilters: filters,
        nextFilters,
        currentSort: sort,
        currentScrollY: typeof window !== "undefined" ? window.scrollY : 0,
        currentSelectedAlbumId: selectedAlbumId,
        preFilterSnapshot: preFilterRef.current,
      });

      preFilterRef.current = res.nextPreFilterSnapshot;
      setSort(res.nextSort);
      setFilters(res.nextFilters);
      setSelectedAlbumId(res.nextSelectedAlbumId);

      if (res.restoreScrollY !== null) {
        setPendingScrollY(res.restoreScrollY);
      } else if (res.resetScrollTop && typeof window !== "undefined") {
        window.scrollTo({ top: 0, behavior: "instant" });
      }
    },
    [albums, filters, sort, selectedAlbumId, captureWallFlipSnapshot]
  );

  const handleToggleMedia = useCallback(
    (media: PcMediaFormat) => {
      const exists = filters.media.includes(media);
      const nextMedia = exists
        ? filters.media.filter((m) => m !== media)
        : [...filters.media, media];
      applyScopeFilters({ media: nextMedia, decade: filters.decade });
    },
    [filters, applyScopeFilters]
  );

  const handleSelectDecade = useCallback(
    (decade: string | null) => {
      applyScopeFilters({ media: filters.media, decade });
    },
    [filters, applyScopeFilters]
  );

  const handleClearFilters = useCallback(() => {
    applyScopeFilters(EMPTY_SCOPE_FILTERS);
  }, [applyScopeFilters]);

  const handleSelectAlbumFromWall = useCallback(
    (albumId: string, fromCoverRect?: DOMRect | null) => {
      setHighlightedCopyId(null);
      setRevealRipCopyId(null);
      setSelectedAlbumId(albumId);
      pushRecentAlbum(albumId);
      if (!isCompactViewport && fromCoverRect) {
        const album = albums.find((a) => a.id === albumId);
        if (album) {
          launchCoverFlight(
            album,
            fromCoverRect,
            `.pc-booth-cover-frame[data-booth-cover-id="${CSS.escape(albumId)}"]`
          );
        }
      }
    },
    [albums, isCompactViewport, launchCoverFlight, pushRecentAlbum]
  );

  const currentRouteLabel = useCallback(() => {
    const r = history.route;
    if (history.hall === "classical") {
      if (r.type === "classical-composer") {
        return dataSource === "live"
          ? "作曲家"
          : classicalDataSource.getComposerWorks(r.artistId)?.composer
              .display_name ||
            classicalDataSource.getComposerWorks(r.artistId)?.composer
              .canonical_name ||
            "作曲家";
      }
      if (r.type === "classical-work") {
        return dataSource === "live"
          ? "作品"
          : classicalDataSource.getWorkDetail(r.workId)?.work.title ?? "作品";
      }
      return "古典馆";
    }
    if (r.type === "wall") return "唱片墙";
    if (r.type === "artist" || r.type === "label") return r.name;
    if (r.type === "detail") {
      return albums.find((a) => a.id === r.albumId)?.title ?? "详情";
    }
    return "古典馆";
  }, [history.hall, history.route, albums, classicalDataSource]);

  const handleOpenDetailOverlay = useCallback(
    (
      albumId: string,
      options?: {
        highlightCopyId?: string;
        revealRipCopyId?: string;
        revealRipNonce?: number;
        openedFromDeepLink?: boolean;
      }
    ) => {
      setActiveFlight(null);
      pushRecentAlbum(albumId);
      if (history.hall === "record" && history.route.type === "wall") {
        setSelectedAlbumId(albumId);
      }
      setDetailOverlay({
        albumId,
        highlightCopyId: options?.highlightCopyId,
        revealRipCopyId: options?.revealRipCopyId,
        revealRipNonce: options?.revealRipNonce,
        openedFromDeepLink: options?.openedFromDeepLink,
      });
    },
    [history.hall, history.route.type, pushRecentAlbum]
  );

  const handleCloseDetailOverlay = useCallback(() => {
    const shouldReplaceDeepLink =
      Boolean(detailOverlay?.openedFromDeepLink) ||
      (!isCompactViewport &&
        history.hall === "record" &&
        history.route.type === "detail");
    setDetailOverlay(null);
    if (shouldReplaceDeepLink) {
      history.replaceDetailWithWall();
    }
  }, [detailOverlay, isCompactViewport, history]);

  const handleOpenDetailFromBooth = useCallback(
    (album: PcRecordAlbum, highlightCopyId?: string) => {
      handleOpenDetailOverlay(album.id, { highlightCopyId });
    },
    [handleOpenDetailOverlay]
  );

  const handleCmdkOpenTarget = useCallback(
    (album: PcRecordAlbum, copyId?: string, revealRipPath?: boolean) => {
      setCmdkOpen(false);
      setActiveFlight(null);
      pushRecentAlbum(album.id);

      const fromLabel = currentRouteLabel();
      let nextRipNonce = revealRipNonce;

      if (revealRipPath && copyId) {
        nextRipNonce = revealRipNonce + 1;
        setRevealRipNonce((n) => n + 1);
      }

      if (isCompactViewport) {
        setSelectedAlbumId(album.id);
        setPendingRevealSelector(copyId ? buildCopyRevealSelector(copyId) : null);
        history.navigate(
          "record",
          {
            type: "detail",
            albumId: album.id,
            highlightCopyId: copyId,
            revealRipCopyId: revealRipPath && copyId ? copyId : undefined,
          },
          { label: fromLabel }
        );
        return;
      }

      // If desktop detail overlay is already open, switch its album/copy seamlessly.
      if (detailOverlay !== null) {
        setSelectedAlbumId(album.id);
        setHighlightedCopyId(copyId ?? null);
        setRevealRipCopyId(revealRipPath && copyId ? copyId : null);
        setDetailOverlay((cur) => ({
          albumId: album.id,
          highlightCopyId: copyId,
          revealRipCopyId: revealRipPath && copyId ? copyId : undefined,
          revealRipNonce: nextRipNonce,
          openedFromDeepLink: cur?.openedFromDeepLink,
        }));
        return;
      }

      const awayFromWall =
        history.hall !== "record" || history.route.type !== "wall";
      const outOfFilter =
        hasActiveScopeFilters(filters) && !matchesScopeFilters(album, filters);

      if (outOfFilter || awayFromWall) {
        const label = outOfFilter ? "原筛选唱片墙" : fromLabel;
        history.navigate("record", { type: "wall" }, { label });
        if (outOfFilter) {
          captureWallFlipSnapshot();
          preFilterRef.current = null;
          setFilters(EMPTY_SCOPE_FILTERS);
        }
      }

      setSelectedAlbumId(album.id);
      setHighlightedCopyId(copyId ?? null);
      setRevealRipCopyId(revealRipPath && copyId ? copyId : null);
      setPendingRevealSelector(
        `.pc-card-select[data-album-id="${CSS.escape(album.id)}"]`
      );
    },
    [
      pushRecentAlbum,
      currentRouteLabel,
      revealRipNonce,
      isCompactViewport,
      detailOverlay,
      history,
      filters,
      captureWallFlipSnapshot,
    ]
  );

  const handleCmdkOpenAlbum = useCallback(
    (album: PcRecordAlbum) => {
      handleCmdkOpenTarget(album, undefined, false);
    },
    [handleCmdkOpenTarget]
  );

  const handleCmdkOpenCopy = useCallback(
    (album: PcRecordAlbum, copyId: string, revealRipPath?: boolean) => {
      handleCmdkOpenTarget(album, copyId, revealRipPath);
    },
    [handleCmdkOpenTarget]
  );

  const handleCmdkOpenArtist = useCallback(
    (artistName: string, artistId?: string, firstAlbum?: PcRecordAlbum) => {
      setCmdkOpen(false);
      setDetailOverlay(null);
      setActiveFlight(null);
      const fromLabel = currentRouteLabel();
      history.navigate(
        "record",
        {
          type: "artist",
          artistId,
          name: artistName,
          activeAlbumId: firstAlbum?.id,
        },
        { label: fromLabel }
      );
    },
    [currentRouteLabel, history]
  );

  const handleCmdkApplyScopeFilters = useCallback(
    (nextFilters: PcScopeFilters) => {
      setCmdkOpen(false);
      setDetailOverlay(null);
      setActiveFlight(null);
      if (history.hall !== "record" || history.route.type !== "wall") {
        history.navigate(
          "record",
          { type: "wall" },
          { label: currentRouteLabel() }
        );
      }
      applyScopeFilters(nextFilters);
    },
    [history, currentRouteLabel, applyScopeFilters]
  );

  const handleSyntheticTierChange = useCallback(
    (nextTier: PcSyntheticTier) => {
      if (nextTier === syntheticTier) return;
      setDetailOverlay(null);
      setActiveFlight(null);
      flipSnapshotRef.current.clear();
      preFilterRef.current = null;
      setFilters(EMPTY_SCOPE_FILTERS);
      setSort("added");
      setHighlightedCopyId(null);
      setSyntheticTier(nextTier);
      if (history.hall !== "record" || history.route.type !== "wall") {
        history.navigate("record", { type: "wall" }, "唱片墙");
      } else if (typeof window !== "undefined") {
        window.scrollTo({ top: 0, behavior: "instant" });
      }
    },
    [syntheticTier, history]
  );

  const handleDataSourceChange = useCallback(
    (nextSource: DataSourceMode) => {
      if (nextSource === dataSource) return;
      setDetailOverlay(null);
      setActiveFlight(null);
      flipSnapshotRef.current.clear();
      preFilterRef.current = null;
      setFilters(EMPTY_SCOPE_FILTERS);
      setSort("added");
      setHighlightedCopyId(null);
      setLoading(true);
      onDataSourceChange(nextSource);
      if (history.hall !== "record" || history.route.type !== "wall") {
        history.navigate("record", { type: "wall" }, "唱片墙");
      }
    },
    [dataSource, onDataSourceChange, history]
  );

  const handleHallChange = useCallback(
    (nextHall: GalleryHall) => {
      if (nextHall === history.hall) return;
      setDetailOverlay(null);
      setActiveFlight(null);
      const fromLabel = currentRouteLabel();
      const targetClass =
        nextHall === "record" ? "to-record" : `to-${classicalVisual}`;
      setCurtainClass(targetClass);
      if (curtainTimerRef.current !== null) {
        window.clearTimeout(curtainTimerRef.current);
      }
      window.requestAnimationFrame(() => {
        setCurtainActive(true);
        curtainTimerRef.current = window.setTimeout(() => {
          history.navigate(nextHall, { type: "wall" }, fromLabel);
          window.requestAnimationFrame(() => setCurtainActive(false));
        }, 180);
      });
    },
    [history, currentRouteLabel, classicalVisual]
  );

  const handleClassicalOpenComposer = useCallback(
    (artistId: string, focusSelector?: string) => {
      setCmdkOpen(false);
      history.navigate(
        "classical",
        { type: "classical-composer", artistId },
        { label: currentRouteLabel(), focusSelector }
      );
    },
    [history, currentRouteLabel]
  );

  const handleClassicalOpenWork = useCallback(
    (
      workId: string,
      options?: {
        focusSelector?: string;
        expandRecordingId?: string;
        highlightReleaseId?: string;
      }
    ) => {
      setCmdkOpen(false);
      const nonce = options?.highlightReleaseId
        ? classicalHighlightNonceRef.current++
        : undefined;
      history.navigate(
        "classical",
        {
          type: "classical-work",
          workId,
          expandRecordingId: options?.expandRecordingId,
          highlightReleaseId: options?.highlightReleaseId,
          highlightNonce: nonce,
        },
        { label: currentRouteLabel(), focusSelector: options?.focusSelector }
      );
    },
    [history, currentRouteLabel]
  );

  const classicalCmdkContext = useMemo<ClassicalCmdkContext>(
    () => ({
      searchIndex: classicalSearchIndex,
      onOpenWork: (workId, opts) => handleClassicalOpenWork(workId, opts),
      onOpenComposer: (artistId) => handleClassicalOpenComposer(artistId),
    }),
    [
      classicalSearchIndex,
      handleClassicalOpenWork,
      handleClassicalOpenComposer,
    ]
  );

  const handleOpenDetailFromWall = useCallback(
    (albumId: string, focusSelector: string) => {
      setActiveFlight(null);
      pushRecentAlbum(albumId);
      setSelectedAlbumId(albumId);
      history.navigate(
        "record",
        { type: "detail", albumId },
        { label: "唱片墙", focusSelector }
      );
    },
    [history, pushRecentAlbum]
  );

  const handleOpenArtistFromWall = useCallback(
    (album: PcRecordAlbum, focusSelector: string) => {
      setActiveFlight(null);
      setSelectedAlbumId(album.id);
      history.navigate(
        "record",
        {
          type: "artist",
          artistId: album.artistId,
          name: album.artist,
          activeAlbumId: album.id,
        },
        { label: "唱片墙", focusSelector }
      );
    },
    [history]
  );

  const handleOpenArtistFromBooth = useCallback(
    (album: PcRecordAlbum, fromCoverRect: DOMRect | null) => {
      const focusSelector = `.pc-card-select[data-album-id="${CSS.escape(album.id)}"]`;
      setSelectedAlbumId(album.id);
      history.navigate(
        "record",
        {
          type: "artist",
          artistId: album.artistId,
          name: album.artist,
          activeAlbumId: album.id,
        },
        { label: "唱片墙", focusSelector }
      );
      launchCoverFlight(
        album,
        fromCoverRect,
        `[data-entity-cover-id="${CSS.escape(album.id)}"]`
      );
    },
    [history, launchCoverFlight]
  );

  const handleOpenLabelFromBooth = useCallback(
    (
      album: PcRecordAlbum,
      labelName: string,
      fromCoverRect: DOMRect | null
    ) => {
      const focusSelector = `.pc-card-select[data-album-id="${CSS.escape(album.id)}"]`;
      setSelectedAlbumId(album.id);
      history.navigate(
        "record",
        { type: "label", name: labelName, activeAlbumId: album.id },
        { label: "唱片墙", focusSelector }
      );
      launchCoverFlight(
        album,
        fromCoverRect,
        `[data-entity-cover-id="${CSS.escape(album.id)}"]`
      );
    },
    [history, launchCoverFlight]
  );

  const handleOpenDetailFromEntity = useCallback(
    (albumId: string, focusSelector: string) => {
      setActiveFlight(null);
      if (!isCompactViewport) {
        handleOpenDetailOverlay(albumId);
        return;
      }
      pushRecentAlbum(albumId);
      const fromLabel =
        history.route.type === "artist" || history.route.type === "label"
          ? history.route.name
          : "唱片墙";
      history.navigate(
        "record",
        { type: "detail", albumId },
        { label: fromLabel, focusSelector }
      );
    },
    [isCompactViewport, handleOpenDetailOverlay, history, pushRecentAlbum]
  );

  const handleOpenEntityFromEntity = useCallback(
    (
      next:
        | { type: "artist"; artistId?: string; name: string }
        | { type: "label"; name: string },
      focusSelector?: string
    ) => {
      setActiveFlight(null);
      const fromLabel =
        history.route.type === "artist" || history.route.type === "label"
          ? history.route.name
          : "唱片墙";
      history.navigate("record", next, { label: fromLabel, focusSelector });
    },
    [history]
  );

  const handleOpenArtistFromDetail = useCallback(
    (album: PcRecordAlbum) => {
      setActiveFlight(null);
      const wasDeepLink =
        Boolean(detailOverlay?.openedFromDeepLink) ||
        (!isCompactViewport &&
          history.hall === "record" &&
          history.route.type === "detail");
      setDetailOverlay(null);
      if (wasDeepLink) {
        history.replaceDetailWithWall();
      }
      history.navigate(
        "record",
        {
          type: "artist",
          artistId: album.artistId,
          name: album.artist,
          activeAlbumId: album.id,
        },
        wasDeepLink
          ? "唱片墙"
          : !isCompactViewport
            ? currentRouteLabel()
            : album.title
      );
    },
    [detailOverlay, history, isCompactViewport, currentRouteLabel]
  );

  const handleOpenLabelFromDetail = useCallback(
    (labelName: string) => {
      setActiveFlight(null);
      const wasDeepLink =
        Boolean(detailOverlay?.openedFromDeepLink) ||
        (!isCompactViewport &&
          history.hall === "record" &&
          history.route.type === "detail");
      const overlayAlbumTitle = detailOverlay
        ? albums.find((a) => a.id === detailOverlay.albumId)?.title
        : undefined;
      setDetailOverlay(null);
      if (wasDeepLink) {
        history.replaceDetailWithWall();
      }
      const route = history.route;
      const albumTitle =
        overlayAlbumTitle ??
        (route.type === "detail"
          ? albums.find((a) => a.id === route.albumId)?.title
          : undefined);
      history.navigate(
        "record",
        { type: "label", name: labelName },
        wasDeepLink
          ? "唱片墙"
          : !isCompactViewport
            ? currentRouteLabel()
            : albumTitle ?? "详情"
      );
    },
    [detailOverlay, history, albums, isCompactViewport, currentRouteLabel]
  );

  const currentRoute = history.route;
  const isDesktopDetailDeepLink =
    !isCompactViewport &&
    history.hall === "record" &&
    currentRoute.type === "detail";

  const showWall =
    ready &&
    history.hall === "record" &&
    (currentRoute.type === "wall" || isDesktopDetailDeepLink);

  const wallHeader = showWall ? (
    <WallHeader
      dataSource={dataSource}
      visibleCount={visibleAlbums.length}
      totalCount={decadeStats.total}
      decadeCounts={decadeStats.byDecade}
      sort={sort}
      filters={filters}
      onSortChange={handleSortChange}
      onToggleMedia={handleToggleMedia}
      onSelectDecade={handleSelectDecade}
      onClearFilters={handleClearFilters}
    />
  ) : undefined;

  const activeDetailAlbum =
    currentRoute.type === "detail"
      ? albums.find((a) => a.id === currentRoute.albumId) ?? null
      : null;

  const activeOverlayAlbum =
    !isCompactViewport && detailOverlay
      ? albums.find((a) => a.id === detailOverlay.albumId) ?? null
      : null;

  const activeBoothAlbum =
    visibleAlbums.find((a) => a.id === selectedAlbumId) ??
    visibleAlbums[0] ??
    null;

  const hideBoothCover = Boolean(
    activeFlight &&
      activeBoothAlbum &&
      activeFlight.album.id === activeBoothAlbum.id &&
      activeFlight.toSelector.includes("booth-cover-frame")
  );

  const entityFlightAlbumId =
    activeFlight && activeFlight.toSelector.includes("entity-cover-id")
      ? activeFlight.album.id
      : null;

  const boothNode =
    !isCompactViewport && activeBoothAlbum ? (
      <RecordBooth
        album={activeBoothAlbum}
        highlightCopyId={highlightedCopyId}
        revealRipCopyId={revealRipCopyId}
        revealRipNonce={revealRipNonce}
        hideCoverForFlight={hideBoothCover}
        onOpenDetail={handleOpenDetailFromBooth}
        onOpenArtist={handleOpenArtistFromBooth}
        onOpenLabel={handleOpenLabelFromBooth}
      />
    ) : undefined;

  const effectiveBackLabel = isDesktopDetailDeepLink
    ? null
    : history.backButtonLabel;

  return (
    <GalleryShell
      hall={history.hall}
      themePreset={themePreset}
      onThemePresetChange={setThemePreset}
      dataSource={dataSource}
      backendAvailable={backendMeta !== null}
      onDataSourceChange={handleDataSourceChange}
      syntheticTier={syntheticTier}
      onSyntheticTierChange={handleSyntheticTierChange}
      backButtonLabel={effectiveBackLabel}
      onBack={history.goBack}
      onHallChange={handleHallChange}
      onOpenCmdk={ready ? () => setCmdkOpen(true) : undefined}
      wallHeader={wallHeader}
      classicalVisual={classicalVisual}
      classicalVisualMode={classicalVisualMode}
      onClassicalVisualModeChange={setClassicalVisualMode}
      classicalScale={classicalScale}
      onClassicalScaleChange={(next) => {
        setClassicalScale(next);
        if (history.hall === "classical" && history.route.type !== "classical-work") {
          history.navigate("classical", { type: "classical-work", workId: "w-bwv988" }, { label: currentRouteLabel() });
        }
      }}
      classicalDataset={classicalDataset}
      onClassicalDatasetChange={(next) => {
        setClassicalDataset(next);
        if (history.hall === "classical" && history.route.type !== "wall") {
          history.navigate("classical", { type: "wall" }, { label: currentRouteLabel() });
        }
      }}
      hallCurtain={
        <div
          className={`ch-hall-curtain ${curtainClass}${curtainActive ? " is-active" : ""}`}
          aria-hidden="true"
        />
      }
      classicalStage={
        <ErrorBoundary
          scope="section"
          scopeLabel="PC 古典馆"
          appVersion={backendMeta?.version ?? "dev"}
          resetKey={`${history.hall}:${history.route.type}`}
          homeHref="/pc"
        >
          <ClassicalHallApp
            route={history.route}
            dataSource={classicalDataSource}
            mode={dataSource}
            onOpenComposer={handleClassicalOpenComposer}
            onOpenWork={handleClassicalOpenWork}
          />
        </ErrorBoundary>
      }
      globalOverlays={
        <ErrorBoundary
          scope="overlay"
          scopeLabel="命令面板 ⌘K"
          appVersion={backendMeta?.version ?? "dev"}
          resetKey={cmdkOpen ? "open" : "closed"}
          homeHref="/pc"
          onReset={() => setCmdkOpen(false)}
        >
          <PcCmdkPalette
            open={ready && cmdkOpen}
            hall={history.hall}
            dataSource={dataSource}
            albums={albums}
            recentAlbumIds={recentAlbumIds}
            filters={filters}
            registry={cmdkRegistry}
            classical={classicalCmdkContext}
            onClose={() => setCmdkOpen(false)}
            onOpenAlbum={handleCmdkOpenAlbum}
            onOpenCopy={handleCmdkOpenCopy}
            onOpenArtist={handleCmdkOpenArtist}
            onApplyScopeFilters={handleCmdkApplyScopeFilters}
            onToggleMedia={handleToggleMedia}
            onClearDecade={() => handleSelectDecade(null)}
            onClearFilters={handleClearFilters}
          />
        </ErrorBoundary>
      }
    >
      <ErrorBoundary
        scope="section"
        scopeLabel="PC 唱片馆主舞台"
        appVersion={backendMeta?.version ?? "dev"}
        resetKey={`${history.hall}:${currentRoute.type}`}
        homeHref="/pc"
      >
        {loading ? (
          <p className="pc-meta-mono" aria-live="polite">
            正在载入唱片馆…
          </p>
        ) : error !== null ? (
          <div role="alert">
            <p>唱片馆加载失败，请重新连接。</p>
            <p className="pc-meta-mono">{error}</p>
            <button type="button" className="pc-btn-secondary" onClick={() => window.location.reload()}>
              重新连接
            </button>
          </div>
        ) : currentRoute.type === "artist" || currentRoute.type === "label" ? (
          <EntityRowView
            allAlbums={albums}
            route={currentRoute}
            activeFlightAlbumId={entityFlightAlbumId}
            onOpenDetail={handleOpenDetailFromEntity}
            onOpenEntity={handleOpenEntityFromEntity}
          />
        ) : currentRoute.type === "detail" && isCompactViewport ? (
          <RecordDetailView
            album={activeDetailAlbum}
            dataSource={dataSource}
            highlightCopyId={currentRoute.highlightCopyId}
            revealRipCopyId={currentRoute.revealRipCopyId}
            revealRipNonce={revealRipNonce}
            onOpenArtist={handleOpenArtistFromDetail}
            onOpenLabel={handleOpenLabelFromDetail}
          />
        ) : (
          <RecordWallView
            booth={boothNode}
            visibleAlbums={visibleAlbums}
            hasActiveFilters={hasActiveScopeFilters(filters)}
            sort={sort}
            selectedAlbumId={selectedAlbumId}
            isCompactViewport={isCompactViewport}
            overlayOpen={activeOverlayAlbum !== null}
            flipSnapshotRef={flipSnapshotRef}
            onSelectAlbum={handleSelectAlbumFromWall}
            onOpenOverlay={handleOpenDetailOverlay}
            onOpenDetail={handleOpenDetailFromWall}
            onOpenArtist={handleOpenArtistFromWall}
            onClearFilters={handleClearFilters}
          />
        )}
      </ErrorBoundary>

      <SharedCoverFlight
        flight={activeFlight}
        onComplete={handleFlightComplete}
      />

      <ErrorBoundary
        scope="overlay"
        scopeLabel="唱片详情覆层"
        appVersion={backendMeta?.version ?? "dev"}
        resetKey={detailOverlay?.albumId ?? "closed"}
        homeHref="/pc"
        onReset={handleCloseDetailOverlay}
      >
        <RecordDetailOverlay
          album={activeOverlayAlbum}
          dataSource={dataSource}
          highlightCopyId={detailOverlay?.highlightCopyId}
          revealRipCopyId={detailOverlay?.revealRipCopyId}
          revealRipNonce={detailOverlay?.revealRipNonce ?? revealRipNonce}
          cmdkOpen={ready && cmdkOpen}
          onClose={handleCloseDetailOverlay}
          onOpenArtist={handleOpenArtistFromDetail}
          onOpenLabel={handleOpenLabelFromDetail}
        />
      </ErrorBoundary>
    </GalleryShell>
  );
}
