import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import "./mobile.css";
import type {
  ApiPopAlbum,
  ApiPopArtist,
  ApiPopTodayResponse,
  ClassicalComposerSummary,
  ClassicalPerformerSummaryDTO,
  ClassicalTabIndex,
  ClassicalWorkSummaryDTO,
  MobileAppProps,
  MobileTheme,
  MobileViewId,
  NavEntryType,
  PopTabIndex,
  TodayCurationCard,
} from "./types";
import {
  buildAdaptivePalette,
  CLASSICAL_PALETTE,
  POP_NEUTRAL_PALETTE,
} from "./palettes";
import {
  createInitialNavState,
  navClearAll,
  navPop,
  navPush,
  navTop,
} from "./navigation";
import { mobileApi } from "./api";
import { LobbyScreen } from "./components/LobbyScreen";
import { PopHallScreen } from "./components/PopHallScreen";
import { ClassicalHallScreen } from "./components/ClassicalHallScreen";
import { DetailLayer } from "./components/DetailLayers";
import { BottomOverlays } from "./components/Overlays";
import { ErrorBoundary } from "../components/ErrorBoundary";

const THEME_STORAGE_KEY = "musiclib_mobile_v5_theme";

export default function MobileGalleryApp({
  dataSource,
  backendMeta,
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
  const [popTab, setPopTab] = useState<PopTabIndex>(0);
  const [classicalTab, setClassicalTab] = useState<ClassicalTabIndex>(0);

  // Separate stage indices: Pop Hall NEVER mutates Lobby todayIdx
  const [todayIdx, setTodayIdx] = useState(0);
  const [popAlbumIdx, setPopAlbumIdx] = useState(0);
  const [classicalWorkIdx, setClassicalWorkIdx] = useState(0);

  // Unified NavigationController stack
  const [navState, setNavState] = useState(createInitialNavState);
  const activeDetail = navTop(navState);

  // Loaded data
  const [popToday, setPopToday] = useState<ApiPopTodayResponse | null>(null);
  const [popAlbums, setPopAlbums] = useState<ApiPopAlbum[]>([]);
  const [popArtists, setPopArtists] = useState<ApiPopArtist[]>([]);
  const [classicalWorks, setClassicalWorks] = useState<ClassicalWorkSummaryDTO[]>([]);
  const [classicalComposers, setClassicalComposers] = useState<ClassicalComposerSummary[]>([]);
  const [classicalPerformers, setClassicalPerformers] = useState<ClassicalPerformerSummaryDTO[]>([]);
  const [classicalRecordingsTotal, setClassicalRecordingsTotal] = useState(0);
  const [loading, setLoading] = useState(true);

  const [toastMsg, setToastMsg] = useState<string | null>(null);
  const toastTimer = useRef<number | null>(null);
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
    };
  }, []);

  const showToast = useCallback((msg: string) => {
    if (!mountedRef.current) return;
    setToastMsg(msg);
    if (toastTimer.current !== null) window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => {
      if (mountedRef.current) setToastMsg(null);
    }, 2600);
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

  // Persist theme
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

  const handlePopDetail = useCallback(() => {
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

  // Build Lobby Today Curation cards
  const todayCards = useMemo<TodayCurationCard[]>(() => {
    const cards: TodayCurationCard[] = [];
    const albumById = new Map(popAlbums.map((a) => [a.id, a]));

    if (popToday) {
      for (const item of popToday.on_this_day.slice(0, 2)) {
        const al = albumById.get(item.work_id);
        cards.push({
          id: `otd-${item.work_id}`,
          kind: "on_this_day",
          hall: "pop",
          tag: "历史上的今天",
          title: item.title,
          subtitle: item.artist_name,
          meta: `${item.release_year} 年发行`,
          coverUrl: al?.cover_url ?? null,
          dominantRgb: al?.dominant_rgb ?? null,
          targetType: "pop-album",
          targetId: item.work_id,
        });
      }
      for (const item of popToday.long_unplayed.slice(0, 2)) {
        const al = albumById.get(item.work_id);
        cards.push({
          id: `unp-${item.work_id}`,
          kind: "long_unplayed",
          hall: "pop",
          tag: "久未翻阅",
          title: item.title,
          subtitle: item.artist_name,
          meta: `已有 ${item.days_unviewed} 天未翻看`,
          coverUrl: al?.cover_url ?? null,
          dominantRgb: al?.dominant_rgb ?? null,
          targetType: "pop-album",
          targetId: item.work_id,
        });
      }
    }

    // Always add a Classical pick if available
    if (classicalWorks.length > 0) {
      const topWork = classicalWorks[0];
      cards.push({
        id: `cl-pick-${topWork.work_id}`,
        kind: "classical_pick",
        hall: "classical",
        tag: "古典馆精选",
        title: topWork.title,
        subtitle: topWork.composer_display_name,
        meta: `${topWork.recording_count} 个录音版本`,
        coverUrl: topWork.cover_url,
        dominantRgb: null,
        targetType: "classical-work",
        targetId: topWork.work_id,
      });
    }

    // Fallback to first pop album if today is completely empty
    if (cards.length === 0 && popAlbums.length > 0) {
      const first = popAlbums[0];
      cards.push({
        id: `pop-first-${first.id}`,
        kind: "on_this_day",
        hall: "pop",
        tag: "馆藏推荐",
        title: first.title,
        subtitle: first.artist_display,
        meta: first.first_release_year ? `${first.first_release_year} 年` : "",
        coverUrl: first.cover_url ?? null,
        dominantRgb: first.dominant_rgb ?? null,
        targetType: "pop-album",
        targetId: first.id,
      });
    }

    return cards;
  }, [popToday, popAlbums, classicalWorks]);

  // Compute adaptive palette dynamically from active view / active card
  const activePalette = useMemo(() => {
    const isClassicalDetail =
      activeDetail &&
      (activeDetail.type === "classical-work" ||
        activeDetail.type === "classical-composer" ||
        activeDetail.type === "classical-performer");

    if (isClassicalDetail || (!activeDetail && view === "classical")) {
      return CLASSICAL_PALETTE[theme];
    }

    if (!activeDetail && view === "pop") {
      if (popTab === 1 || popTab === 3) {
        return POP_NEUTRAL_PALETTE[theme];
      }
      const curAlbum = popAlbums[popAlbumIdx];
      return buildAdaptivePalette(curAlbum?.dominant_rgb)[theme];
    }

    if (!activeDetail && view === "lobby") {
      const card = todayCards[todayIdx];
      if (card?.hall === "classical") return CLASSICAL_PALETTE[theme];
      return buildAdaptivePalette(card?.dominantRgb)[theme];
    }

    return POP_NEUTRAL_PALETTE[theme];
  }, [activeDetail, view, popTab, popAlbums, popAlbumIdx, todayCards, todayIdx, theme]);

  // Sync mobile theme-color meta tag
  useEffect(() => {
    const metaTheme = document.querySelector('meta[name="theme-color"]');
    if (metaTheme) {
      metaTheme.setAttribute("content", activePalette.bg);
    }
  }, [activePalette.bg]);

  const rootStyle = {
    "--bg-base": activePalette.bg,
    "--orb-1": activePalette.orb1,
    "--orb-2": activePalette.orb2,
    "--orb-3": activePalette.orb3,
    "--accent": activePalette.accent,
    "--accent-bg": activePalette.accentBg,
    "--accent-line": activePalette.accentLine,
    "--hero-grad": activePalette.heroGrad,
  } as React.CSSProperties;

  const showNavigatorOrb =
    !activeDetail &&
    ((view === "pop" && popTab === 0 && popAlbums.length > 0) ||
      (view === "classical" && classicalTab === 0 && classicalWorks.length > 0));

  const dataSourceLabel =
    dataSource === "live"
      ? `真实账本 · ${backendMeta?.intake_enabled ? "可入库" : backendMeta?.gallery_writable ? "轻量可写" : "只读"}`
      : "合成示范样本（只读）";

  return (
    <div
      className="ml-mobile-root"
      data-mobile-theme={theme}
      style={rootStyle}
    >
      {/* Silk Ambient Background */}
      <div className="ml-ambient" aria-hidden="true">
        <div className="ml-ambient-orb ml-ambient-orb-1" />
        <div className="ml-ambient-orb ml-ambient-orb-2" />
        <div className="ml-ambient-orb ml-ambient-orb-3" />
      </div>

      {/* Main Viewport */}
      <main className="ml-shell">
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
            <div className="min-h-[70dvh] flex items-center justify-center text-sm opacity-65">
              正在载入移动唱片馆…
            </div>
          ) : view === "lobby" ? (
            <LobbyScreen
              theme={theme}
              onToggleTheme={handleToggleTheme}
              dataSourceLabel={dataSourceLabel}
              todayCards={todayCards}
              todayIdx={todayIdx}
              onTodayIdxChange={setTodayIdx}
              popTotal={popAlbums.length}
              classicalWorksTotal={classicalWorks.length}
              classicalRecordingsTotal={classicalRecordingsTotal}
              recentPop={popAlbums}
              recentClassical={classicalWorks}
              onEnterPop={() => setView("pop")}
              onEnterClassical={() => setView("classical")}
              onOpenDetail={(type, id) => handleOpenDetail(type, id)}
            />
          ) : view === "pop" ? (
            <PopHallScreen
              mode={dataSource}
              theme={theme}
              onToggleTheme={handleToggleTheme}
              activeTab={popTab}
              onTabChange={setPopTab}
              albums={popAlbums}
              artists={popArtists}
              currentAlbumIdx={popAlbumIdx}
              onCurrentAlbumIdxChange={setPopAlbumIdx}
              onOpenDetail={(type, id) => handleOpenDetail(type, id)}
            />
          ) : (
            <ClassicalHallScreen
              theme={theme}
              onToggleTheme={handleToggleTheme}
              activeTab={classicalTab}
              onTabChange={setClassicalTab}
              works={classicalWorks}
              composers={classicalComposers}
              performers={classicalPerformers}
              currentWorkIdx={classicalWorkIdx}
              onCurrentWorkIdxChange={setClassicalWorkIdx}
              onOpenDetail={(type, id) => handleOpenDetail(type, id)}
            />
          )}
        </ErrorBoundary>
      </main>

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
            popAlbums={popAlbums}
            classicalWorks={classicalWorks}
            currentPopIdx={popAlbumIdx}
            currentClassicalIdx={classicalWorkIdx}
            onSelectView={(nextView) => setView(nextView)}
            onJumpPopIdx={(idx) => setPopAlbumIdx(idx)}
            onJumpClassicalIdx={(idx) => setClassicalWorkIdx(idx)}
            onOpenDetail={(type, id) => handleOpenDetail(type, id)}
            onToast={showToast}
            onIntakeCommitted={loadAll}
          />
        </ErrorBoundary>
      )}

      {/* Elevated Detail Layer */}
      {activeDetail && (
        <ErrorBoundary
          scope="overlay"
          scopeLabel="移动馆详情层"
          appVersion={backendMeta?.version ?? "dev"}
          resetKey={`${activeDetail.type}:${activeDetail.id}`}
          homeHref="/m"
          onReset={handlePopDetail}
        >
          <DetailLayer
            mode={dataSource}
            galleryWritable={Boolean(backendMeta?.gallery_writable)}
            entry={activeDetail}
            stackDepth={navState.stack.length}
            onPop={handlePopDetail}
            onClearAll={handleClearDetail}
            onPush={handleOpenDetail}
            onToast={showToast}
          />
        </ErrorBoundary>
      )}

      {/* Toast */}
      {toastMsg && (
        <div className="ml-toast" role="status" aria-live="polite">
          {toastMsg}
        </div>
      )}
    </div>
  );
}
