import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import "./mobile.css";
import type {
  ApiPopAlbum,
  ApiPopArtist,
  ApiPopTodayResponse,
  ClassicalComposerSummary,
  ClassicalPerformerSummaryDTO,
  ClassicalTabIndex,
  ClassicalUncataloguedReleaseDTO,
  ClassicalWorkSummaryDTO,
  MobileAppProps,
  MobileTheme,
  MobileViewId,
  NavEntry,
  NavEntryType,
  PopTabIndex,
  TodayCurationCard,
} from "./types";
import {
  buildAdaptivePalette,
  CLASSICAL_PALETTE,
  DECADE_DATA,
  getDecadePalette,
  POP_NEUTRAL_PALETTE,
} from "./palettes";
import {
  createInitialNavState,
  formatCatalogueCode,
  navClearAll,
  navPop,
  navPush,
  navTop,
  pickInitialStageIndex,
} from "./navigation";
import { isAlbumPendingRip } from "./copyStatus";
import { normalizeUncataloguedClassicalReleases } from "./artistDetail";
import { mobileApi } from "./api";
import { LobbyScreen } from "./components/LobbyScreen";
import { PopHallScreen } from "./components/PopHallScreen";
import { ClassicalHallScreen } from "./components/ClassicalHallScreen";
import { DetailLayer } from "./components/DetailLayers";
import { BottomOverlays } from "./components/Overlays";
import { ErrorBoundary } from "../components/ErrorBoundary";
import {
  formatAcquiredYM,
  getAlbumAcquiredRaw,
  getAlbumDigitalStatus,
  getAlbumFormatSummary,
  getAlbumPrimaryLabel,
} from "./components/shared";
import { resolveDisplayName } from "./artistFallback";

const THEME_STORAGE_KEY = "musiclib_mobile_v5_theme";
const SILK_FADE_MS = 680;
const DETAIL_EXIT_MS = 190;
const TOAST_EXIT_MS = 220;

interface AmbientLayerData {
  shellBg: string;
  silk1: string;
  silk2: string;
}

interface AmbientState {
  baseSlot: 0 | 1;
  incomingSlot: 0 | 1 | null;
  fading: boolean;
  key: string;
  layers: [AmbientLayerData, AmbientLayerData];
}

