import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRight, RefreshCw, X } from "lucide-react";
import { collectionApi } from "../api/collectionApi";
import { CoverImage } from "../components/CoverImage";
import type {
  CopyView,
  DatasetMode,
  DataSourceMode,
  DeskSnapshot,
  TraceSource,
} from "../types/collection";

const TRACE_SOURCE_LABEL: Record<TraceSource, string> = {
  user_note: "用户记录",
  system_fact: "系统事实",
  pending_import: "待确认",
};

function formatLocation(view: CopyView): string {
  if (view.copy.location) {
    return view.copy.location.slot !== undefined
      ? `${view.copy.location.shelf} #${view.copy.location.slot}`
      : view.copy.location.shelf;
  }
  return view.copy.kind === "digital" ? "独立数字藏品" : "未分配柜位";
}

function formatHeading(view: CopyView): { primary: string; secondary: string } {
  if (view.work.repertoire === "classical" && view.work.classical) {
    const c = view.work.classical;
    return {
      primary: c.catalogueNo
        ? `${c.workTitle}，${c.catalogueNo}`
        : c.workTitle,
      secondary: `${c.composer} · ${c.performer}`,
    };
  }
  const secondaryParts = [
    view.work.artist,
    view.work.year !== undefined ? String(view.work.year) : "",
  ].filter(Boolean);
  return {
    primary: view.work.title,
    secondary: secondaryParts.join(" · ") || "艺人未记录",
  };
}

