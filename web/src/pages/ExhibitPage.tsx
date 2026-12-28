import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRight, Check, Plus, RotateCw, X } from "lucide-react";
import { collectionApi } from "../api/collectionApi";
import { CollectionCard } from "../components/CollectionCard";
import { CopyView, DatasetMode } from "../types/collection";

/**
 * P0a / P0b 静态展卡验证页（design.md §4 & §7.3）：
 * 1. 古典 vs 流行双代表卡并排对照（检验不同阅读层级与材质）
 * 2. P0b「自由挑 3 张摆一页」会话级展台（验证卡册相对封面墙是否真有增量乐趣，不写后端）
 * 3. 全部 8 份合成样本的 63:88 静态展卡（桌面 3 列、手机 2 列），支持单卡放大与静态「看背面」
 */
export function ExhibitPage({ mode }: { mode: DatasetMode }) {
  const [items, setItems] = useState<CopyView[]>([]);
  const [loading, setLoading] = useState(true);
  const [trayIds, setTrayIds] = useState<string[]>([
    "c-cl-gould-55",
    "c-jz-kob-1",
    "c-jz-kob-mofi",
  ]);
  const [inspectId, setInspectId] = useState<string | null>(null);
  const [inspectSide, setInspectSide] = useState<"front" | "back">("front");
  const [liveMsg, setLiveMsg] = useState("");

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    collectionApi.listCopies(mode).then((res) => {
      if (!cancelled) {
        setItems(res);
        setLoading(false);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [mode]);

  useEffect(() => {
    if (!inspectId) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setInspectId(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [inspectId]);

  const classicalRep = useMemo(
    () => items.find((i) => i.copy.id === "c-cl-gould-55") ?? null,
    [items]
  );
  const popularRep = useMemo(
    () => items.find((i) => i.copy.id === "c-jz-kob-1") ?? null,
    [items]
  );

  const trayViews = useMemo(
    () =>
      trayIds
        .map((id) => items.find((i) => i.copy.id === id))
        .filter((v): v is CopyView => Boolean(v)),
    [trayIds, items]
  );

  const inspectView = useMemo(
    () => (inspectId ? items.find((i) => i.copy.id === inspectId) ?? null : null),
    [inspectId, items]
  );

  const toggleTray = (view: CopyView) => {
    setTrayIds((prev) => {
      if (prev.includes(view.copy.id)) {
        setLiveMsg(`已将 ${view.copy.inventoryNo} 移出 3 张展台。`);
        return prev.filter((id) => id !== view.copy.id);
      }
      if (prev.length >= 3) {
        setLiveMsg("展台最多并排摆 3 张，已替换最早的一张。");
        return [...prev.slice(1), view.copy.id];
      }
      setLiveMsg(`已将 ${view.copy.inventoryNo} 摆上展台。`);
      return [...prev, view.copy.id];
    });
  };

  const openInspect = (id: string) => {
    setInspectId(id);
    setInspectSide("front");
  };

  if (loading) {
    return (
      <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
        正在排布静态展卡…
      </div>
    );
  }

  return (
    <div className="space-y-14">
      <div aria-live="polite" className="sr-only">
        {liveMsg}
      </div>

      {/* 页眉 */}
      <div className="flex flex-wrap items-baseline justify-between gap-4 border-b border-[var(--hairline)] pb-4">
        <div className="min-w-0">
          <h1 className="font-serif text-2xl font-medium tracking-tight text-[var(--ink)]">
            静态展卡对照（P0a / P0b）
          </h1>
          <p className="mt-1 text-xs text-[var(--ink-secondary)]">
            版本是骨架、题签是署名 · 检验 63:88 收藏卡在不点详情时是否一眼能辨别版本，以及自挑 3 张并排的价值
          </p>
        </div>
        <Link
          to="/wall"
          className="inline-flex items-center gap-1 text-xs text-[var(--ink)] underline underline-offset-4 hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
        >
          <span>对照纯封面墙</span>
          <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
        </Link>
      </div>

      {/* 区块 1：古典 vs 流行双代表卡并排对照 */}
      {classicalRep && popularRep && (
        <section aria-labelledby="rep-compare-heading" className="space-y-4">
          <div>
            <h2
              id="rep-compare-heading"
              className="font-serif text-lg font-medium text-[var(--ink)]"
            >
              古典与流行双代表卡对照
            </h2>
            <p className="mt-1 text-xs text-[var(--ink-secondary)]">
              左侧古典采用冷灰现代录音档案（作曲家 → 作品/BWV → 独奏 → 版本）；右侧爵士采用夜间唱片店深暖橱窗（专辑 → 艺人 → 辨版线索）
            </p>
          </div>

          <div className="grid grid-cols-1 gap-6 sm:grid-cols-2 max-w-2xl">
            <div className="space-y-2">
              <div className="flex items-center justify-between text-xs text-[var(--ink-muted)]">
                <span>古典代表 · 现代录音档案</span>
                <span className="font-mono">63:88</span>
              </div>
              <CollectionCard
                view={classicalRep}
                priority
                onClick={() => openInspect(classicalRep.copy.id)}
              />
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between text-xs text-[var(--ink-muted)]">
                <span>流行/爵士代表 · 夜间橱窗</span>
                <span className="font-mono">63:88</span>
              </div>
              <CollectionCard
                view={popularRep}
                priority
                onClick={() => openInspect(popularRep.copy.id)}
              />
            </div>
          </div>
        </section>
      )}

      {/* 区块 2：P0b 会话级「自由挑 3 张摆一页」验证台 */}
      <section
        aria-labelledby="p0b-tray-heading"
        className="space-y-4 border-t border-[var(--hairline)] pt-10"
      >
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <div>
            <h2
              id="p0b-tray-heading"
              className="font-serif text-lg font-medium text-[var(--ink)]"
            >
              自挑三张并排展台（仅会话态）
            </h2>
            <p className="mt-1 text-xs text-[var(--ink-secondary)] tabular-nums">
              已选 {trayViews.length} / 3 张 · 在下方任意卡面点「摆上展台」即可替换，不写入后端
            </p>
          </div>
          {trayViews.length > 0 && (
            <button
              type="button"
              onClick={() => {
                setTrayIds([]);
                setLiveMsg("已清空三张展台。");
              }}
              className="text-xs text-[var(--ink-muted)] hover:text-[var(--ink)] underline underline-offset-4 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
            >
              清空展台
            </button>
          )}
        </div>

        <div className="grid grid-cols-1 gap-6 sm:grid-cols-3">
          {[0, 1, 2].map((slotIndex) => {
            const view = trayViews[slotIndex];
            if (!view) {
              return (
                <div
                  key={`empty-${slotIndex}`}
                  className="flex aspect-[63/88] items-center justify-center rounded-[12px] border border-dashed border-[var(--hairline-strong)] p-6 text-center text-xs text-[var(--ink-muted)]"
                >
                  空展位 {slotIndex + 1} · 从下方挑一张摆上来
                </div>
              );
            }
            return (
              <div key={view.copy.id} className="space-y-2">
                <CollectionCard
                  view={view}
                  selected
                  onClick={() => openInspect(view.copy.id)}
                />
                <div className="flex items-center justify-between text-xs">
                  <Link
                    to={`/copy/${view.copy.id}`}
                    className="text-[var(--ink-secondary)] hover:text-[var(--ink)] underline underline-offset-4"
                  >
                    打开册页
                  </Link>
                  <button
                    type="button"
                    onClick={() => toggleTray(view)}
                    className="text-[var(--ink-muted)] hover:text-[var(--ink)]"
                  >
                    移下展台
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      </section>

      {/* 区块 3：全部 8 份合成样本静态展卡（桌面 3 列、手机 2 列） */}
      <section
        aria-labelledby="all-cards-heading"
        className="space-y-5 border-t border-[var(--hairline)] pt-10"
      >
        <div>
          <h2
            id="all-cards-heading"
            className="font-serif text-lg font-medium text-[var(--ink)]"
          >
            全量 8 份合成样本展卡
          </h2>
          <p className="mt-1 text-xs text-[var(--ink-secondary)]">
            包含同作品不同录音、同专辑不同版、同版双复本（ML-0004 / ML-0005）、两份独立数字版及一份待确认缺图藏品；点击卡面可放大并切换看背面
          </p>
        </div>

        <div className="grid grid-cols-2 gap-x-4 gap-y-7 sm:grid-cols-3 sm:gap-x-6">
          {items.map((view) => {
            const inTray = trayIds.includes(view.copy.id);
            return (
              <div key={view.copy.id} className="space-y-2 min-w-0">
                <CollectionCard
                  view={view}
                  selected={inTray}
                  onClick={() => openInspect(view.copy.id)}
                />
                <div className="flex items-center justify-between gap-2 px-0.5 text-xs">
                  <button
                    type="button"
                    onClick={() => toggleTray(view)}
                    className={`inline-flex items-center gap-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] ${
                      inTray
                        ? "text-[var(--ink)] font-medium"
                        : "text-[var(--ink-secondary)] hover:text-[var(--ink)]"
                    }`}
                  >
                    {inTray ? (
                      <>
                        <Check className="h-3 w-3" aria-hidden="true" />
                        <span>已在展台</span>
                      </>
                    ) : (
                      <>
                        <Plus className="h-3 w-3" aria-hidden="true" />
                        <span>摆上展台</span>
                      </>
                    )}
                  </button>

                  <Link
                    to={`/copy/${view.copy.id}`}
                    className="text-[var(--ink-muted)] hover:text-[var(--ink)] underline underline-offset-4"
                  >
                    册页
                  </Link>
                </div>
              </div>
            );
          })}
        </div>
      </section>

      {/* 单卡放大查看层（仅静态切换正面/背面，无 3D 翻面特效） */}
      {inspectView && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={`单卡查看 ${inspectView.copy.inventoryNo}`}
          onClick={() => setInspectId(null)}
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 overscroll-contain"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-[340px] space-y-3"
          >
            <CollectionCard view={inspectView} side={inspectSide} priority />

            <div className="flex items-center justify-between gap-2 rounded-[10px] border border-[var(--hairline)] bg-[var(--paper)] px-3.5 py-2.5 text-xs text-[var(--ink)]">
              <button
                type="button"
                onClick={() =>
                  setInspectSide((s) => (s === "front" ? "back" : "front"))
                }
                className="inline-flex items-center gap-1.5 hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
              >
                <RotateCw className="h-3.5 w-3.5" aria-hidden="true" />
                <span>{inspectSide === "front" ? "看背面" : "看正面"}</span>
              </button>

              <Link
                to={`/copy/${inspectView.copy.id}`}
                onClick={() => setInspectId(null)}
                className="underline underline-offset-4 hover:opacity-75"
              >
                打开完整册页
              </Link>

              <button
                type="button"
                onClick={() => setInspectId(null)}
                aria-label="关闭单卡查看"
                className="inline-flex items-center gap-0.5 text-[var(--ink-muted)] hover:text-[var(--ink)]"
              >
                <X className="h-3.5 w-3.5" aria-hidden="true" />
                <span>关闭</span>
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