function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return false;
  }
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export default function MobileGalleryApp({
  dataSource,
  backendMeta,
  onRetryBackend,
}: MobileAppProps) {
  const [theme, setTheme] = useState<MobileTheme>(() => {
    try {
      const saved = window.localStorage.getItem(THEME_STORAGE_KEY);
      if (saved === "day" || saved === "night") return saved;
    } catch {
      // ignore storage errors
    }
    return "day";
  });

  const [view, setView] = useState<MobileViewId>("lobby");
  const [visitedViews, setVisitedViews] = useState<Record<MobileViewId, boolean>>({
    lobby: true,
    pop: false,
    classical: false,
  });
  const [popTab, setPopTab] = useState<PopTabIndex>(0);
  const [classicalTab, setClassicalTab] = useState<ClassicalTabIndex>(0);
  const [popOnlyPendingRip, setPopOnlyPendingRip] = useState(false);

  // Separate stage indices: Pop Hall NEVER mutates Lobby todayIdx
  const [todayIdx, setTodayIdx] = useState(0);
  const [popAlbumIdx, setPopAlbumIdx] = useState(0);
  const [classicalWorkIdx, setClassicalWorkIdx] = useState(0);
  const [popJumpToken, setPopJumpToken] = useState(0);
  const [classicalJumpToken, setClassicalJumpToken] = useState(0);
  const [popActiveDecade, setPopActiveDecade] = useState<string>(DECADE_DATA[0].decade);
  const popColdPickedRef = useRef(false);
  const classicalColdPickedRef = useRef(false);

  // Unified NavigationController stack + exit animation state
  const [navState, setNavState] = useState(createInitialNavState);
  const activeDetail = navTop(navState);
  const [renderedDetail, setRenderedDetail] = useState<NavEntry | null>(activeDetail);
  const [detailExiting, setDetailExiting] = useState(false);
  const detailExitTimerRef = useRef<number | null>(null);
  const skipDetailExitRef = useRef(false);

  // Loaded data
  const [popToday, setPopToday] = useState<ApiPopTodayResponse | null>(null);
  const [popAlbums, setPopAlbums] = useState<ApiPopAlbum[]>([]);
  const [popArtists, setPopArtists] = useState<ApiPopArtist[]>([]);
  const [classicalWorks, setClassicalWorks] = useState<ClassicalWorkSummaryDTO[]>([]);
  const [classicalComposers, setClassicalComposers] = useState<ClassicalComposerSummary[]>([]);
  const [classicalPerformers, setClassicalPerformers] = useState<ClassicalPerformerSummaryDTO[]>([]);
  const [classicalUncatalogued, setClassicalUncatalogued] = useState<ClassicalUncataloguedReleaseDTO[]>([]);
  const [classicalRecordingsTotal, setClassicalRecordingsTotal] = useState(0);
  const [loading, setLoading] = useState(true);

  // Toast with smooth enter/exit transition
  const [toastText, setToastText] = useState<string>("");
  const [toastVisible, setToastVisible] = useState(false);
  const toastTimer = useRef<number | null>(null);
  const toastClearTimer = useRef<number | null>(null);
  const mountedRef = useRef(true);
  const loadSeqRef = useRef(0);
  const historyDepthRef = useRef(0);
  const suppressPopRef = useRef(0);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (toastTimer.current !== null) {
        window.clearTimeout(toastTimer.current);
        toastTimer.current = null;
      }
      if (toastClearTimer.current !== null) {
        window.clearTimeout(toastClearTimer.current);
        toastClearTimer.current = null;
      }
      if (detailExitTimerRef.current !== null) {
        window.clearTimeout(detailExitTimerRef.current);
        detailExitTimerRef.current = null;
      }
    };
  }, []);

  // Track visited views for keep-alive (prevents cover re-decode flicker on hall switches)
  useEffect(() => {
    setVisitedViews((prev) => (prev[view] ? prev : { ...prev, [view]: true }));
  }, [view]);

  // Keep detail mounted briefly during vertical exit transition (swipe-back skips vertical exit)
  useEffect(() => {
    if (activeDetail) {
      if (detailExitTimerRef.current !== null) {
        window.clearTimeout(detailExitTimerRef.current);
        detailExitTimerRef.current = null;
      }
      skipDetailExitRef.current = false;
      setDetailExiting(false);
      setRenderedDetail(activeDetail);
      return;
    }

    if (!renderedDetail) return;

    if (skipDetailExitRef.current || prefersReducedMotion()) {
      skipDetailExitRef.current = false;
      setDetailExiting(false);
      setRenderedDetail(null);
      return;
    }

    setDetailExiting(true);
    detailExitTimerRef.current = window.setTimeout(() => {
      detailExitTimerRef.current = null;
      if (mountedRef.current) {
        setDetailExiting(false);
        setRenderedDetail(null);
      }
    }, DETAIL_EXIT_MS);
  }, [activeDetail, renderedDetail]);

  const showToast = useCallback((msg: string) => {
    if (!mountedRef.current) return;
    if (toastTimer.current !== null) window.clearTimeout(toastTimer.current);
    if (toastClearTimer.current !== null) window.clearTimeout(toastClearTimer.current);
    setToastText(msg);
    setToastVisible(true);
    toastTimer.current = window.setTimeout(() => {
      if (!mountedRef.current) return;
      setToastVisible(false);
      toastClearTimer.current = window.setTimeout(() => {
        if (mountedRef.current) setToastText("");
      }, TOAST_EXIT_MS);
    }, 2100);
  }, []);

  const loadAll = useCallback(async () => {
    const seq = ++loadSeqRef.current;
    setLoading(true);
    try {
      const [todayRes, albumsRes, artistsRes, worksRes, compRes, perfRes] =
        await Promise.all([
          mobileApi.getPopToday(dataSource),
          mobileApi.listPopAlbums(dataSource, { view: "summary" }),
          mobileApi.listPopArtists(dataSource),
          mobileApi.listClassicalWorks(dataSource),
          mobileApi.listClassicalComposers(dataSource),
          mobileApi.listClassicalPerformers(dataSource),
        ]);
      if (!mountedRef.current || seq !== loadSeqRef.current) return;
      setPopToday(todayRes);
      setPopAlbums(albumsRes.albums);
      setPopArtists(artistsRes.artists);
      setClassicalWorks(worksRes.works);
      setClassicalComposers(compRes.composers);
      setClassicalRecordingsTotal(compRes.summary.recording_count);
      setClassicalUncatalogued(
        normalizeUncataloguedClassicalReleases(compRes.uncatalogued_releases)
      );
      setClassicalPerformers(perfRes.performers);
    } catch (err) {
      if (!mountedRef.current || seq !== loadSeqRef.current) return;
      showToast(err instanceof Error ? `载入失败：${err.message}` : "载入馆藏失败");
    } finally {
      if (mountedRef.current && seq === loadSeqRef.current) {
        setLoading(false);
      }
    }
  }, [dataSource, showToast]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const pendingRipCount = useMemo(
    () => popAlbums.filter(isAlbumPendingRip).length,
    [popAlbums]
  );

  const visiblePopAlbums = useMemo(
    () => (popOnlyPendingRip ? popAlbums.filter(isAlbumPendingRip) : popAlbums),
    [popAlbums, popOnlyPendingRip]
  );

  // Clamp popAlbumIdx cleanly when filter shrinks visible list
  useEffect(() => {
    if (visiblePopAlbums.length === 0) {
      if (popAlbumIdx !== 0) setPopAlbumIdx(0);
    } else if (popAlbumIdx >= visiblePopAlbums.length) {
      setPopAlbumIdx(visiblePopAlbums.length - 1);
    }
  }, [visiblePopAlbums.length, popAlbumIdx]);

  // Auto-reset pending-rip filter if real data reload leaves zero pending-rip discs
  useEffect(() => {
    if (popOnlyPendingRip && pendingRipCount === 0 && !loading) {
      setPopOnlyPendingRip(false);
    }
  }, [popOnlyPendingRip, pendingRipCount, loading]);

  const enterPopHall = useCallback(
    (initialTab: PopTabIndex = 0) => {
      if (!popColdPickedRef.current && visiblePopAlbums.length > 0) {
        popColdPickedRef.current = true;
        setPopAlbumIdx(pickInitialStageIndex(visiblePopAlbums.length));
      }
      setPopTab(initialTab);
      setView("pop");
    },
    [visiblePopAlbums.length]
  );

  const enterClassicalHall = useCallback(
    (initialTab: ClassicalTabIndex = 0) => {
      if (!classicalColdPickedRef.current && classicalWorks.length > 0) {
        classicalColdPickedRef.current = true;
        setClassicalWorkIdx(pickInitialStageIndex(classicalWorks.length));
      }
      setClassicalTab(initialTab);
      setView("classical");
    },
    [classicalWorks.length]
  );

  // If user navigated straight into a hall while initial data was still loading,
  // pick its cold-start random item once data arrives.
  useEffect(() => {
    if (view === "pop" && !popColdPickedRef.current && visiblePopAlbums.length > 0) {
      popColdPickedRef.current = true;
      setPopAlbumIdx(pickInitialStageIndex(visiblePopAlbums.length));
    } else if (
      view === "classical" &&
      !classicalColdPickedRef.current &&
      classicalWorks.length > 0
    ) {
      classicalColdPickedRef.current = true;
      setClassicalWorkIdx(pickInitialStageIndex(classicalWorks.length));
    }
  }, [view, visiblePopAlbums.length, classicalWorks.length]);

  const handleToggleTheme = () => {
    setTheme((prev) => {
      const next: MobileTheme = prev === "day" ? "night" : "day";
      try {
        window.localStorage.setItem(THEME_STORAGE_KEY, next);
      } catch {
        // ignore
      }
      return next;
    });
  };

  // Sync browser back button with unified NavigationController without orphan history entries
  useEffect(() => {
    const onPopState = () => {
      if (suppressPopRef.current > 0) {
        suppressPopRef.current -= 1;
        return;
      }
      if (historyDepthRef.current > 0) {
        historyDepthRef.current -= 1;
      }
      setNavState((prev) => (prev.stack.length > 0 ? navPop(prev) : prev));
    };
    window.addEventListener("popstate", onPopState);
    return () => window.removeEventListener("popstate", onPopState);
  }, []);

  const handleOpenDetail = useCallback(
    (type: NavEntryType, id: string, currentScrollY?: number) => {
      setNavState((prev) => {
        const res = navPush(prev, type, id, currentScrollY);
        if (res.action === "pushed") {
          try {
            window.history.pushState({ mlNavId: res.top.navId }, "");
            historyDepthRef.current += 1;
          } catch {
            // ignore in restricted environments
          }
        } else if (res.action === "popped-to-existing") {
          const dropped = prev.stack.length - res.state.stack.length;
          if (dropped > 0 && historyDepthRef.current >= dropped) {
            historyDepthRef.current -= dropped;
            suppressPopRef.current += 1;
            try {
              window.history.go(-dropped);
            } catch {
              suppressPopRef.current = Math.max(0, suppressPopRef.current - 1);
            }
          }
        }
        return res.state;
      });
    },
    []
  );

  const handlePopDetail = useCallback((fromSwipe = false) => {
    if (fromSwipe) {
      skipDetailExitRef.current = true;
    }
    if (historyDepthRef.current > 0) {
      try {
        window.history.back();
        return;
      } catch {
        // fall back to local stack pop
      }
    }
    setNavState((prev) => navPop(prev));
  }, []);

  const handleClearDetail = useCallback(() => {
    const depth = historyDepthRef.current;
    historyDepthRef.current = 0;
    setNavState((prev) => navClearAll(prev));
    if (depth > 0) {
      suppressPopRef.current += 1;
      try {
        window.history.go(-depth);
      } catch {
        suppressPopRef.current = Math.max(0, suppressPopRef.current - 1);
      }
    }
  }, []);

  // Build Lobby Today Curation cards with honest metadata
  const todayCards = useMemo<TodayCurationCard[]>(() => {
    const cards: TodayCurationCard[] = [];
    const albumById = new Map(popAlbums.map((a) => [a.id, a]));

    const buildPopCard = (
      id: string,
      kind: TodayCurationCard["kind"],
      tag: string,
      al: ApiPopAlbum | undefined,
      fallback: { work_id: string; title: string; artist_name: string; year?: number; meta?: string }
    ): TodayCurationCard => ({
      id,
      kind,
      hall: "pop",
      tag,
      title: al?.title ?? fallback.title,
      subtitle: al?.artist_display ?? fallback.artist_name,
      meta: fallback.meta ?? "",
      year: (al?.first_release_year ?? fallback.year) ? String(al?.first_release_year ?? fallback.year) : undefined,
      label: al ? getAlbumPrimaryLabel(al) || undefined : undefined,
      formatSummary: al ? getAlbumFormatSummary(al) || undefined : undefined,
      acquiredText: al ? formatAcquiredYM(getAlbumAcquiredRaw(al)) || undefined : undefined,
      digitalStatus: al ? getAlbumDigitalStatus(al) : "none",
      blurb: al?.archive?.liner_notes?.trim() || undefined,
      coverUrl: al?.cover_url ?? null,
      dominantRgb: al?.dominant_rgb ?? null,
      targetType: "pop-album",
      targetId: fallback.work_id,
    });

    if (popToday) {
      for (const item of popToday.on_this_day.slice(0, 2)) {
        cards.push(
          buildPopCard(`otd-${item.work_id}`, "on_this_day", "历史上的今天", albumById.get(item.work_id), {
            work_id: item.work_id,
            title: item.title,
            artist_name: item.artist_name,
            year: item.release_year,
            meta: `${item.release_year} 年发行`,
          })
        );
      }
      for (const item of popToday.long_unplayed.slice(0, 2)) {
        cards.push(
          buildPopCard(
            `unp-${item.work_id}`,
            "long_unplayed",
            `${item.days_unviewed} 天未翻`,
            albumById.get(item.work_id),
            {
              work_id: item.work_id,
              title: item.title,
              artist_name: item.artist_name,
              meta: `已有 ${item.days_unviewed} 天未翻看`,
            }
          )
        );
      }
    }

    if (classicalWorks.length > 0) {
      const topWork = classicalWorks[0];
      const cat = formatCatalogueCode(topWork.catalogue_system, topWork.catalogue_number);
      const rep = topWork.representative_recording;
      const repText = rep
        ? `代表录音：${rep.performers.map((p) => p.name).join(" · ") || "未署名"}${rep.recording_year_start ? ` (${rep.recording_year_start})` : ""}`
        : undefined;
      cards.push({
        id: `cl-pick-${topWork.work_id}`,
        kind: "classical_pick",
        hall: "classical",
        tag: "古典精选",
        title: topWork.title,
        subtitle: resolveDisplayName(topWork.composer_display_name, topWork.composer_canonical_name, "作曲家"),
        meta: cat || `${topWork.recording_count} 录音`,
        year: topWork.composition_year_text || undefined,
        label: cat || undefined,
        formatSummary: `${topWork.recording_count} 录音`,
        digitalStatus: "none",
        blurb: repText,
        coverUrl: topWork.cover_url,
        dominantRgb: null,
        targetType: "classical-work",
        targetId: topWork.work_id,
      });
    }

    if (cards.length === 0 && popAlbums.length > 0) {
      const first = popAlbums[0];
      cards.push(
        buildPopCard(`pop-first-${first.id}`, "on_this_day", "馆藏精选", first, {
          work_id: first.id,
          title: first.title,
          artist_name: first.artist_display,
          year: first.first_release_year ?? undefined,
        })
      );
    }

    return cards;
  }, [popToday, popAlbums, classicalWorks]);

  // V5.4 4-Layer Palette Ownership: strictly derived from active topmost identity
  const activePalette = useMemo(() => {
    if (activeDetail) {
      if (
        activeDetail.type === "classical-work" ||
        activeDetail.type === "classical-composer" ||
        activeDetail.type === "classical-performer"
      ) {
        return CLASSICAL_PALETTE[theme];
      }
      if (activeDetail.type === "pop-album") {
        const alb = popAlbums.find((a) => a.id === activeDetail.id);
        return buildAdaptivePalette(alb?.dominant_rgb)[theme];
      }
      if (activeDetail.type === "pop-artist") {
        const rep = popAlbums.find((a) => a.primary_artist_id === activeDetail.id);
        const artistFallbackRgb = popArtists
          .find((a) => a.artist_id === activeDetail.id)
          ?.works?.find((w) => (w.dominant_rgb ?? "").trim())?.dominant_rgb;
        return buildAdaptivePalette(rep?.dominant_rgb ?? artistFallbackRgb)[theme];
      }
    }

    if (view === "classical") {
      return CLASSICAL_PALETTE[theme];
    }

    if (view === "pop") {
      if (popTab === 2) {
        return getDecadePalette(popActiveDecade)[theme];
      }
      if (popTab === 1 || popTab === 3) {
        return POP_NEUTRAL_PALETTE[theme];
      }
      const curAlbum = visiblePopAlbums[popAlbumIdx];
      return buildAdaptivePalette(curAlbum?.dominant_rgb)[theme];
    }

    const card = todayCards[todayIdx];
    if (card?.hall === "classical") return CLASSICAL_PALETTE[theme];
    return buildAdaptivePalette(card?.dominantRgb)[theme];
  }, [
    activeDetail,
    view,
    popTab,
    popActiveDecade,
    popAlbums,
    popArtists,
    visiblePopAlbums,
    popAlbumIdx,
    todayCards,
    todayIdx,
    theme,
  ]);

  useEffect(() => {
    const metaTheme = document.querySelector('meta[name="theme-color"]');
    if (metaTheme) {
      metaTheme.setAttribute("content", activePalette.bg);
    }
  }, [activePalette.bg]);

  // Painter's Algorithm A/B Dual-Buffer Silk (zero flash):
  // Base layer stays at opacity: 1 / z-index: 1 underneath while incoming layer
  // fades from opacity: 0 -> 1 at z-index: 2, then swaps role silently on finish.
  const ambientKey = `${activePalette.shellBg}|${activePalette.silk1}|${activePalette.silk2}`;
  const [ambientState, setAmbientState] = useState<AmbientState>(() => {
    const initial: AmbientLayerData = {
      shellBg: activePalette.shellBg,
      silk1: activePalette.silk1,
      silk2: activePalette.silk2,
    };
    return {
      baseSlot: 0,
      incomingSlot: null,
      fading: false,
      key: ambientKey,
      layers: [initial, initial],
    };
  });

  useEffect(() => {
    let raf1 = 0;
    let raf2 = 0;
    let finishTimer: number | null = null;

    const nextLayer: AmbientLayerData = {
      shellBg: activePalette.shellBg,
      silk1: activePalette.silk1,
      silk2: activePalette.silk2,
    };

    if (ambientState.key === ambientKey) return;

    if (prefersReducedMotion()) {
      setAmbientState((prev) => {
        const nextSlot: 0 | 1 = prev.baseSlot === 0 ? 1 : 0;
        const layers: [AmbientLayerData, AmbientLayerData] = [prev.layers[0], prev.layers[1]];
        layers[nextSlot] = nextLayer;
        return {
          baseSlot: nextSlot,
          incomingSlot: null,
          fading: false,
          key: ambientKey,
          layers,
        };
      });
      return;
    }

    const nextSlot: 0 | 1 = ambientState.baseSlot === 0 ? 1 : 0;
    setAmbientState((prev) => {
      const layers: [AmbientLayerData, AmbientLayerData] = [prev.layers[0], prev.layers[1]];
      layers[nextSlot] = nextLayer;
      return {
        baseSlot: prev.baseSlot,
        incomingSlot: nextSlot,
        fading: false,
        key: ambientKey,
        layers,
      };
    });

    raf1 = window.requestAnimationFrame(() => {
      raf2 = window.requestAnimationFrame(() => {
        if (!mountedRef.current) return;
        setAmbientState((prev) =>
          prev.incomingSlot === nextSlot && prev.key === ambientKey
            ? { ...prev, fading: true }
            : prev
        );
        finishTimer = window.setTimeout(() => {
          if (!mountedRef.current) return;
          setAmbientState((prev) =>
            prev.incomingSlot === nextSlot && prev.key === ambientKey
              ? {
                  ...prev,
                  baseSlot: nextSlot,
                  incomingSlot: null,
                  fading: false,
                }
              : prev
          );
        }, SILK_FADE_MS);
      });
    });

    return () => {
      if (raf1) window.cancelAnimationFrame(raf1);
      if (raf2) window.cancelAnimationFrame(raf2);
      if (finishTimer !== null) window.clearTimeout(finishTimer);
    };
  }, [ambientKey, activePalette.shellBg, activePalette.silk1, activePalette.silk2]);

  const rootStyle = {
    "--bg-base": activePalette.bg,
    "--shell-bg": activePalette.shellBg,
    "--silk-1": activePalette.silk1,
    "--silk-2": activePalette.silk2,
    "--scrim-bottom": activePalette.scrimBottom,
    "--accent": activePalette.accent,
    "--accent-soft": activePalette.accentSoft,
    "--accent-glow": activePalette.accentGlow,
    "--hero-grad": activePalette.heroGrad,
  } as React.CSSProperties;

  const showNavigatorOrb =
    !activeDetail &&
    ((view === "pop" && popTab === 0 && visiblePopAlbums.length > 0) ||
      (view === "classical" && classicalTab === 0 && classicalWorks.length > 0));

  const dataSourceLabel =
    dataSource === "live"
      ? `真实账本 · ${backendMeta?.intake_enabled ? "可入库" : backendMeta?.gallery_writable ? "轻量可写" : "只读"}`
      : "合成示范样本 · 只读";

  const hideShellBehindDetail = Boolean(activeDetail) && !detailExiting;

  return (
    <div
      className="ml-mobile-root"
      data-mobile-theme={theme}
      style={rootStyle}
    >
      {/* Painter's Algorithm A/B Dual-Buffer Animated Silk Ambient Canvas */}
      <div className="ml-ambient" aria-hidden="true">
        {([0, 1] as const).map((slot) => {
          const layer = ambientState.layers[slot];
          const isBase = ambientState.baseSlot === slot;
          const isIncoming = ambientState.incomingSlot === slot;
          const cls = [
            "ml-ambient-layer",
            isBase ? "is-base" : "",
            isIncoming ? "is-incoming" : "",
            isIncoming && ambientState.fading ? "is-fading" : "",
          ]
            .filter(Boolean)
            .join(" ");
          return (
            <div
              key={slot}
              className={cls}
              style={
                {
                  "--layer-shell-bg": layer.shellBg,
                  "--layer-silk-1": layer.silk1,
                  "--layer-silk-2": layer.silk2,
                } as React.CSSProperties
              }
            >
              <div className="ml-ambient-silk-wrap">
                <div className="ml-silk ml-silk-1" />
                <div className="ml-silk ml-silk-2" />
              </div>
            </div>
          );
        })}
      </div>

      {/* Main Viewport (fades out cleanly while detail layer is elevated to prevent text bleed) */}
      <main className={`ml-shell ${hideShellBehindDetail ? "is-behind-detail" : ""}`}>
        <ErrorBoundary
          scope="section"
          scopeLabel={
            view === "lobby"
              ? "移动馆大堂"
              : view === "pop"
                ? "移动流行馆"
                : "移动古典馆"
          }
          appVersion={backendMeta?.version ?? "dev"}
          resetKey={`${view}:${popTab}:${classicalTab}`}
          homeHref="/m"
        >
          {loading ? (
            <div className="ml-empty-stage">
              <div className="ml-empty-rule" />
              <div className="ml-empty-sub">正在载入移动唱片馆…</div>
            </div>
          ) : (
            <div className="ml-view-stage">
              {visitedViews.lobby && (
                <div
                  className={`ml-view-pane ${view === "lobby" ? "is-active" : ""}`}
                  aria-hidden={view !== "lobby"}
                >
                  <LobbyScreen
                    isActive={view === "lobby" && !activeDetail}
                    theme={theme}
                    onToggleTheme={handleToggleTheme}
                    dataSourceLabel={dataSourceLabel}
                    isSynthetic={dataSource === "synthetic"}
                    onRetryBackend={
                      onRetryBackend
                        ? async () => {
                            const ok = await onRetryBackend();
                            showToast(ok ? "已连接真实账本" : "仍未检测到本地服务，请确认 musiclib serve 已启动");
                          }
                        : undefined
                    }
                    todayCards={todayCards}
                    todayIdx={todayIdx}
                    onTodayIdxChange={setTodayIdx}
                    popTotal={popAlbums.length}
                    popArtistsTotal={popArtists.length}
                    classicalWorksTotal={classicalWorks.length}
                    classicalRecordingsTotal={classicalRecordingsTotal}
                    recentPop={popAlbums}
                    recentClassical={classicalWorks}
                    onEnterPop={() => enterPopHall(0)}
                    onEnterPopRecent={() => enterPopHall(3)}
                    onEnterClassical={() => enterClassicalHall(0)}
                    onOpenDetail={(type, id) => handleOpenDetail(type, id)}
                    onToast={showToast}
                  />
                </div>
              )}

              {visitedViews.pop && (
                <div
                  className={`ml-view-pane ${view === "pop" ? "is-active" : ""}`}
                  aria-hidden={view !== "pop"}
                >
                  <PopHallScreen
                    isActive={view === "pop" && !activeDetail}
                    mode={dataSource}
                    theme={theme}
                    onToggleTheme={handleToggleTheme}
                    activeTab={popTab}
                    onTabChange={setPopTab}
                    albums={visiblePopAlbums}
                    allAlbums={popAlbums}
                    pendingRipCount={pendingRipCount}
                    onlyPendingRip={popOnlyPendingRip}
                    onToggleOnlyPendingRip={() => {
                      setPopOnlyPendingRip((v) => !v);
                      setPopAlbumIdx(0);
                    }}
                    artists={popArtists}
                    currentAlbumIdx={popAlbumIdx}
                    jumpToken={popJumpToken}
                    onCurrentAlbumIdxChange={setPopAlbumIdx}
                    onActiveDecadeChange={setPopActiveDecade}
                    onOpenDetail={(type, id) => handleOpenDetail(type, id)}
                    onToast={showToast}
                  />
                </div>
              )}

              {visitedViews.classical && (
                <div
                  className={`ml-view-pane ${view === "classical" ? "is-active" : ""}`}
                  aria-hidden={view !== "classical"}
                >
                  <ClassicalHallScreen
                    isActive={view === "classical" && !activeDetail}
                    theme={theme}
                    onToggleTheme={handleToggleTheme}
                    activeTab={classicalTab}
                    onTabChange={setClassicalTab}
                    works={classicalWorks}
                    composers={classicalComposers}
                    performers={classicalPerformers}
                    uncataloguedReleases={classicalUncatalogued}
                    currentWorkIdx={classicalWorkIdx}
                    jumpToken={classicalJumpToken}
                    onCurrentWorkIdxChange={setClassicalWorkIdx}
                    onOpenDetail={(type, id) => handleOpenDetail(type, id)}
                  />
                </div>
              )}
            </div>
          )}
        </ErrorBoundary>
      </main>

      {/* Quiet synthetic mode indicator when inside Pop/Classical halls */}
      {dataSource === "synthetic" && view !== "lobby" && !activeDetail && (
        <button
          type="button"
          onClick={() => {
            if (onRetryBackend) {
              void onRetryBackend().then((ok) =>
                showToast(ok ? "已连接真实账本" : "仍未检测到本地服务，请确认 musiclib serve 已启动")
              );
            }
          }}
          style={{
            position: "fixed",
            left: "50%",
            bottom: "calc(var(--safe-b, var(--safe-bottom)) + 74px)",
            transform: "translateX(-50%)",
            zIndex: 35,
            border: "0.5px solid var(--hairline-strong)",
            background: "var(--glass)",
            backdropFilter: "blur(14px)",
            WebkitBackdropFilter: "blur(14px)",
            color: "var(--text-2)",
            fontSize: 11,
            padding: "4px 10px",
            borderRadius: 999,
            cursor: onRetryBackend ? "pointer" : "default",
          }}
        >
          演示样本{onRetryBackend ? " · 点此重连" : ""}
        </button>
      )}

      {/* Bottom 3-part Dock & Sheets (hidden while inside an elevated detail layer) */}
      {!activeDetail && (
        <ErrorBoundary
          scope="overlay"
          scopeLabel="移动馆底部弹层"
          appVersion={backendMeta?.version ?? "dev"}
          resetKey={view}
          homeHref="/m"
        >
          <BottomOverlays
            mode={dataSource}
            view={view}
            showNavigatorOrb={showNavigatorOrb}
            intakeEnabled={Boolean(backendMeta?.intake_enabled)}
            intakeQueueConfigured={Boolean(backendMeta?.intake_queue_configured)}
            popAlbums={visiblePopAlbums}
            classicalWorks={classicalWorks}
            classicalComposers={classicalComposers}
            currentPopIdx={popAlbumIdx}
            currentClassicalIdx={classicalWorkIdx}
            onSelectView={(nextView) => {
              if (nextView === "pop") enterPopHall(popTab);
              else if (nextView === "classical") enterClassicalHall(classicalTab);
              else setView(nextView);
            }}
            onJumpPopIdx={(idx) => {
              setPopAlbumIdx(idx);
              setPopJumpToken((t) => t + 1);
            }}
            onJumpClassicalIdx={(idx) => {
              setClassicalWorkIdx(idx);
              setClassicalJumpToken((t) => t + 1);
            }}
            onOpenDetail={(type, id) => handleOpenDetail(type, id)}
            onToast={showToast}
            onIntakeCommitted={loadAll}
          />
        </ErrorBoundary>
      )}

      {/* Elevated Detail Layer (transparent over live Silk canvas + enter/exit transitions) */}
      {renderedDetail && (
        <ErrorBoundary
          scope="overlay"
          scopeLabel="移动馆详情层"
          appVersion={backendMeta?.version ?? "dev"}
          resetKey={`${renderedDetail.type}:${renderedDetail.id}`}
          homeHref="/m"
          onReset={() => handlePopDetail(false)}
        >
          <DetailLayer
            key={renderedDetail.navId}
            mode={dataSource}
            galleryWritable={Boolean(backendMeta?.gallery_writable)}
            entry={renderedDetail}
            exiting={detailExiting}
            stackDepth={navState.stack.length}
            popAlbums={popAlbums}
            onPop={handlePopDetail}
            onClearAll={handleClearDetail}
            onPush={handleOpenDetail}
            onSelectHall={(nextView) => {
              handleClearDetail();
              if (nextView === "pop") enterPopHall(popTab);
              else if (nextView === "classical") enterClassicalHall(classicalTab);
              else setView(nextView);
            }}
            onToast={showToast}
          />
        </ErrorBoundary>
      )}

      {/* Toast (CSS transition enter/exit instead of unmount pop) */}
      <div
        className={`ml-toast ${toastVisible ? "is-show" : ""}`}
        role="status"
        aria-live="polite"
        aria-hidden={!toastVisible}
      >
        {toastText}
      </div>
    </div>
  );
}
