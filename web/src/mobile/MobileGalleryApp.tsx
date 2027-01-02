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
  DECADE_DATA,
  getDecadePalette,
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
import {
  formatAcquiredYM,
  getAlbumAcquiredRaw,
  getAlbumDigitalStatus,
  getAlbumFormatSummary,
  getAlbumPrimaryLabel,
} from "./components/shared";
import { formatCatalogueCode } from "./navigation";
import { resolveDisplayName } from "./artistFallback";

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
  const [popActiveDecade, setPopActiveDecade] = useState<string>(DECADE_DATA[0].decade);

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
    }, 2200);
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

  // V5.3.2 4-Layer Palette Ownership: strictly derived from active topmost identity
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
        return buildAdaptivePalette(rep?.dominant_rgb)[theme];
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
      const curAlbum = popAlbums[popAlbumIdx];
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
    ((view === "pop" && popTab === 0 && popAlbums.length > 0) ||
      (view === "classical" && classicalTab === 0 && classicalWorks.length > 0));

  const dataSourceLabel =
    dataSource === "live"
      ? `真实账本 · ${backendMeta?.intake_enabled ? "可入库" : backendMeta?.gallery_writable ? "轻量可写" : "只读"}`
      : "合成示范样本 · 只读";

  return (
    <div
      className="ml-mobile-root"
      data-mobile-theme={theme}
      style={rootStyle}
    >
      {/* 2-Layer Animated Silk Ambient Canvas */}
      <div className="ml-ambient" aria-hidden="true">
        <div className="ml-silk ml-silk-1" />
        <div className="ml-silk ml-silk-2" />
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
            <div className="ml-empty-stage">
              <div className="ml-empty-rule" />
              <div className="ml-empty-sub">正在载入移动唱片馆…</div>
            </div>
          ) : view === "lobby" ? (
            <LobbyScreen
              theme={theme}
              onToggleTheme={handleToggleTheme}
              dataSourceLabel={dataSourceLabel}
              isSynthetic={dataSource === "synthetic"}
              todayCards={todayCards}
              todayIdx={todayIdx}
              onTodayIdxChange={setTodayIdx}
              popTotal={popAlbums.length}
              popArtistsTotal={popArtists.length}
              classicalWorksTotal={classicalWorks.length}
              classicalRecordingsTotal={classicalRecordingsTotal}
              recentPop={popAlbums}
              recentClassical={classicalWorks}
              onEnterPop={() => {
                setPopTab(0);
                setView("pop");
              }}
              onEnterPopRecent={() => {
                setPopTab(3);
                setView("pop");
              }}
              onEnterClassical={() => {
                setClassicalTab(0);
                setView("classical");
              }}
              onOpenDetail={(type, id) => handleOpenDetail(type, id)}
              onToast={showToast}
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
              onActiveDecadeChange={setPopActiveDecade}
              onOpenDetail={(type, id) => handleOpenDetail(type, id)}
              onToast={showToast}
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
            classicalComposers={classicalComposers}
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
            key={activeDetail.navId}
            mode={dataSource}
            galleryWritable={Boolean(backendMeta?.gallery_writable)}
            entry={activeDetail}
            stackDepth={navState.stack.length}
            popAlbums={popAlbums}
            onPop={handlePopDetail}
            onClearAll={handleClearDetail}
            onPush={handleOpenDetail}
            onSelectHall={(nextView) => {
              handleClearDetail();
              setView(nextView);
            }}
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
