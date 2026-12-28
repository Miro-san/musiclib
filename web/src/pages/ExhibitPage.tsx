import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRight, Check, Plus, RotateCw, X } from "lucide-react";
import { collectionApi } from "../api/collectionApi";
import { CollectionCard } from "../components/CollectionCard";
import { CopyView, DatasetMode, DataSourceMode } from "../types/collection";

type ExhibitProps = {
  mode: DatasetMode;
  dataSource: DataSourceMode;
  trayIds: string[];
  setTrayIds: (ids: string[]) => void;
};

export function ExhibitPage({
  mode,
  dataSource,
  trayIds,
  setTrayIds,
}: ExhibitProps) {
  const [items, setItems] = useState<CopyView[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [inspectId, setInspectId] = useState<string | null>(null);
  const [inspectSide, setInspectSide] = useState<"front" | "back">("front");
  const [liveMsg, setLiveMsg] = useState("");

  const closeBtnRef = useRef<HTMLButtonElement>(null);
  const lastTriggerRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError("");
    collectionApi
      .listCopies(mode)
      .then((res) => {
        if (!cancelled) {
          setItems(res);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadError(err instanceof Error ? err.message : "读取展卡失败");
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [mode, dataSource]);

  // 单卡弹窗打开时锁定底层滚动、移入焦点，关闭时还原焦点与滚动
  useEffect(() => {
    if (!inspectId) return;
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    closeBtnRef.current?.focus();

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setInspectId(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      document.body.style.overflow = prevOverflow;
      window.removeEventListener("keydown", onKeyDown);
      lastTriggerRef.current?.focus();
    };
  }, [inspectId]);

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
    if (trayIds.includes(view.copy.id)) {
      setTrayIds(trayIds.filter((id) => id !== view.copy.id));
      setLiveMsg(`已移出 ${view.copy.inventoryNo}。`);
    } else if (trayIds.length >= 3) {
      setLiveMsg("展台已满，请先移出一张。");
    } else {
      setTrayIds([...trayIds, view.copy.id]);
      setLiveMsg(`已加入 ${view.copy.inventoryNo}。`);
    }
  };

  const openInspect = (id: string) => {
    lastTriggerRef.current = document.activeElement as HTMLElement | null;
    setInspectId(id);
    setInspectSide("front");
  };

  if (loading) {
    return (
      <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
        正在排布展卡…
      </div>
    );
  }

  if (loadError) {
    return (
      <div className="py-12 font-serif text-sm text-[var(--ink)]">
        {loadError}
      </div>
    );
  }

  if (items.length === 0) {
    return (
      <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
        当前账本暂无在藏藏品。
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
            展卡
          </h1>
          <p className="mt-1 text-xs text-[var(--ink-secondary)]">
            挑两三张放在一起，看看录音、版次和手记有什么不同。
          </p>
        </div>
        <Link
          to="/wall"
          className="inline-flex items-center gap-1 text-xs text-[var(--ink)] underline underline-offset-4 hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
        >
          <span>回封面墙</span>
          <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
        </Link>
      </div>


      {/* 区块 2：P0b 会话级「自由挑 3 张摆一页」验证台 */}
      <section
        id="comparison"
        tabIndex={-1}
        aria-labelledby="p0b-tray-heading"
        className="scroll-mt-24 space-y-4 border-t border-[var(--hairline)] pt-8"
      >
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <div>
            <h2
              id="p0b-tray-heading"
              className="font-serif text-lg font-medium text-[var(--ink)]"
            >
              我的展台
            </h2>
            <p className="mt-1 text-xs text-[var(--ink-secondary)] tabular-nums">
              已选 {trayViews.length} / 3 张 · 打开册页再回来，选择还在。刷新页面后清空。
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

        {trayViews.length > 0 && (
          <div className="overflow-x-auto" role="region" aria-label="藏品比较" tabIndex={0}>
            <table className="w-full border-collapse text-left text-xs leading-relaxed">
              <thead>
                <tr>
                  <th scope="col" className="sticky left-0 bg-[var(--paper)] pr-3">藏品</th>
                  {trayViews.map((v) => (
                    <th scope="col" key={v.copy.id} className="min-w-36 px-2 py-2 align-top">
                      <Link to={`/copy/${v.copy.id}`} className="font-mono underline underline-offset-4">
                        {v.copy.inventoryNo}
                      </Link>
                      <button type="button" className="ml-3 py-1 font-normal text-[var(--ink-muted)]"
                        aria-label={`移出 ${v.copy.inventoryNo}`} onClick={() => toggleTray(v)}>移出</button>
                      <div className="mt-1 font-serif text-sm">{v.work.title}</div>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {([
                  ["录音", (v: CopyView) => v.work.classical
                    ? [v.work.classical.performer, v.work.classical.recordingYear].filter(Boolean).join(" · ")
                    : v.work.artist],
                  ["版本", (v: CopyView) => v.release.status === "pending_confirmation"
                    ? "待确认" : v.release.editionCue ?? (v.release.format || "已确认版次")],
                  ["目录号", (v: CopyView) => v.release.status === "pending_confirmation" ? "待核对" : (v.release.catalogNo || "—")],
                  ["柜位", (v: CopyView) => v.copy.location
                    ? (v.copy.location.slot !== undefined
                        ? `${v.copy.location.shelf} · ${v.copy.location.slot}`
                        : v.copy.location.shelf)
                    : v.copy.kind === "digital" ? "独立数字" : "未分配"],
                  ["题签", (v: CopyView) => v.copy.inscription ?? "—"],
                ] as const).map(([label, value]) => {
                  return (
                    <tr key={label} className="border-t border-[var(--hairline)]">
                      <th scope="row" className="sticky left-0 whitespace-nowrap bg-[var(--paper)] pr-3 font-normal text-[var(--ink-muted)]">{label}</th>
                      {trayViews.map((v) => <td key={v.copy.id} className="max-w-64 px-2 py-2 align-top [overflow-wrap:anywhere]">{value(v)}</td>)}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* 区块 3：全部 8 份合成样本静态展卡（桌面 3 列、手机 2 列紧凑防爆框） */}
      <section
        aria-labelledby="all-cards-heading"
        className="space-y-5 border-t border-[var(--hairline)] pt-10"
      >
        <div className="sticky top-14 z-20 border-b border-[var(--hairline)] bg-[var(--paper)] py-2">
          {trayViews.length > 0 && (
            <button type="button" className="float-right py-1 text-xs underline underline-offset-4"
              onClick={() => document.getElementById("comparison")?.focus()}>
              查看比较（{trayViews.length}/3）
            </button>
          )}
          <h2
            id="all-cards-heading"
            className="font-serif text-lg font-medium text-[var(--ink)]"
          >
            全部展卡
          </h2>
          <p className="mt-1 text-xs text-[var(--ink-secondary)]">
            点卡面查看正反面，点「摆上展台」加入比较。
          </p>
        </div>

        <div className="grid grid-cols-2 gap-x-3.5 gap-y-7 sm:grid-cols-3 sm:gap-x-6">
          {items.map((view) => {
            const inTray = trayIds.includes(view.copy.id);
            return (
              <div key={view.copy.id} className="flex min-w-0 flex-col justify-between gap-2">
                <CollectionCard
                  view={view}
                  selected={inTray}
                  compact
                  onClick={() => openInspect(view.copy.id)}
                />
                <div className="flex items-center justify-between gap-2 px-0.5 text-xs">
                  <button
                    type="button"
                    aria-pressed={inTray}
                    disabled={!inTray && trayIds.length >= 3}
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
                        <span>移出展台</span>
                      </>
                    ) : (
                      <>
                        <Plus className="h-3 w-3" aria-hidden="true" />
                        <span>{trayIds.length >= 3 ? "展台已满" : "摆上展台"}</span>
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

      {/* 单卡放大查看层（静态切换正面/背面，锁定滚动并管理焦点） */}
      {inspectView && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={`单卡查看 ${inspectView.copy.inventoryNo}`}
          onClick={() => setInspectId(null)}
          className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/70 p-4 overscroll-contain"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="my-auto w-full max-w-[340px] space-y-3"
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
                ref={closeBtnRef}
                type="button"
                onClick={() => setInspectId(null)}
                aria-label="关闭单卡查看"
                className="inline-flex items-center gap-0.5 text-[var(--ink-muted)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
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
