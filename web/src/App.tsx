import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { Link, Route, Routes, useLocation } from "react-router-dom";
import { collectionApi } from "./api/collectionApi";
import { ErrorBoundary } from "./components/ErrorBoundary";
import type { ApiMeta, DatasetMode, DataSourceMode } from "./types/collection";

const DeskPage = lazy(() =>
  import("./pages/DeskPage").then((m) => ({ default: m.DeskPage }))
);
const WallPage = lazy(() =>
  import("./pages/WallPage").then((m) => ({ default: m.WallPage }))
);
const ExhibitPage = lazy(() =>
  import("./pages/ExhibitPage").then((m) => ({ default: m.ExhibitPage }))
);
const CopyDetailPage = lazy(() =>
  import("./pages/CopyDetailPage").then((m) => ({ default: m.CopyDetailPage }))
);
const PopGalleryStage = lazy(() =>
  import("./components/pop/PopGalleryStage").then((m) => ({
    default: m.PopGalleryStage,
  }))
);
const PcGalleryApp = lazy(() => import("./components/pc/PcGalleryApp"));
const MobileGalleryApp = lazy(() => import("./mobile/MobileGalleryApp"));

/**
 * R10 防线：一级导航仅保留案头与封面墙；
 * P0 静态展卡验证在未过门槛前不升为一级导航，仅作为顶栏右侧的次级实验入口。
 */
const PRIMARY_NAV = [
  { path: "/", label: "案头" },
  { path: "/wall", label: "封面墙" },
] as const;

