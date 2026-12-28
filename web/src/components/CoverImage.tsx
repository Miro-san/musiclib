import { useEffect, useState } from "react";

/**
 * 完整方封面渲染组件：
 * - 固定 aspect-square 与显式 width/height，消除加载期 CLS 布局抖动
 * - 不在封面上压盖规格徽章或评级角标
 * - 缺图或加载失败时呈现朴素纸色文字占位，绝不用色块几何图形伪造假封面
 */
export function CoverImage({
  coverUrl,
  title,
  subtitle,
  priority = false,
  className = "",
}: {
  coverUrl?: string;
  title: string;
  subtitle?: string;
  priority?: boolean;
  className?: string;
}) {
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setFailed(false);
  }, [coverUrl]);

  const showFallback = !coverUrl || failed;

  return (
    <div
      className={`relative aspect-square w-full overflow-hidden bg-[var(--cover-empty)] ${className}`}
    >
      {!showFallback ? (
        <img
          src={coverUrl}
          alt={subtitle ? `${subtitle} — ${title}` : title}
          width={500}
          height={500}
          loading={priority ? "eager" : "lazy"}
          fetchPriority={priority ? "high" : "auto"}
          decoding="async"
          onError={() => setFailed(true)}
          className="block h-full w-full object-contain"
        />
      ) : (
        <div className="flex h-full w-full flex-col justify-between border border-[var(--hairline)] p-3.5 text-left">
          <div className="min-w-0">
            <p className="font-serif text-sm leading-snug text-[var(--ink)] line-clamp-3 break-words">
              {title}
            </p>
            {subtitle && (
              <p className="mt-1 text-xs text-[var(--ink-secondary)] line-clamp-2 break-words">
                {subtitle}
              </p>
            )}
          </div>
          <span className="font-mono text-[10px] text-[var(--ink-muted)]">
            暂无发行封面
          </span>
        </div>
      )}
    </div>
  );
}
