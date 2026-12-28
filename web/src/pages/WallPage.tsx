import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRight } from "lucide-react";
import { collectionApi } from "../api/collectionApi";
import { CoverImage } from "../components/CoverImage";
import { CopyView, DatasetMode } from "../types/collection";

/**
 * 真实方封面墙（design.md §3 & §7.3 P0a）：
 * - 桌面 3 列、手机 2 列
 * - 只读完整方封面网格，无卡框、无筛选矩阵、无播放器
 * - 实体与独立数字藏品同等呈现，不造假书脊
 */
export function WallPage({ mode }: { mode: DatasetMode }) {
  const [items, setItems] = useState<CopyView[]>([]);
  const [loading, setLoading] = useState(true);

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

  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-baseline justify-between gap-4 border-b border-[var(--hairline)] pb-4">
        <div className="min-w-0">
          <h1 className="font-serif text-2xl font-medium tracking-tight text-[var(--ink)]">
            封面墙
          </h1>
          <p className="mt-1 text-xs text-[var(--ink-secondary)]">
            同一批 {items.length} 份合成样本的纯粹方封面陈列（桌面 3 列 / 手机 2 列，无卡框、无筛选矩阵）
          </p>
        </div>
        <Link
          to="/exhibit"
          className="inline-flex items-center gap-1 text-xs text-[var(--ink)] underline underline-offset-4 hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
        >
          <span>对照静态展卡页</span>
          <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
        </Link>
      </div>

      {loading ? (
        <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
          正在陈列封面…
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-x-5 gap-y-8 sm:grid-cols-3">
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
            const meta =
              view.release.status === "pending_confirmation"
                ? `${view.copy.inventoryNo} · 待确认版次`
                : `${view.copy.inventoryNo} · ${
                    view.release.editionCue ?? view.release.format
                  }`;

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
                  <p className="text-xs text-[var(--ink-secondary)] truncate">
                    {subtitle}
                  </p>
                  <p className="font-mono text-[11px] text-[var(--ink-muted)] truncate">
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