export default function App() {
  const location = useLocation();
  const [theme, setTheme] = useState<"light" | "dark">("light");
  const [mode, setMode] = useState<DatasetMode>("standard");
  const [dataSource, setDataSource] = useState<DataSourceMode>("synthetic");
  const [backendMeta, setBackendMeta] = useState<ApiMeta | null>(null);
  const [probeReady, setProbeReady] = useState(false);
  const [trayIds, setTrayIds] = useState<string[]>([]);
  const scrollPositionsRef = useRef<Record<string, number>>({});

  const reprobeBackend = async (): Promise<boolean> => {
    const meta = await collectionApi.probeBackend();
    if (meta && meta.mode === "live") {
      setBackendMeta(meta);
      collectionApi.setDataSource("live");
      setDataSource("live");
      setMode("standard");
      setProbeReady(true);
      return true;
    }
    setBackendMeta(null);
    collectionApi.setDataSource("synthetic");
    setDataSource("synthetic");
    setProbeReady(true);
    return false;
  };

  useEffect(() => {
    let cancelled = false;
    collectionApi.probeBackend().then((meta) => {
      if (cancelled) return;
      if (meta && meta.mode === "live") {
        setBackendMeta(meta);
        collectionApi.setDataSource("live");
        setDataSource("live");
        setMode("standard");
      } else {
        setBackendMeta(null);
        collectionApi.setDataSource("synthetic");
        setDataSource("synthetic");
      }
      setProbeReady(true);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  const handleToggleDataSource = () => {
    const next: DataSourceMode = dataSource === "live" ? "synthetic" : "live";
    collectionApi.setDataSource(next);
    setDataSource(next);
    setMode("standard");
    setTrayIds([]);
  };

  const isPcGallery =
    location.pathname === "/pc" || location.pathname.startsWith("/pc/");
  const isMobileGallery =
    location.pathname === "/m" || location.pathname.startsWith("/m/");
  const isStandaloneHall = isPcGallery || isMobileGallery;

  useEffect(() => {
    if (isStandaloneHall) return;
    document.documentElement.setAttribute("data-theme", theme);
    const metaTheme = document.querySelector('meta[name="theme-color"]');
    if (metaTheme) {
      metaTheme.setAttribute("content", theme === "light" ? "#F5F2EB" : "#161614");
    }
  }, [theme, isStandaloneHall]);

  useEffect(() => {
    if (isStandaloneHall) return;
    const path = location.pathname;
    if (path.startsWith("/copy/")) {
      window.scrollTo({ top: 0 });
    } else {
      const saved = scrollPositionsRef.current[path];
      if (saved !== undefined) {
        requestAnimationFrame(() => window.scrollTo({ top: saved }));
      }
    }
    return () => {
      if (!path.startsWith("/copy/")) {
        scrollPositionsRef.current[path] = window.scrollY;
      }
    };
  }, [location.pathname, isStandaloneHall]);

  const isExhibit = location.pathname === "/exhibit";
  const isPopGallery = location.pathname === "/pop";
  const isSynthetic = dataSource === "synthetic";
  const currentRouteLabel = `${location.pathname}${location.search}`;
  const appVersion = backendMeta?.version ?? "dev";

  if (isPcGallery) {
    if (!probeReady) {
      return (
        <div className="flex min-h-[100dvh] items-center justify-center text-sm text-[var(--ink-secondary)]">
          正在连接收藏账本…
        </div>
      );
    }
    return (
      <ErrorBoundary
        scope="route"
        scopeLabel="PC 唱片馆"
        route={currentRouteLabel}
        appVersion={appVersion}
        resetKey={location.pathname}
        homeHref="/pc"
      >
        <Suspense
          fallback={
            <div className="flex min-h-[100dvh] items-center justify-center text-sm text-[var(--ink-secondary)]">
              正在载入唱片馆…
            </div>
          }
        >
          <PcGalleryApp
            dataSource={dataSource}
            backendMeta={backendMeta}
            onDataSourceChange={(next) => {
              collectionApi.setDataSource(next);
              setDataSource(next);
              setMode("standard");
            }}
          />
        </Suspense>
      </ErrorBoundary>
    );
  }

  if (isMobileGallery) {
    if (!probeReady) {
      return (
        <div className="flex min-h-[100dvh] items-center justify-center text-sm text-[var(--ink-secondary)]">
          正在连接收藏账本…
        </div>
      );
    }
    return (
      <ErrorBoundary
        scope="route"
        scopeLabel="移动唱片馆"
        route={currentRouteLabel}
        appVersion={appVersion}
        resetKey={location.pathname}
        homeHref="/m"
      >
        <Suspense
          fallback={
            <div className="flex min-h-[100dvh] items-center justify-center text-sm text-[var(--ink-secondary)]">
              正在载入移动唱片馆…
            </div>
          }
        >
          <MobileGalleryApp
            dataSource={dataSource}
            backendMeta={backendMeta}
            onDataSourceChange={(next) => {
              collectionApi.setDataSource(next);
              setDataSource(next);
              setMode("standard");
            }}
            onRetryBackend={reprobeBackend}
          />
        </Suspense>
      </ErrorBoundary>
    );
  }

  if (isPopGallery) {
    if (!probeReady) {
      return (
        <div className="flex min-h-[100dvh] items-center justify-center bg-[#08090C] text-sm text-[#9CA4B6]">
          正在连接收藏账本…
        </div>
      );
    }
    return (
      <ErrorBoundary
        scope="route"
        scopeLabel="流行馆"
        route={currentRouteLabel}
        appVersion={appVersion}
        resetKey={location.pathname}
        homeHref="/"
      >
        <Suspense
          fallback={
            <div className="flex min-h-[100dvh] items-center justify-center bg-[#08090C] text-sm text-[#9CA4B6]">
              正在载入流行馆…
            </div>
          }
        >
          <PopGalleryStage mode={mode} dataSource={dataSource} />
        </Suspense>
      </ErrorBoundary>
    );
  }

  return (
    <div className="min-h-screen bg-[var(--paper)] text-[var(--ink)] font-sans antialiased">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-3 focus:z-50 focus:border focus:border-[var(--ink)] focus:bg-[var(--paper)] focus:px-3 focus:py-1.5 focus:text-xs focus:text-[var(--ink)]"
      >
        跳到主内容
      </a>

      {/* 极简顶栏 */}
      <header className="sticky top-0 z-40 border-b border-[var(--hairline)] bg-[var(--paper)]">
        <div className="mx-auto flex min-h-13 max-w-5xl flex-wrap items-center justify-between gap-2 py-1.5 px-4 sm:px-6">
          <div className="flex items-center gap-4 sm:gap-7 min-w-0">
            <Link
              to="/"
              translate="no"
              className="shrink-0 font-serif text-base font-medium tracking-tight text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
            >
              MusicLib
            </Link>

            <nav aria-label="主导航" className="flex items-center gap-3.5 sm:gap-5 text-xs sm:text-sm">
              {PRIMARY_NAV.map(({ path, label }) => {
                const active = location.pathname === path;
                return (
                  <Link
                    key={path}
                    to={path}
                    aria-current={active ? "page" : undefined}
                    className={`shrink-0 py-1 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] ${
                      active
                        ? "border-b border-[var(--ink)] text-[var(--ink)] font-medium"
                        : "text-[var(--ink-muted)] hover:text-[var(--ink)]"
                    }`}
                  >
                    {label}
                  </Link>
                );
              })}
            </nav>
          </div>

          <div className="flex items-center gap-2 sm:gap-3 shrink-0 text-xs">
            <Link
              to="/exhibit"
              aria-current={isExhibit ? "page" : undefined}
              className={`border px-2 py-1 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] ${
                isExhibit
                  ? "border-[var(--ink)] bg-[var(--surface)] text-[var(--ink)] font-medium"
                  : "border-dashed border-[var(--hairline-strong)] text-[var(--ink-secondary)] hover:border-[var(--ink)] hover:text-[var(--ink)]"
              }`}
            >
              P0 展卡
            </Link>

            <Link
              to="/pop"
              className="border border-dashed border-[var(--hairline-strong)] px-2 py-1 text-[var(--ink-secondary)] transition-colors hover:border-[var(--ink)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
            >
              流行馆
            </Link>

            <Link
              to="/pc"
              className="border border-dashed border-[var(--hairline-strong)] px-2 py-1 text-[var(--ink-secondary)] transition-colors hover:border-[var(--ink)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
            >
              PC 馆
            </Link>

            <Link
              to="/m"
              className="border border-dashed border-[var(--hairline-strong)] px-2 py-1 text-[var(--ink-secondary)] transition-colors hover:border-[var(--ink)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
            >
              移动馆 V5
            </Link>

            {probeReady && backendMeta && (
              <button
                type="button"
                onClick={handleToggleDataSource}
                className="border border-[var(--hairline-strong)] px-2 py-1 text-[var(--ink-secondary)] hover:border-[var(--ink)] hover:text-[var(--ink)] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
              >
                {dataSource === "live" ? "切回合成样本" : "切回真实账本"}
              </button>
            )}

            {probeReady && isSynthetic && (
              <button
                type="button"
                onClick={() =>
                  setMode((m) => (m === "standard" ? "stress" : "standard"))
                }
                aria-pressed={mode === "stress"}
                className={`border px-2 py-1 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] ${
                  mode === "stress"
                    ? "border-[var(--ink)] bg-[var(--ink)] text-[var(--paper)]"
                    : "border-[var(--hairline)] text-[var(--ink-secondary)] hover:border-[var(--ink)] hover:text-[var(--ink)]"
                }`}
              >
                {mode === "stress" ? "压测中" : "压测"}
              </button>
            )}

            <button
              type="button"
              onClick={() => setTheme((t) => (t === "light" ? "dark" : "light"))}
              aria-label="切换纸色与炭黑主题"
              className="px-1 py-1 text-[var(--ink-secondary)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
            >
              {theme === "light" ? "深色" : "浅色"}
            </button>
          </div>
        </div>

        {/* R8 防线：仅在合成样本模式下显示合成数据提示，真实账本模式绝不展示 */}
        {probeReady && isSynthetic && (
          <div className="border-t border-[var(--hairline)] bg-[var(--surface)] px-4 py-1 text-center text-[11px] text-[var(--ink-secondary)] truncate">
            合成收藏样本（P0 静态对照 · 仅只读验证，不写入真实账本）
          </div>
        )}
      </header>

      <main
        id="main-content"
        className="mx-auto max-w-5xl px-4 py-7 sm:px-6 sm:py-8 overflow-x-clip"
      >
        {!probeReady ? (
          <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
            正在连接收藏账本…
          </div>
        ) : (
          <ErrorBoundary
            scope="route"
            scopeLabel="当前页面"
            route={currentRouteLabel}
            appVersion={appVersion}
            resetKey={location.pathname}
            homeHref="/"
          >
            <Suspense
              fallback={
                <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
                  正在载入页面…
                </div>
              }
            >
              <Routes>
                <Route path="/" element={<DeskPage mode={mode} dataSource={dataSource} />} />
                <Route path="/wall" element={<WallPage mode={mode} dataSource={dataSource} />} />
                <Route
                  path="/exhibit"
                  element={
                    <ExhibitPage
                      mode={mode}
                      dataSource={dataSource}
                      trayIds={trayIds}
                      setTrayIds={setTrayIds}
                    />
                  }
                />
                <Route
                  path="/copy/:id"
                  element={<CopyDetailPage mode={mode} dataSource={dataSource} />}
                />
              </Routes>
            </Suspense>
          </ErrorBoundary>
        )}
      </main>
    </div>
  );
}
