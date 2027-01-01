import { useMemo, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Music2, Sun, Moon } from "lucide-react";
import type {
  ClassicalComposerSummary,
  ClassicalPerformerSummaryDTO,
  ClassicalTabIndex,
  ClassicalWorkSummaryDTO,
  MobileTheme,
  NavEntryType,
} from "../types";
import { ERA_LABELS, ROLE_LABELS } from "../palettes";
import { formatCatalogueCode, getWindowedIndices } from "../navigation";

interface ClassicalHallScreenProps {
  theme: MobileTheme;
  onToggleTheme: () => void;
  activeTab: ClassicalTabIndex;
  onTabChange: (tab: ClassicalTabIndex) => void;
  works: ClassicalWorkSummaryDTO[];
  composers: ClassicalComposerSummary[];
  performers: ClassicalPerformerSummaryDTO[];
  currentWorkIdx: number;
  onCurrentWorkIdxChange: (idx: number) => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
}

const CLASSICAL_TABS = ["作品", "作曲家", "指挥/演奏", "近期"] as const;
const PERFORMER_ROLES = ["all", "conductor", "soloist", "orchestra", "ensemble", "vocalist"] as const;

export function ClassicalHallScreen({
  theme,
  onToggleTheme,
  activeTab,
  onTabChange,
  works,
  composers,
  performers,
  currentWorkIdx,
  onCurrentWorkIdxChange,
  onOpenDetail,
}: ClassicalHallScreenProps) {
  const [selectedEra, setSelectedEra] = useState<string>("all");
  const [selectedRole, setSelectedRole] = useState<string>("all");
  const touchStartX = useRef<number | null>(null);

  const safeIdx = works.length > 0 ? Math.max(0, Math.min(works.length - 1, currentWorkIdx)) : 0;
  const windowedIndices = useMemo(
    () => getWindowedIndices(safeIdx, works.length, 1),
    [safeIdx, works.length]
  );

  const filteredComposers = useMemo(() => {
    if (selectedEra === "all") return composers;
    return composers.filter((c) => (c.era ?? "other") === selectedEra);
  }, [composers, selectedEra]);

  const filteredPerformers = useMemo(() => {
    if (selectedRole === "all") return performers;
    return performers.filter((p) => p.roles.includes(selectedRole));
  }, [performers, selectedRole]);

  const highlightWorks = useMemo(() => {
    return [...works]
      .sort((a, b) => b.recording_count - a.recording_count)
      .slice(0, 24);
  }, [works]);

  const handleStageTouchStart = (e: React.TouchEvent) => {
    touchStartX.current = e.touches[0]?.clientX ?? null;
  };

  const handleStageTouchEnd = (e: React.TouchEvent) => {
    if (touchStartX.current === null || works.length <= 1) return;
    const dx = (e.changedTouches[0]?.clientX ?? 0) - touchStartX.current;
    touchStartX.current = null;
    if (Math.abs(dx) < 42) return;
    if (dx < 0 && safeIdx < works.length - 1) {
      onCurrentWorkIdxChange(safeIdx + 1);
    } else if (dx > 0 && safeIdx > 0) {
      onCurrentWorkIdxChange(safeIdx - 1);
    }
  };

  return (
    <div className="pb-6">
      <header className="ml-topbar">
        <div>
          <div className="ml-serif text-lg font-semibold">古典音乐馆</div>
          <div className="ml-mono text-[11px] opacity-60">
            {works.length} 作品 · {composers.length} 作曲家 · {performers.length} 演奏家
          </div>
        </div>
        <button
          type="button"
          onClick={onToggleTheme}
          className="ml-glass ml-pill-btn"
          aria-label="切换主题"
        >
          {theme === "day" ? <Moon size={14} /> : <Sun size={14} />}
        </button>
      </header>

      <div role="tablist" aria-label="古典馆子视图" className="ml-glass ml-seg-tabs">
        {CLASSICAL_TABS.map((label, idx) => (
          <button
            key={label}
            type="button"
            role="tab"
            aria-selected={activeTab === idx}
            onClick={() => onTabChange(idx as ClassicalTabIndex)}
            className="ml-seg-tab"
          >
            {label}
          </button>
        ))}
      </div>

      {/* Pane 0: Windowed 3-Slide Classical Works Stage */}
      {activeTab === 0 && (
        <section
          aria-label="古典作品舞台"
          className="px-4 pt-2"
          onTouchStart={handleStageTouchStart}
          onTouchEnd={handleStageTouchEnd}
        >
          {works.length === 0 ? (
            <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-70">
              当前账本中暂无古典作品。
            </div>
          ) : (
            <>
              <div className="mb-2 flex items-center justify-between px-1">
                <span className="ml-mono text-xs opacity-60">
                  {safeIdx + 1} / {works.length}
                </span>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={safeIdx === 0}
                    onClick={() => onCurrentWorkIdxChange(Math.max(0, safeIdx - 1))}
                    className="ml-glass w-8 h-8 rounded-full flex items-center justify-center disabled:opacity-30"
                    aria-label="上一部作品"
                  >
                    <ChevronLeft size={16} />
                  </button>
                  <button
                    type="button"
                    disabled={safeIdx >= works.length - 1}
                    onClick={() => onCurrentWorkIdxChange(Math.min(works.length - 1, safeIdx + 1))}
                    className="ml-glass w-8 h-8 rounded-full flex items-center justify-center disabled:opacity-30"
                    aria-label="下一部作品"
                  >
                    <ChevronRight size={16} />
                  </button>
                </div>
              </div>

              {windowedIndices.map((idx) => {
                const work = works[idx];
                if (idx !== safeIdx) {
                  return (
                    <div key={work.work_id} className="sr-only" aria-hidden="true">
                      {work.cover_url && <img src={work.cover_url} alt="" />}
                    </div>
                  );
                }

                const cat = formatCatalogueCode(work.catalogue_system, work.catalogue_number);
                const rep = work.representative_recording;
                const repPerformers = rep?.performers.map((p) => p.name).join(" · ") ?? "";

                return (
                  <div key={work.work_id} className="ml-glass-hero rounded-[var(--r-lg)] p-5 space-y-4">
                    <div
                      role="button"
                      tabIndex={0}
                      onClick={() => onOpenDetail("classical-work", work.work_id)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          onOpenDetail("classical-work", work.work_id);
                        }
                      }}
                      className="ml-cover aspect-square w-full max-w-[280px] mx-auto flex items-center justify-center cursor-pointer"
                    >
                      {work.cover_url ? (
                        <img src={work.cover_url} alt={work.title} />
                      ) : (
                        <div className="p-6 text-center space-y-2">
                          <Music2 size={32} className="mx-auto opacity-45" />
                          {cat && <div className="ml-mono text-xs opacity-65">{cat}</div>}
                          <div className="ml-serif text-lg font-medium">{work.title}</div>
                        </div>
                      )}
                    </div>

                    <div className="text-center space-y-1.5">
                      <div className="flex items-center justify-center gap-2 flex-wrap">
                        {cat && (
                          <span
                            className="ml-mono text-[11px] px-2.5 py-0.5 rounded-full"
                            style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                          >
                            {cat}
                          </span>
                        )}
                        {work.era && (
                          <span className="text-[11px] opacity-60">
                            {ERA_LABELS[work.era] ?? work.era}
                          </span>
                        )}
                        <span className="ml-mono text-[11px] opacity-65">
                          · {work.recording_count} 录音版本
                        </span>
                      </div>

                      <h2 className="ml-serif text-xl font-semibold leading-snug">{work.title}</h2>
                      {work.original_title && (
                        <div className="text-xs italic opacity-60 line-clamp-1">
                          {work.original_title}
                        </div>
                      )}

                      <button
                        type="button"
                        onClick={() => onOpenDetail("classical-composer", work.composer_artist_id)}
                        className="text-sm font-medium hover:underline"
                        style={{ color: "var(--accent)" }}
                      >
                        {work.composer_display_name}
                      </button>

                      {rep && (
                        <div className="text-xs opacity-65 pt-1 line-clamp-2">
                          代表录音：{repPerformers || "未署名"}
                          {rep.recording_year_start ? ` (${rep.recording_year_start})` : ""}
                          {rep.label ? ` · ${rep.label}` : ""}
                        </div>
                      )}
                    </div>

                    <button
                      type="button"
                      onClick={() => onOpenDetail("classical-work", work.work_id)}
                      className="w-full h-10 rounded-full text-xs font-semibold transition-transform active:scale-95"
                      style={{
                        background: "var(--accent-bg)",
                        color: "var(--accent)",
                        border: "1px solid var(--accent-line)",
                      }}
                    >
                      展开全部 {work.recording_count} 个录音版本
                    </button>
                  </div>
                );
              })}
            </>
          )}
        </section>
      )}

      {/* Pane 1: Composers Grid */}
      {activeTab === 1 && (
        <section aria-label="作曲家列表" className="px-4 pt-1 space-y-3">
          <div className="ml-snap-row -mx-4 px-4 gap-2">
            {["all", "baroque", "classical", "romantic", "modern", "contemporary"].map((era) => {
              const active = selectedEra === era;
              return (
                <button
                  key={era}
                  type="button"
                  onClick={() => setSelectedEra(era)}
                  className="shrink-0 px-3 py-1.5 rounded-full text-xs font-medium"
                  style={{
                    background: active ? "var(--accent-bg)" : "var(--glass)",
                    color: active ? "var(--accent)" : "var(--text-2)",
                    border: `1px solid ${active ? "var(--accent-line)" : "var(--glass-border)"}`,
                  }}
                >
                  {era === "all" ? "全部时期" : ERA_LABELS[era] ?? era}
                </button>
              );
            })}
          </div>

          <div className="grid grid-cols-2 gap-3">
            {filteredComposers.map((c) => (
              <button
                key={c.artist_id}
                type="button"
                onClick={() => onOpenDetail("classical-composer", c.artist_id)}
                className="ml-glass rounded-[var(--r-lg)] p-3.5 text-left space-y-2 active:scale-[0.97] transition-transform"
              >
                <div className="flex items-center justify-between">
                  <span className="text-[11px] opacity-60">
                    {c.era ? ERA_LABELS[c.era] ?? c.era : "古典"}
                  </span>
                  {c.birth_year && (
                    <span className="ml-mono text-[10px] opacity-45">
                      {c.birth_year}–{c.death_year ?? ""}
                    </span>
                  )}
                </div>
                <div className="ml-serif text-base font-semibold truncate">{c.display_name}</div>
                <div className="text-[11px] opacity-55 truncate">{c.canonical_name}</div>
                <div className="ml-mono text-[11px] pt-1" style={{ color: "var(--accent)" }}>
                  {c.work_count} 作品 · {c.recording_count} 录音
                </div>
              </button>
            ))}
          </div>
        </section>
      )}

      {/* Pane 2: Performers with Role Filter & Deduplicated Counts */}
      {activeTab === 2 && (
        <section aria-label="指挥与演奏家" className="px-4 pt-1 space-y-3">
          <div className="ml-snap-row -mx-4 px-4 gap-2">
            {PERFORMER_ROLES.map((role) => {
              const active = selectedRole === role;
              return (
                <button
                  key={role}
                  type="button"
                  onClick={() => setSelectedRole(role)}
                  className="shrink-0 px-3 py-1.5 rounded-full text-xs font-medium"
                  style={{
                    background: active ? "var(--accent-bg)" : "var(--glass)",
                    color: active ? "var(--accent)" : "var(--text-2)",
                    border: `1px solid ${active ? "var(--accent-line)" : "var(--glass-border)"}`,
                  }}
                >
                  {role === "all" ? "全部角色" : ROLE_LABELS[role] ?? role}
                </button>
              );
            })}
          </div>

          <div className="space-y-2.5">
            {filteredPerformers.map((p) => (
              <button
                key={p.performer_key}
                type="button"
                onClick={() => onOpenDetail("classical-performer", p.performer_key)}
                className="ml-glass w-full rounded-[var(--r-lg)] p-3.5 text-left flex items-center justify-between gap-3 active:scale-[0.98] transition-transform"
              >
                <div className="min-w-0 space-y-1">
                  <div className="font-semibold text-sm truncate">{p.name}</div>
                  <div className="flex items-center gap-1.5 flex-wrap">
                    {p.roles.map((r) => (
                      <span
                        key={r}
                        className="text-[10px] px-2 py-0.5 rounded-full"
                        style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                      >
                        {ROLE_LABELS[r] ?? r}
                      </span>
                    ))}
                    {p.box_set_count > 0 && (
                      <span className="ml-mono text-[10px] opacity-65">
                        含 {p.box_set_count} 套盒装
                      </span>
                    )}
                  </div>
                </div>
                <div className="text-right shrink-0 ml-mono text-[11px] opacity-65">
                  <div>{p.recording_count} 录音</div>
                  <div>{p.release_count} 发行版</div>
                </div>
              </button>
            ))}
            {filteredPerformers.length === 0 && (
              <div className="ml-glass rounded-[var(--r-lg)] p-6 text-center text-xs opacity-60">
                该角色分类下暂无演奏家记录。
              </div>
            )}
          </div>
        </section>
      )}

      {/* Pane 3: Highlighted / Multi-recording Classical Works */}
      {activeTab === 3 && (
        <section aria-label="多版本精选作品" className="px-4 pt-1 space-y-2.5">
          {highlightWorks.map((w) => {
            const cat = formatCatalogueCode(w.catalogue_system, w.catalogue_number);
            return (
              <button
                key={w.work_id}
                type="button"
                onClick={() => onOpenDetail("classical-work", w.work_id)}
                className="ml-glass w-full rounded-[var(--r-lg)] p-3.5 text-left flex items-center justify-between gap-3 active:scale-[0.98] transition-transform"
              >
                <div className="min-w-0">
                  <div className="ml-serif text-sm font-semibold truncate">{w.title}</div>
                  <div className="text-xs opacity-65 truncate">
                    {w.composer_display_name}
                    {cat ? ` · ${cat}` : ""}
                  </div>
                </div>
                <span
                  className="ml-mono text-xs px-2.5 py-1 rounded-full shrink-0"
                  style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                >
                  {w.recording_count} 版
                </span>
              </button>
            );
          })}
        </section>
      )}
    </div>
  );
}
