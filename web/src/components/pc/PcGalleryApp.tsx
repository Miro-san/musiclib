import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ApiMeta, DataSourceMode } from "../../types/collection";
import "../../styles/pc-tokens.css";
import "../../styles/pc-gallery.css";
import { GalleryShell } from "./GalleryShell.tsx";
import { loadPcRecordAlbums } from "./adapter/pcRecordAdapter.ts";
import { useGalleryHistory } from "./hooks/useGalleryHistory.ts";
import { EMPTY_SCOPE_FILTERS } from "./hooks/galleryHistoryCore.ts";
import { EntityRowView } from "./record/EntityRowView.tsx";
import { RecordBooth } from "./record/RecordBooth.tsx";
import { RecordDetailView } from "./record/RecordDetailView.tsx";
import { RecordWallView } from "./record/RecordWallView.tsx";
import {
  SharedCoverFlight,
  type CoverFlightRequest,
} from "./record/SharedCoverFlight.tsx";
import { createDefaultRecordCmdkRegistry } from "./cmdk/sectionRegistry.ts";
import { PcCmdkPalette } from "./cmdk/PcCmdkPalette.tsx";
import {
  computeDecadeCounts,
  computeVisibleAlbums,
  hasActiveScopeFilters,
  matchesScopeFilters,
} from "./record/recordWallModel.ts";
import { WallHeader } from "./record/WallHeader.tsx";
import type {
  GalleryHall,
  GalleryHistoryEntry,
  PcMediaFormat,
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

const CLASSICAL_BG = "#F4EFE4";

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
  const [cmdkOpen, setCmdkOpen] = useState(false);
  const [recentAlbumIds, setRecentAlbumIds] = useState<string[]>([]);
  const [pendingRevealAlbumId, setPendingRevealAlbumId] = useState<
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

  const preFilterRef = useRef<{ sort: PcSortMode; scrollY: number } | null>(
    null
  );
  const flipSnapshotRef = useRef<Map<string, DOMRect>>(new Map());
  const flightSeqRef = useRef(1);
  const cmdkRegistry = useMemo(() => createDefaultRecordCmdkRegistry(), []);

  const pushRecentAlbum = useCallback((albumId: string) => {
    setRecentAlbumIds((prev) =>
      [albumId, ...prev.filter((id) => id !== albumId)].slice(0, 5)
    );
  }, []);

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
        route.type === "wall"
          ? "唱片墙"
          : route.type === "artist" || route.type === "label"
            ? route.name
            : albums.find((a) => a.id === route.albumId)?.title ?? "详情";
      return {
        label: defaultLabel,
        scrollY: typeof window !== "undefined" ? window.scrollY : 0,
        selectedAlbumId,
        highlightedCopyId,
        sort,
        filters,
        preFilterSnapshot: preFilterRef.current,
        focusSelector: selectedAlbumId
          ? `.pc-card-select[data-album-id="${CSS.escape(selectedAlbumId)}"]`
          : null,
      };
    },
    onRestoreEntry: handleRestoreEntry,
  });

  const stateRef = useRef({ route: history.route });
  stateRef.current.route = history.route;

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

  // Post-commit scroll-into-view & focus after ⌘K direct jump to a wall album/copy.
  // Defer focus to the next macrotask so a closing Enter keypress/keyup cannot
  // immediately click the newly focused wall card button and wipe highlight/path state.
  useEffect(() => {
    if (!pendingRevealAlbumId) return;
    const targetId = pendingRevealAlbumId;
    setPendingRevealAlbumId(null);

    const timer = window.setTimeout(() => {
      const selector = `.pc-card-select[data-album-id="${CSS.escape(targetId)}"]`;
      const el = document.querySelector<HTMLElement>(selector);
      if (el) {
        const chrome = document.querySelector<HTMLElement>(".pc-chrome-l1");
        const chromeH = chrome ? chrome.getBoundingClientRect().height : 98;
        const rect = el.getBoundingClientRect();
        const targetY = Math.max(0, window.scrollY + rect.top - chromeH - 20);
        window.scrollTo({ top: targetY, behavior: "instant" });
        el.focus({ preventScroll: true });
      }
    }, 0);

    return () => window.clearTimeout(timer);
  }, [pendingRevealAlbumId]);

  // Sync html background-color & meta theme-color ONLY while /pc is mounted.
  useEffect(() => {
    const html = document.documentElement;
    const prevBg = html.style.backgroundColor;
    const metaTheme = document.querySelector('meta[name="theme-color"]');
    const prevMeta = metaTheme?.getAttribute("content") ?? null;

    const activeBg =
      history.hall === "classical" ? CLASSICAL_BG : THEME_BG[themePreset];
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
  }, [history.hall, themePreset]);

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
        setRecentAlbumIds(() => {
          const viewed = list
            .filter((a) => Boolean(a.lastViewedAt))
            .sort((a, b) =>
              (b.lastViewedAt ?? "").localeCompare(a.lastViewedAt ?? "")
            )
            .map((a) => a.id);
          const seeded = [...viewed];
          for (const a of list) {
            if (seeded.length >= 5) break;
            if (!seeded.includes(a.id)) seeded.push(a.id);
          }
          return seeded.slice(0, 5);
        });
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
      const wasFiltered = hasActiveScopeFilters(filters);
      const willBeFiltered = hasActiveScopeFilters(nextFilters);

      captureWallFlipSnapshot();

      if (!wasFiltered && willBeFiltered) {
        preFilterRef.current = {
          sort,
          scrollY: typeof window !== "undefined" ? window.scrollY : 0,
        };
      }

      setHighlightedCopyId(null);
      setRevealRipCopyId(null);

      if (wasFiltered && !willBeFiltered) {
        const snap = preFilterRef.current;
        preFilterRef.current = null;
        const restoreSort = snap?.sort ?? sort;
        const restoreY = snap?.scrollY ?? 0;
        setSort(restoreSort);
        setFilters(EMPTY_SCOPE_FILTERS);
        setPendingScrollY(restoreY);
        return;
      }

      setFilters(nextFilters);
      if (willBeFiltered) {
        const nextList = computeVisibleAlbums(albums, sort, nextFilters);
        setSelectedAlbumId(nextList[0]?.id ?? null);
        if (typeof window !== "undefined") {
          window.scrollTo({ top: 0, behavior: "instant" });
        }
      }
    },
    [albums, filters, sort, captureWallFlipSnapshot]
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
    if (history.hall === "classical") return "古典馆";
    const r = history.route;
    if (r.type === "wall") return "唱片墙";
    if (r.type === "artist" || r.type === "label") return r.name;
    return albums.find((a) => a.id === r.albumId)?.title ?? "详情";
  }, [history.hall, history.route, albums]);

  const handleCmdkOpenTarget = useCallback(
    (album: PcRecordAlbum, copyId?: string, revealRipPath?: boolean) => {
      setCmdkOpen(false);
      setActiveFlight(null);
      pushRecentAlbum(album.id);

      const fromLabel = currentRouteLabel();

      if (isCompactViewport) {
        setSelectedAlbumId(album.id);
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
      setPendingRevealAlbumId(album.id);
    },
    [
      pushRecentAlbum,
      currentRouteLabel,
      isCompactViewport,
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
      setActiveFlight(null);
      const fromLabel =
        history.hall === "record"
          ? history.route.type === "wall"
            ? "唱片墙"
            : history.route.type === "artist" || history.route.type === "label"
              ? history.route.name
              : "唱片馆"
          : "古典馆";
      history.navigate(nextHall, { type: "wall" }, fromLabel);
    },
    [history]
  );

  const handleOpenDetailFromWall = useCallback(
    (albumId: string, focusSelector: string) => {
      setActiveFlight(null);
      setSelectedAlbumId(albumId);
      history.navigate(
        "record",
        { type: "detail", albumId },
        { label: "唱片墙", focusSelector }
      );
    },
    [history]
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
    [history]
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
      history.navigate(
        "record",
        {
          type: "artist",
          artistId: album.artistId,
          name: album.artist,
          activeAlbumId: album.id,
        },
        album.title
      );
    },
    [history]
  );

  const handleOpenLabelFromDetail = useCallback(
    (labelName: string) => {
      setActiveFlight(null);
      const route = history.route;
      const albumTitle =
        route.type === "detail"
          ? albums.find((a) => a.id === route.albumId)?.title
          : undefined;
      history.navigate(
        "record",
        { type: "label", name: labelName },
        albumTitle ?? "详情"
      );
    },
    [history, albums]
  );

  const wallHeader =
    ready && history.hall === "record" && history.route.type === "wall" ? (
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

  const currentRoute = history.route;
  const activeDetailAlbum =
    currentRoute.type === "detail"
      ? albums.find((a) => a.id === currentRoute.albumId) ?? null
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
        hideCoverForFlight={hideBoothCover}
        onOpenArtist={handleOpenArtistFromBooth}
        onOpenLabel={handleOpenLabelFromBooth}
      />
    ) : undefined;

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
      backButtonLabel={history.backButtonLabel}
      onBack={history.goBack}
      onHallChange={handleHallChange}
      onOpenCmdk={ready ? () => setCmdkOpen(true) : undefined}
      wallHeader={wallHeader}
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
      ) : currentRoute.type === "detail" ? (
        <RecordDetailView
          album={activeDetailAlbum}
          highlightCopyId={currentRoute.highlightCopyId}
          revealRipCopyId={currentRoute.revealRipCopyId}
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
          flipSnapshotRef={flipSnapshotRef}
          onSelectAlbum={handleSelectAlbumFromWall}
          onOpenDetail={handleOpenDetailFromWall}
          onOpenArtist={handleOpenArtistFromWall}
          onClearFilters={handleClearFilters}
        />
      )}

      <SharedCoverFlight
        flight={activeFlight}
        onComplete={handleFlightComplete}
      />

      <PcCmdkPalette
        open={ready && cmdkOpen}
        hall={history.hall}
        albums={albums}
        recentAlbumIds={recentAlbumIds}
        filters={filters}
        registry={cmdkRegistry}
        onClose={() => setCmdkOpen(false)}
        onOpenAlbum={handleCmdkOpenAlbum}
        onOpenCopy={handleCmdkOpenCopy}
        onOpenArtist={handleCmdkOpenArtist}
        onApplyScopeFilters={handleCmdkApplyScopeFilters}
        onToggleMedia={handleToggleMedia}
        onClearDecade={() => handleSelectDecade(null)}
        onClearFilters={handleClearFilters}
      />
    </GalleryShell>
  );
}
