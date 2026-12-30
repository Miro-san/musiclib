import { useState } from "react";
import type { DataSourceMode } from "../../../types/collection";
import * as Popover from "@radix-ui/react-popover";
import { usePcShellContainer } from "../GalleryShell.tsx";
import type { PcMediaFormat, PcScopeFilters, PcSortMode } from "../types.ts";
import {
  DECADE_ORDER,
  hasActiveScopeFilters,
  MEDIA_OPTIONS,
} from "./recordWallModel.ts";

export type WallHeaderProps = {
  dataSource: DataSourceMode;
  visibleCount: number;
  totalCount: number;
  decadeCounts: Record<string, number>;
  sort: PcSortMode;
  filters: PcScopeFilters;
  onSortChange: (nextSort: PcSortMode) => void;
  onToggleMedia: (media: PcMediaFormat) => void;
  onSelectDecade: (decade: string | null) => void;
  onClearFilters: () => void;
};

const SORT_OPTIONS: ReadonlyArray<{ id: PcSortMode; label: string }> = [
  { id: "added", label: "入藏时间" },
  { id: "artist", label: "按艺人" },
  { id: "decade", label: "按年代" },
];

/**
 * Wall Title Row inside L1 sticky chrome.
 * 3 groups separated by whitespace (zero vertical divider pipes):
 *   1. Count (`tabular-nums` + reserved min-width)
 *   2. Sort segmented control (default: 入藏时间)
 *   3. Inline scope filters (Media capsules + Radix Popover Decade picker)
 *
 * `清除全部` remains mounted in layout flow (visibility toggle) so toggling
 * filters produces 0px horizontal layout shift.
 */
export function WallHeader({
  dataSource,
  visibleCount,
  totalCount,
  decadeCounts,
  sort,
  filters,
  onSortChange,
  onToggleMedia,
  onSelectDecade,
  onClearFilters,
}: WallHeaderProps) {
  const [decadeOpen, setDecadeOpen] = useState(false);
  const shellContainer = usePcShellContainer();
  const hasFilters = hasActiveScopeFilters(filters);

  return (
    <div className="pc-wall-header">
      <div className="pc-wall-header-left">
        <span className="pc-wall-count" aria-live="polite">
          {dataSource === "synthetic" ? "合成样本" : "全部收藏"} · {visibleCount} 张
        </span>
        <div
          className="pc-sort-segment"
          role="group"
          aria-label="排序方式"
        >
          {SORT_OPTIONS.map((opt) => {
            const active = sort === opt.id;
            return (
              <button
                key={opt.id}
                type="button"
                className={`pc-sort-btn${active ? " is-active" : ""}`}
                aria-pressed={active}
                onClick={() => onSortChange(opt.id)}
              >
                {opt.label}
              </button>
            );
          })}
        </div>
      </div>

      <div
        className="pc-inline-filters"
        role="group"
        aria-label="范围筛选"
      >
        <button
          type="button"
          className={`pc-clear-filters-btn${hasFilters ? "" : " is-hidden"}`}
          tabIndex={hasFilters ? 0 : -1}
          aria-hidden={!hasFilters}
          disabled={!hasFilters}
          onClick={onClearFilters}
        >
          清除全部
        </button>

        <div className="pc-media-capsules">
          {MEDIA_OPTIONS.map((media) => {
            const active = filters.media.includes(media);
            return (
              <button
                key={media}
                type="button"
                className={`pc-media-capsule${active ? " is-active" : ""}`}
                aria-pressed={active}
                onClick={() => onToggleMedia(media)}
              >
                {media}
              </button>
            );
          })}
        </div>

        <Popover.Root open={decadeOpen} onOpenChange={setDecadeOpen}>
          <Popover.Trigger asChild>
            <button
              type="button"
              className={`pc-decade-trigger${filters.decade ? " is-active" : ""}`}
              aria-haspopup="listbox"
              aria-expanded={decadeOpen}
            >
              <span>{filters.decade ?? "年代"}</span>
              <span className="pc-decade-caret" aria-hidden="true">
                ▾
              </span>
            </button>
          </Popover.Trigger>
          <Popover.Portal container={shellContainer ?? undefined}>
            <Popover.Content
              className="pc-decade-popover"
              side="bottom"
              align="end"
              sideOffset={8}
              collisionPadding={16}
            >
              <div role="listbox" aria-label="年代筛选">
                <button
                  type="button"
                  role="option"
                  aria-selected={filters.decade === null}
                  className={`pc-decade-option${filters.decade === null ? " is-selected" : ""}`}
                  onClick={() => {
                    setDecadeOpen(false);
                    onSelectDecade(null);
                  }}
                >
                  <span>全部年代</span>
                  <span className="pc-decade-option-count">{totalCount}</span>
                </button>
                {DECADE_ORDER.map((decade) => {
                  const selected = filters.decade === decade;
                  return (
                    <button
                      key={decade}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      className={`pc-decade-option${selected ? " is-selected" : ""}`}
                      onClick={() => {
                        setDecadeOpen(false);
                        onSelectDecade(decade);
                      }}
                    >
                      <span>{decade}</span>
                      <span className="pc-decade-option-count">
                        {decadeCounts[decade] ?? 0}
                      </span>
                    </button>
                  );
                })}
              </div>
            </Popover.Content>
          </Popover.Portal>
        </Popover.Root>
      </div>
    </div>
  );
}