export function DeskPage({
  mode,
  dataSource,
}: {
  mode: DatasetMode;
  dataSource: DataSourceMode;
}) {
  const [snapshot, setSnapshot] = useState<DeskSnapshot | null>(null);
  const [loadError, setLoadError] = useState("");
  const [statusMessage, setStatusMessage] = useState("");

  const load = useCallback(() => {
    setLoadError("");
    collectionApi
      .getDeskSnapshot(mode)
      .then(setSnapshot)
      .catch((err: unknown) => {
        setLoadError(err instanceof Error ? err.message : "读取案头失败");
      });
  }, [mode, dataSource]);

  useEffect(() => {
    load();
  }, [load]);

  const handleClearFeatured = async () => {
    await collectionApi.pinDeskCopy(null);
    setStatusMessage("已移开案头当前唱片。");
    load();
  };

  const handlePinToDesk = async (copyId: string, title: string) => {
    await collectionApi.pinDeskCopy(copyId);
    setStatusMessage(`已将《${title}》放到案头。`);
    load();
  };

  const handleCycleRediscover = async () => {
    await collectionApi.cycleRediscover();
    setStatusMessage("已换出一张旧藏。");
    load();
  };

  const handleDismissRediscover = async () => {
    await collectionApi.dismissRediscover();
    setStatusMessage("已暂时收起旧藏推荐。");
    load();
  };

  if (loadError) {
    return (
      <div className="py-12 space-y-2">
        <p className="font-serif text-sm text-[var(--ink)]">{loadError}</p>
        <button
          type="button"
          onClick={load}
          className="text-xs text-[var(--ink)] underline underline-offset-4"
        >
          重试
        </button>
      </div>
    );
  }

  if (!snapshot) {
    return (
      <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
        正在整理案头…
      </div>
    );
  }

  const featuredHeading = snapshot.featured
    ? formatHeading(snapshot.featured)
    : null;
  const rediscoverHeading = snapshot.rediscover
    ? formatHeading(snapshot.rediscover)
    : null;

  return (
    <div className="space-y-12">
      <div aria-live="polite" className="sr-only">
        {statusMessage}
      </div>

      {/* 首屏顶部：一句话定位与直达路径（R4 防线：不绑架首页） */}
      <div className="flex flex-wrap items-baseline justify-between gap-4 border-b border-[var(--hairline)] pb-4">
        <div className="min-w-0">
          <h1 className="font-serif text-2xl font-medium tracking-tight text-[var(--ink)]">
            案头
          </h1>
          <p className="mt-1 text-xs text-[var(--ink-secondary)] tabular-nums">
            {snapshot.isSynthetic ? (
              <>
                共 {snapshot.totalCopies} 份合成藏品（实体 {snapshot.physicalCount} ·
                独立数字 {snapshot.digitalCount}）
              </>
            ) : (
              <>
                共 {snapshot.totalCopies} 份在藏藏品（实体 {snapshot.physicalCount} ·
                独立数字 {snapshot.digitalCount}
                {snapshot.pendingReleasesCount
                  ? ` · 待确认版次 ${snapshot.pendingReleasesCount}`
                  : ""}
                ）
              </>
            )}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-4 text-xs">
          <Link
            to="/wall"
            className="inline-flex items-center gap-1 text-[var(--ink)] underline underline-offset-4 hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
          >
            <span>看全部封面墙</span>
            <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
          </Link>
          <Link
            to="/exhibit"
            className="inline-flex items-center gap-1 text-[var(--ink-secondary)] underline underline-offset-4 hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
          >
            <span>去展卡比版</span>
            <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
          </Link>
        </div>
      </div>

      {/* 首屏主区：左「眼前这一张」，右「翻出一张旧藏 + 最近留下的痕迹」 */}
      <div className="grid grid-cols-1 gap-10 lg:grid-cols-12">
        {/* 块 1：眼前这一张（不铺卡框） */}
        <section aria-labelledby="desk-featured-heading" className="lg:col-span-7">
          <div className="mb-4 flex items-baseline justify-between gap-3">
            <h2
              id="desk-featured-heading"
              className="font-serif text-base font-medium text-[var(--ink)]"
            >
              眼前这一张
            </h2>
            {snapshot.featured && (
              <button
                type="button"
                onClick={handleClearFeatured}
                className="text-xs text-[var(--ink-muted)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
              >
                先移开
              </button>
            )}
          </div>

          {snapshot.featured && featuredHeading ? (
            <div className="grid grid-cols-1 gap-6 sm:grid-cols-12 items-start">
              <Link
                to={`/copy/${snapshot.featured.copy.id}`}
                className="block sm:col-span-6 border border-[var(--hairline)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)]"
              >
                <CoverImage
                  coverUrl={snapshot.featured.release.coverUrl}
                  title={featuredHeading.primary}
                  subtitle={featuredHeading.secondary}
                  priority
                />
              </Link>

              <div className="sm:col-span-6 min-w-0 space-y-3">
                <div className="font-mono text-xs text-[var(--ink-muted)]">
                  <span translate="no">{snapshot.featured.copy.inventoryNo}</span>
                  <span className="mx-1.5">·</span>
                  <span>{formatLocation(snapshot.featured)}</span>
                </div>

                <div>
                  <h3 className="font-serif text-xl font-medium leading-snug text-[var(--ink)] break-words">
                    {featuredHeading.primary}
                  </h3>
                  <p className="mt-1 text-sm text-[var(--ink-secondary)] break-words">
                    {featuredHeading.secondary}
                  </p>
                </div>

                <p className="border-t border-[var(--hairline)] pt-3 font-mono text-xs text-[var(--ink-secondary)] break-words">
                  {snapshot.featured.release.status === "pending_confirmation"
                    ? "待确认版次"
                    : snapshot.featured.release.editionCue ??
                      ([
                        snapshot.featured.release.label,
                        snapshot.featured.release.catalogNo,
                      ]
                        .filter(Boolean)
                        .join(" · ") || "已确认版次")}
                </p>

                {snapshot.featured.copy.inscription && (
                  <p className="font-serif text-sm leading-relaxed text-[var(--ink-secondary)] break-words">
                    “{snapshot.featured.copy.inscription}”
                  </p>
                )}

                <div className="pt-2">
                  <Link
                    to={`/copy/${snapshot.featured.copy.id}`}
                    className="inline-flex items-center gap-1.5 border border-[var(--ink)] bg-[var(--ink)] px-3.5 py-2 text-xs text-[var(--paper)] hover:opacity-85 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)]"
                  >
                    <span>打开藏品册页</span>
                    <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
                  </Link>
                </div>
              </div>
            </div>
          ) : (
            <div className="border border-dashed border-[var(--hairline-strong)] p-8">
              <p className="font-serif text-base text-[var(--ink)]">
                案头现在空着。
              </p>
              <p className="mt-1.5 text-xs text-[var(--ink-secondary)]">
                {snapshot.totalCopies === 0
                  ? "当前账本暂无在藏藏品。"
                  : "可以从封面墙或展卡里挑一张放到眼前，也可以什么都不放。"}
              </p>
              <div className="mt-4 flex flex-wrap gap-4 text-xs">
                <Link
                  to="/wall"
                  className="text-[var(--ink)] underline underline-offset-4 hover:opacity-75"
                >
                  从封面墙挑一张
                </Link>
                <Link
                  to="/exhibit"
                  className="text-[var(--ink-secondary)] underline underline-offset-4 hover:text-[var(--ink)]"
                >
                  去展卡页挑一张
                </Link>
              </div>
            </div>
          )}
        </section>

        {/* 右侧：翻出一张旧藏 + 最近留下的痕迹 */}
        <div className="lg:col-span-5 space-y-10 min-w-0">
          {/* 块 2：翻出一张旧藏（无可靠聆听证据不伪造“很久没听”） */}
          <section aria-labelledby="desk-rediscover-heading">
            <div className="mb-3 flex items-center justify-between gap-2">
              <h2
                id="desk-rediscover-heading"
                className="font-serif text-base font-medium text-[var(--ink)]"
              >
                翻出一张旧藏
              </h2>
              <div className="flex items-center gap-3 text-xs">
                <button
                  type="button"
                  onClick={handleCycleRediscover}
                  className="inline-flex items-center gap-1 text-[var(--ink-secondary)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
                >
                  <RefreshCw className="h-3 w-3" aria-hidden="true" />
                  <span>换一张</span>
                </button>
                {!snapshot.rediscoverDismissed && (
                  <button
                    type="button"
                    onClick={handleDismissRediscover}
                    aria-label="暂不出现旧藏推荐"
                    className="inline-flex items-center gap-0.5 text-[var(--ink-muted)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
                  >
                    <X className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>暂不出现</span>
                  </button>
                )}
              </div>
            </div>

            {snapshot.rediscover && rediscoverHeading ? (
              <div className="flex items-start gap-4 border border-[var(--hairline)] bg-[var(--surface-raised)] p-4">
                <Link
                  to={`/copy/${snapshot.rediscover.copy.id}`}
                  className="w-20 shrink-0 border border-[var(--hairline)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
                >
                  <CoverImage
                    coverUrl={snapshot.rediscover.release.coverUrl}
                    title={rediscoverHeading.primary}
                    subtitle={rediscoverHeading.secondary}
                  />
                </Link>
                <div className="min-w-0 flex-1 space-y-1.5">
                  <Link
                    to={`/copy/${snapshot.rediscover.copy.id}`}
                    className="block font-serif text-sm font-medium text-[var(--ink)] hover:underline underline-offset-4 line-clamp-2 break-words"
                  >
                    {rediscoverHeading.primary}
                  </Link>
                  <p className="text-xs text-[var(--ink-secondary)] truncate">
                    {rediscoverHeading.secondary}
                  </p>
                  <p className="font-mono text-[11px] text-[var(--ink-muted)] truncate">
                    {[
                      snapshot.rediscover.copy.inventoryNo,
                      snapshot.rediscover.release.status === "pending_confirmation"
                        ? "待确认版次"
                        : snapshot.rediscover.release.editionCue ?? "已确认版次",
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </p>
                  <div className="pt-1">
                    <button
                      type="button"
                      onClick={() =>
                        handlePinToDesk(
                          snapshot.rediscover!.copy.id,
                          rediscoverHeading.primary
                        )
                      }
                      className="text-xs text-[var(--ink)] underline underline-offset-4 hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
                    >
                      放到眼前
                    </button>
                  </div>
                </div>
              </div>
            ) : (
              <div className="border border-[var(--hairline)] p-4 text-xs text-[var(--ink-muted)]">
                {snapshot.totalCopies <= 1
                  ? "暂无其他可翻出的在藏唱片。"
                  : "已暂时收起。需要时可点右上角「换一张」重新翻出。"}
              </div>
            )}
          </section>

          {/* 块 3：最近留下的痕迹（最多 3 条，明确区分来源） */}
          <section aria-labelledby="desk-traces-heading">
            <h2
              id="desk-traces-heading"
              className="mb-3 font-serif text-base font-medium text-[var(--ink)]"
            >
              最近留下的痕迹
            </h2>
            {snapshot.recentTraces.length === 0 ? (
              <div className="border-y border-[var(--hairline)] py-4 text-xs text-[var(--ink-muted)]">
                当前账本暂无时间痕迹记录。
              </div>
            ) : (
              <ul className="divide-y divide-[var(--hairline)] border-y border-[var(--hairline)]">
                {snapshot.recentTraces.map((trace) => {
                  const h = formatHeading(trace.copyView);
                  return (
                    <li key={trace.id} className="py-3">
                      <Link
                        to={`/copy/${trace.copyId}`}
                        className="block group focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
                      >
                        <div className="flex items-baseline justify-between gap-2">
                          <span className="font-serif text-sm text-[var(--ink)] group-hover:underline underline-offset-4 truncate">
                            {h.primary}
                          </span>
                          <span className="shrink-0 font-mono text-[11px] text-[var(--ink-muted)]">
                            {trace.date}
                          </span>
                        </div>
                        <p className="mt-1 text-xs leading-relaxed text-[var(--ink-secondary)] break-words">
                          {trace.summary}
                        </p>
                        <div className="mt-1 font-mono text-[10px] text-[var(--ink-muted)]">
                          来源：{TRACE_SOURCE_LABEL[trace.source]} ·{" "}
                          {trace.copyView.copy.inventoryNo}
                        </div>
                      </Link>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
