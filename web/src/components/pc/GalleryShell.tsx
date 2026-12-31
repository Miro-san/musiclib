import {
  createContext,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from "react";
import * as Popover from "@radix-ui/react-popover";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import type { DataSourceMode } from "../../types/collection";
import type {
  GalleryHall,
  PcSyntheticTier,
  PcThemePreset,
} from "./types.ts";
import type {
  ClassicalDatasetMode,
  ClassicalGoldbergScale,
  ClassicalVisualMode,
  ResolvedClassicalVisual,
} from "../../classical/classicalModel.ts";

export const PcShellContainerContext = createContext<HTMLElement | null>(null);

/**
 * Returns the active `.pc-gallery-shell` DOM element so all Radix Portals
 * (Popover, Dialog, Tooltip) stay strictly inside `[data-hall]` / `[data-pc-theme]`
 * token scope instead of escaping to `document.body`.
 */
export function usePcShellContainer(): HTMLElement | null {
  return useContext(PcShellContainerContext);
}

export type GalleryShellProps = {
  hall: GalleryHall;
  themePreset: PcThemePreset;
  onThemePresetChange: (preset: PcThemePreset) => void;
  dataSource: DataSourceMode;
  backendAvailable: boolean;
  onDataSourceChange: (next: DataSourceMode) => void;
  syntheticTier: PcSyntheticTier;
  onSyntheticTierChange: (tier: PcSyntheticTier) => void;
  backButtonLabel: string | null;
  onBack: () => void;
  onHallChange: (hall: GalleryHall) => void;
  onOpenCmdk?: () => void;
  /** Optional wall title row rendered inside L1 sticky chrome (PR 4.2+). */
  wallHeader?: ReactNode;
  classicalVisual?: ResolvedClassicalVisual;
  classicalVisualMode?: ClassicalVisualMode;
  onClassicalVisualModeChange?: (mode: ClassicalVisualMode) => void;
  classicalScale?: ClassicalGoldbergScale;
  onClassicalScaleChange?: (scale: ClassicalGoldbergScale) => void;
  classicalDataset?: ClassicalDatasetMode;
  onClassicalDatasetChange?: (dataset: ClassicalDatasetMode) => void;
  classicalStage?: ReactNode;
  hallCurtain?: ReactNode;
  globalOverlays?: ReactNode;
  children: ReactNode;
};

const CLASSICAL_VISUAL_OPTIONS: ReadonlyArray<{
  id: ClassicalVisualMode;
  label: string;
}> = [
  { id: "auto", label: "跟随系统" },
  { id: "A-day", label: "日间" },
  { id: "A-night", label: "夜间" },
];

const THEME_OPTIONS: ReadonlyArray<{ id: PcThemePreset; label: string }> = [
  { id: "purple-ink", label: "深紫墨" },
  { id: "warm-gallery", label: "暖画廊浅底" },
  { id: "warm-charcoal", label: "中性暖炭" },
];

/**
 * Outer Dual-Hall Shell (PR 4.1).
 * Owns:
 *   - L1 sticky chrome (`MUSICLIB | 唱片馆 古典馆 [← 返回...] …… 搜索 ⌘K`)
 *   - Scoped `[data-hall]` + `[data-pc-theme]` attribute isolation
 *   - Animated cross-hall mount point (200ms fade, reduced-motion safe)
 *   - Restrained Classical Hall frozen placeholder (Stage 5 reserved)
 *   - Collapsible L3 Radix Popover `设计注释` drawer (collapsed by default)
 */
export function GalleryShell({
  hall,
  themePreset,
  onThemePresetChange,
  dataSource,
  backendAvailable,
  onDataSourceChange,
  syntheticTier,
  onSyntheticTierChange,
  backButtonLabel,
  onBack,
  onHallChange,
  onOpenCmdk,
  wallHeader,
  classicalVisual = "A-day",
  classicalVisualMode = "auto",
  onClassicalVisualModeChange,
  classicalScale = 2,
  onClassicalScaleChange,
  classicalDataset = "full",
  onClassicalDatasetChange,
  classicalStage,
  hallCurtain,
  globalOverlays,
  children,
}: GalleryShellProps) {
  const [scrolled, setScrolled] = useState(false);
  const [notesOpen, setNotesOpen] = useState(false);
  const [shellEl, setShellEl] = useState<HTMLDivElement | null>(null);
  const reducedMotion = useReducedMotion();

  useEffect(() => {
    const sync = () => setScrolled(window.scrollY > 4);
    sync();
    window.addEventListener("scroll", sync, { passive: true });
    return () => window.removeEventListener("scroll", sync);
  }, []);

  return (
    <PcShellContainerContext.Provider value={shellEl}>
    <div
      ref={setShellEl}
      className="pc-gallery-shell"
      data-hall={hall}
      data-pc-theme={hall === "record" ? themePreset : undefined}
      data-classical-visual={hall === "classical" ? classicalVisual : undefined}
    >
      {hallCurtain}
      <header className={`pc-chrome-l1${scrolled ? " is-scrolled" : ""}`}>
        <div className="pc-chrome-inner">
          <div className="pc-topbar">
            <div className="pc-topbar-left">
              <span className="pc-brand" translate="no">
                MUSICLIB
              </span>
              <span className="pc-topbar-divider" aria-hidden="true" />
              <nav className="pc-hall-nav" aria-label="馆别切换">
                <button
                  type="button"
                  className={`pc-hall-tab${hall === "record" ? " is-active" : ""}`}
                  aria-current={hall === "record" ? "page" : undefined}
                  onClick={() => onHallChange("record")}
                >
                  唱片馆
                </button>
                <button
                  type="button"
                  className={`pc-hall-tab${hall === "classical" ? " is-active" : ""}`}
                  aria-current={hall === "classical" ? "page" : undefined}
                  onClick={() => onHallChange("classical")}
                >
                  古典馆
                </button>
              </nav>
              {backButtonLabel && (
                <button
                  type="button"
                  className="pc-back-btn"
                  onClick={onBack}
                >
                  {backButtonLabel}
                </button>
              )}
            </div>

            <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
              {hall === "classical" && onClassicalVisualModeChange && (
                <div
                  className="ch-visual-pill"
                  role="group"
                  aria-label="古典馆视觉模式"
                >
                  {CLASSICAL_VISUAL_OPTIONS.map((opt) => (
                    <button
                      key={opt.id}
                      type="button"
                      className="ch-visual-pill-btn"
                      aria-pressed={classicalVisualMode === opt.id}
                      onClick={() => onClassicalVisualModeChange(opt.id)}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              )}
              <button
                type="button"
                className="pc-cmdk-trigger"
                aria-label="搜索"
                disabled={!onOpenCmdk}
                onClick={onOpenCmdk}
              >
                <span>搜索</span>
                <span className="pc-kbd-hint">⌘K</span>
              </button>
            </div>
          </div>

          {hall === "record" && wallHeader}
        </div>
      </header>

      <AnimatePresence mode="wait" initial={false}>
        <motion.div
          key={hall}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: reducedMotion ? 0.15 : 0.2 }}
          className="pc-hall-stage"
        >
          {hall === "record" ? (
            children
          ) : (
            classicalStage ?? (
              <section className="pc-classical-placeholder" aria-label="古典馆占位">
                <h1 className="pc-classical-title">古典馆</h1>
                <p className="pc-classical-note">
                  作品与乐章的中英文对应模型待单独评审，本阶段暂不展开。
                </p>
                <button
                  type="button"
                  className="pc-btn-secondary"
                  onClick={() => onHallChange("record")}
                >
                  ← 返回唱片馆
                </button>
              </section>
            )
          )}
        </motion.div>
      </AnimatePresence>

      {globalOverlays}

      {/* L3 Collapsible Design Notes Drawer via @radix-ui/react-popover (default collapsed) */}
      <Popover.Root open={notesOpen} onOpenChange={setNotesOpen}>
        <Popover.Trigger asChild>
          <button
            type="button"
            className="pc-notes-trigger"
            aria-expanded={notesOpen}
          >
            设计注释
          </button>
        </Popover.Trigger>
        <Popover.Portal container={shellEl ?? undefined}>
          <Popover.Content
            className="pc-notes-popover"
            side="top"
            align="end"
            sideOffset={8}
            collisionPadding={16}
          >
            {hall === "classical" ? (
              <>
                <div className="pc-dn-title">古典馆 · 示意数据验收</div>
                <p>
                  视觉 A 日夜双态（默认跟随系统深浅），按契约 V3.2 对齐，仅用真实封面或无封面空状态。
                </p>

                {onClassicalVisualModeChange && (
                  <div className="pc-dn-section">
                    <div className="pc-dn-label">视觉模式（视觉 A）</div>
                    <div className="pc-dn-seg cols-3" role="group" aria-label="切换古典馆视觉模式">
                      {CLASSICAL_VISUAL_OPTIONS.map((opt) => (
                        <button
                          key={opt.id}
                          type="button"
                          className={`pc-dn-seg-btn${classicalVisualMode === opt.id ? " is-active" : ""}`}
                          aria-pressed={classicalVisualMode === opt.id}
                          onClick={() => onClassicalVisualModeChange(opt.id)}
                        >
                          {opt.label}
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                {onClassicalScaleChange && (
                  <div className="pc-dn-section">
                    <div className="pc-dn-label">哥德堡 P3 录音压力档</div>
                    <div className="pc-dn-seg cols-3" role="group" aria-label="哥德堡录音档位">
                      {([2, 5, 20] as const).map((tier) => (
                        <button
                          key={tier}
                          type="button"
                          className={`pc-dn-seg-btn${classicalScale === tier ? " is-active" : ""}`}
                          aria-pressed={classicalScale === tier}
                          onClick={() => onClassicalScaleChange(tier)}
                        >
                          {tier} 条
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                {onClassicalDatasetChange && (
                  <div className="pc-dn-section">
                    <div className="pc-dn-label">P1 藏库规模（策展带退化）</div>
                    <div className="pc-dn-seg cols-2" role="group" aria-label="古典馆藏库规模">
                      <button
                        type="button"
                        className={`pc-dn-seg-btn${classicalDataset === "full" ? " is-active" : ""}`}
                        aria-pressed={classicalDataset === "full"}
                        onClick={() => onClassicalDatasetChange("full")}
                      >
                        常态库（显策展）
                      </button>
                      <button
                        type="button"
                        className={`pc-dn-seg-btn${classicalDataset === "sparse" ? " is-active" : ""}`}
                        aria-pressed={classicalDataset === "sparse"}
                        onClick={() => onClassicalDatasetChange("sparse")}
                      >
                        稀疏库（自动隐藏）
                      </button>
                    </div>
                  </div>
                )}
              </>
            ) : (
              <>
                <div className="pc-dn-title">V4.0 · 唱片馆收口</div>
                <p>
                  PR 4.5 完成真实曲库 <code>live</code> 联调收口、黑白封面中性灰柔光回退、窄屏安全区定位与全量边界巡检。
                </p>

                {!backendAvailable && dataSource === "synthetic" && (
                  <div className="pc-dn-section">
                    <p>未连接真实账本，当前显示合成样本。</p>
                    <button type="button" className="pc-btn-secondary" onClick={() => window.location.reload()}>
                      重新连接
                    </button>
                  </div>
                )}

                {backendAvailable && (
                  <div className="pc-dn-section">
                    <div className="pc-dn-label">数据源</div>
                    <div className="pc-dn-seg cols-2" role="group" aria-label="数据源切换">
                      <button
                        type="button"
                        className={`pc-dn-seg-btn${dataSource === "live" ? " is-active" : ""}`}
                        aria-pressed={dataSource === "live"}
                        onClick={() => onDataSourceChange("live")}
                      >
                        真实账本
                      </button>
                      <button
                        type="button"
                        className={`pc-dn-seg-btn${dataSource === "synthetic" ? " is-active" : ""}`}
                        aria-pressed={dataSource === "synthetic"}
                        onClick={() => onDataSourceChange("synthetic")}
                      >
                        合成样本
                      </button>
                    </div>
                  </div>
                )}

                {dataSource === "synthetic" && (
                  <div className="pc-dn-section">
                    <div className="pc-dn-label">样本规模</div>
                    <div className="pc-dn-seg cols-2" role="group" aria-label="样本规模切换">
                      <button
                        type="button"
                        className={`pc-dn-seg-btn${syntheticTier === "visual-12" ? " is-active" : ""}`}
                        aria-pressed={syntheticTier === "visual-12"}
                        onClick={() => onSyntheticTierChange("visual-12")}
                      >
                        视觉验证（12）
                      </button>
                      <button
                        type="button"
                        className={`pc-dn-seg-btn${syntheticTier === "scale-320" ? " is-active" : ""}`}
                        aria-pressed={syntheticTier === "scale-320"}
                        onClick={() => onSyntheticTierChange("scale-320")}
                      >
                        规模验证（320）
                      </button>
                    </div>
                  </div>
                )}

                <div className="pc-dn-section">
                  <div className="pc-dn-label">底色预览</div>
                  <div className="pc-dn-seg cols-3" role="group" aria-label="切换底色主题">
                    {THEME_OPTIONS.map((opt) => (
                      <button
                        key={opt.id}
                        type="button"
                        className={`pc-dn-seg-btn${themePreset === opt.id ? " is-active" : ""}`}
                        aria-pressed={themePreset === opt.id}
                        onClick={() => onThemePresetChange(opt.id)}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>
                </div>
              </>
            )}
          </Popover.Content>
        </Popover.Portal>
      </Popover.Root>
    </div>
    </PcShellContainerContext.Provider>
  );
}
