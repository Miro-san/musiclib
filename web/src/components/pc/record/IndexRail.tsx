import { useCallback, useEffect, useState } from "react";
import type { PcSortMode } from "../types.ts";
import type { IndexRailBucket } from "./recordWallModel.ts";

export type IndexRailProps = {
  buckets: IndexRailBucket[] | null;
  sort: PcSortMode;
  onJumpToBucket: (bucket: IndexRailBucket) => void;
};

type TooltipState = {
  bucket: IndexRailBucket;
  top: number;
  right: number;
};

/**
 * Right Index Rail (on-demand):
 *   - Hidden in default `入藏时间` sort (buckets === null).
 *   - Fades in (200ms) in `按艺人` (A–Z + `#`) or `按年代` (`2020s`..`1950s` + `缺年份`).
 *   - Positioned away from the system scrollbar; L3 tooltip shows facts only.
 */
export function IndexRail({ buckets, sort, onJumpToBucket }: IndexRailProps) {
  const [tooltip, setTooltip] = useState<TooltipState | null>(null);
  const visible = buckets !== null && buckets.length > 0;
  const isDecade = sort === "decade";

  const showTooltip = useCallback(
    (bucket: IndexRailBucket, el: HTMLElement) => {
      if (bucket.count === 0) return;
      const rect = el.getBoundingClientRect();
      const top = Math.max(
        108,
        Math.min(window.innerHeight - 64, rect.top + rect.height / 2 - 20)
      );
      const right = Math.max(48, window.innerWidth - rect.left + 10);
      setTooltip({ bucket, top, right });
    },
    []
  );

  const hideTooltip = useCallback(() => {
    setTooltip(null);
  }, []);

  useEffect(() => {
    setTooltip(null);
  }, [buckets, sort]);

  useEffect(() => {
    if (!tooltip) return;
    window.addEventListener("scroll", hideTooltip, { passive: true });
    return () => window.removeEventListener("scroll", hideTooltip);
  }, [tooltip, hideTooltip]);

  return (
    <>
      <aside
        className={`pc-index-rail${visible ? " is-visible" : ""}${isDecade ? " is-decade" : ""}`}
        aria-hidden={!visible}
        aria-label="快速索引标尺"
        onMouseLeave={hideTooltip}
      >
        {visible &&
          buckets.map((bucket) => {
            const isEmpty = bucket.count === 0;
            return (
              <button
                key={bucket.key}
                type="button"
                className={`pc-rail-tick${isEmpty ? " is-empty" : ""}`}
                disabled={isEmpty}
                tabIndex={isEmpty ? -1 : 0}
                aria-label={`${bucket.key} (${bucket.count} 张)`}
                onMouseEnter={(e) => showTooltip(bucket, e.currentTarget)}
                onFocus={(e) => showTooltip(bucket, e.currentTarget)}
                onBlur={hideTooltip}
                onClick={() => {
                  hideTooltip();
                  onJumpToBucket(bucket);
                }}
              >
                {bucket.key}
              </button>
            );
          })}
      </aside>

      <div
        className={`pc-rail-tooltip${tooltip ? " is-visible" : ""}`}
        role="tooltip"
        aria-hidden={!tooltip}
        style={
          tooltip
            ? { top: `${tooltip.top}px`, right: `${tooltip.right}px` }
            : undefined
        }
      >
        {tooltip && (
          <>
            <span className="pc-rail-tooltip-badge">{tooltip.bucket.key}</span>
            <span className="pc-rail-tooltip-title">
              {tooltip.bucket.tooltipText}
            </span>
          </>
        )}
      </div>
    </>
  );
}
