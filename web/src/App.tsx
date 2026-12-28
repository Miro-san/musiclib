import { useEffect, useRef, useState } from "react";
import { Link, Route, Routes, useLocation } from "react-router-dom";
import { DeskPage } from "./pages/DeskPage";
import { WallPage } from "./pages/WallPage";
import { ExhibitPage } from "./pages/ExhibitPage";
import { CopyDetailPage } from "./pages/CopyDetailPage";
import { DatasetMode } from "./types/collection";

const NAV_ITEMS = [
  { path: "/", label: "案头" },
  { path: "/wall", label: "封面墙" },
  { path: "/exhibit", label: "展卡" },
] as const;

export default function App() {
  const location = useLocation();
  const [theme, setTheme] = useState<"light" | "dark">("light");
  const [mode, setMode] = useState<DatasetMode>("standard");
  const [trayIds, setTrayIds] = useState<string[]>([]);
  const scrollPositionsRef = useRef<Record<string, number>>({});

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
    const metaTheme = document.querySelector('meta[name="theme-color"]');
    if (metaTheme) {
      metaTheme.setAttribute("content", theme === "light" ? "#F5F2EB" : "#161614");
    }
  }, [theme]);

  useEffect(() => {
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
  }, [location.pathname]);

  return (
    <div className="min-h-screen bg-[var(--paper)] text-[var(--ink)] font-sans antialiased">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-3 focus:z-50 focus:border focus:border-[var(--ink)] focus:bg-[var(--paper)] focus:px-3 focus:py-1.5 focus:text-xs focus:text-[var(--ink)]"
      >
        跳到主内容
      </a>

      {/* R8 防线：显著标注合成收藏数据，绝不冒充真实账本 */}
      <div className="border-b border-[var(--hairline)] bg-[var(--surface)] px-4 py-1.5 text-center text-[11px] text-[var(--ink-secondary)]">
        P0 静态对照原型 · 当前展示为 8 份<strong>合成收藏数据</strong>，不涉及真实 Core 账本写入
      </div>

      {/* 极简顶栏 */}
      <header className="sticky top-0 z-40 border-b border-[var(--hairline)] bg-[var(--paper)]">
        <div className="mx-auto flex min-h-14 max-w-5xl flex-wrap items-center justify-between gap-2 py-2 px-4 sm:px-6">
          <div className="flex items-center gap-3 sm:gap-7">
            <Link
              to="/"
              translate="no"
              className="shrink-0 font-serif text-base font-medium tracking-tight text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
            >
              MusicLib
            </Link>

            <nav aria-label="主导航" className="flex items-center gap-3 sm:gap-5 text-xs sm:text-sm">
              {NAV_ITEMS.map(({ path, label }) => {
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

          <div className="flex items-center gap-3 shrink-0 text-xs">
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
              {mode === "stress" ? "压测中" : "压测数据"}
            </button>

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
      </header>

      <main
        id="main-content"
        className="mx-auto max-w-5xl px-4 py-8 sm:px-6 overflow-x-clip"
      >
        <Routes>
          <Route path="/" element={<DeskPage mode={mode} />} />
          <Route path="/wall" element={<WallPage mode={mode} />} />
          <Route path="/exhibit" element={<ExhibitPage mode={mode} trayIds={trayIds} setTrayIds={setTrayIds} />} />
          <Route path="/copy/:id" element={<CopyDetailPage mode={mode} />} />
        </Routes>
      </main>
    </div>
  );
}
