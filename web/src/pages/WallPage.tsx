import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRight } from "lucide-react";
import { collectionApi } from "../api/collectionApi";
import { CoverImage } from "../components/CoverImage";
import { CopyView, DatasetMode, DataSourceMode } from "../types/collection";

/**
 * 真实方封面墙（design.md §3 & §7.3 P0a）：
 * - 桌面 3 列、手机 2 列
 * - 只读完整方封面网格，无卡框、无筛选矩阵、无播放器
 * - 辨版行支持最多 2 行并采用高可读次级墨色，同版复本直接透出区分线索
 */
export function WallPage({
  mode,
  dataSource,
}: {
  mode: DatasetMode;
  dataSource: DataSourceMode;
}) {
  const [items, setItems] = useState<CopyView[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");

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
          setLoadError(err instanceof Error ? err.message : "读取封面墙失败");
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [mode, dataSource]);

  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-baseline justify-between gap-4 border-b border-[var(--hairline)] pb-4">
        <div className="min-w-0">
          <h1 className="font-serif text-2xl font-medium tracking-tight text-[var(--ink)]">
            封面墙
          </h1>
          <p className="mt-1 text-xs text-[var(--ink-secondary)]">
            {items.length} 份藏品
          </p>
        </div>
        <Link
          to="/exhibit"
          className="inline-flex items-center gap-1 text-xs text-[var(--ink)] underline underline-offset-4 hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
        >
          <span>去展卡比版</span>
          <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
        </Link>
      </div>

      {loading ? (
        <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
          正在陈列封面…
        </div>
      ) : loadError ? (
        <div className="py-12 font-serif text-sm text-[var(--ink)]">
          {loadError}
        </div>
      ) : items.length === 0 ? (
        <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
          当前账本暂无在藏藏品。
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-x-4 gap-y-8 sm:grid-cols-3 sm:gap-x-6">
          {items.map((view, idx) => {
            const isClassical =
              view.work.repertoire === "classical" && Boolean(view.work.classical);
            const title = isClassical
              ? view.work.classical!.catalogueNo
                ? `${view.work.classical!.workTitle} ${view.work.classical!.catalogueNo}`
                : view.work.classical!.workTitle
              : view.work.title;
            const subtitle = isClassical
              ? `${view.work.classical!.composer} · ${view.work.classical!.performer}`
              : view.work.artist;
            const baseCue =
              view.release.status === "pending_confirmation"
                ? "待确认版次"
                : view.release.editionCue ?? view.release.format ?? "";
            const copyDiff =
              view.duplicateCount > 1 && view.copy.copyCue
                ? view.copy.copyCue
                : "";
            const meta = [view.copy.inventoryNo, baseCue, copyDiff]
              .filter(Boolean)
              .join(" · ");

            return (
              <Link
                key={view.copy.id}
                to={`/copy/${view.copy.id}`}
                className="group block min-w-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] focus-visible:ring-offset-4 focus-visible:ring-offset-[var(--paper)]"
              >
                <div className="border border-[var(--hairline)]">
                  <CoverImage
                    coverUrl={view.release.coverUrl}
                    title={title}
                    subtitle={subtitle}
                    priority={idx < 3}
                  />
                </div>
                <div className="mt-2.5 min-w-0 space-y-0.5">
                  <h2 className="font-serif text-sm font-medium leading-snug text-[var(--ink)] group-hover:underline underline-offset-4 line-clamp-2 break-words">
                    {title}
                  </h2>
                  <p className="text-xs text-[var(--ink-muted)] truncate">
                    {subtitle}
                  </p>
                  <p className="pt-0.5 font-mono text-[11px] leading-snug text-[var(--ink-secondary)] line-clamp-2 break-words">
                    {meta}
                  </p>
                </div>
              </Link>
            );
          })}
        </div>
      )}
    </div>
  );
}
