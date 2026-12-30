import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
} from "react";
import { createPortal } from "react-dom";
import { usePcShellContainer } from "../GalleryShell.tsx";
import type { PcSortMode } from "../types.ts";
import {
  isPointInSafeTriangle,
  type IndexRailArtistEntry,
  type IndexRailBucket,
  type Point2D,
} from "./recordWallModel.ts";

export type IndexRailProps = {
  buckets: IndexRailBucket[] | null;
  sort: PcSortMode;
  onJumpToBucket: (bucket: IndexRailBucket) => void;
  onSelectArtist?: (artist: IndexRailArtistEntry) => void;
};

type TooltipState = {
  bucket: IndexRailBucket;
  top: number;
  right: number;
};

type PickerState = {
  bucket: IndexRailBucket;
  top: number;
  right: number;
  locked: boolean;
  focusFirstOnOpen: boolean;
};

const HOVER_OPEN_DELAY_MS = 80;
const HOVER_CLOSE_DELAY_MS = 160;
const PICKER_WIDTH_FALLBACK = 248;
const PICKER_MAX_HEIGHT_FALLBACK = 320;
const PICKER_BOTTOM_SAFE_GAP = 68; // clears bottom-right 设计注释 trigger

function computePickerCoords(tickEl: HTMLElement): { top: number; right: number } {
  const rect = tickEl.getBoundingClientRect();
  const chrome = document.querySelector<HTMLElement>(".pc-chrome-l1");
  const chromeBottom = chrome ? chrome.getBoundingClientRect().bottom : 98;
  const maxH = Math.min(PICKER_MAX_HEIGHT_FALLBACK, window.innerHeight * 0.5);
  const desiredTop = rect.top - 12;
  const minTop = chromeBottom + 12;
  const maxTop = Math.max(minTop, window.innerHeight - maxH - PICKER_BOTTOM_SAFE_GAP);
  const top = Math.max(minTop, Math.min(maxTop, desiredTop));
  const right = Math.max(48, window.innerWidth - rect.left + 10);
  return { top, right };
}

/**
 * Right Index Rail (on-demand):
 *   - Hidden in default `入藏时间` sort (`buckets === null`).
 *   - Fades in (200ms) in `按艺人` (A–Z + `#`) or `按年代` (`2020s`..`1950s` + `缺年份`).
 *   - When `按艺人` bucket has >= 2 unique artists (by `artistKey`), hover (80ms debounce)
 *     or click opens an interactive L3 opaque artist picker popover with safe-aim
 *     triangle corridor, transparent hover bridge, and full keyboard support.
 *   - When bucket has 1 artist (or in decade mode), shows static L3 tooltip & jumps directly.
 */
export function IndexRail({
  buckets,
  sort,
  onJumpToBucket,
  onSelectArtist,
}: IndexRailProps) {
  const shellContainer = usePcShellContainer();
  const [tooltip, setTooltip] = useState<TooltipState | null>(null);
  const [picker, setPicker] = useState<PickerState | null>(null);
  const [activeArtistIdx, setActiveArtistIdx] = useState(0);

  const railRef = useRef<HTMLElement | null>(null);
  const pickerRef = useRef<HTMLDivElement | null>(null);
  const tickRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const openTimerRef = useRef<number | null>(null);
  const closeTimerRef = useRef<number | null>(null);
  const lastPointerRef = useRef<Point2D | null>(null);
  const pickerStateRef = useRef<PickerState | null>(null);
  pickerStateRef.current = picker;

  const visible = buckets !== null && buckets.length > 0;
  const isDecade = sort === "decade";

  const clearTimers = useCallback(() => {
    if (openTimerRef.current !== null) {
      window.clearTimeout(openTimerRef.current);
      openTimerRef.current = null;
    }
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  }, []);

  const closeAll = useCallback(
    (restoreFocusToKey?: string) => {
      clearTimers();
      setTooltip(null);
      setPicker(null);
      if (restoreFocusToKey) {
        const btn = tickRefs.current.get(restoreFocusToKey);
        btn?.focus({ preventScroll: true });
      }
    },
    [clearTimers]
  );

  const scheduleClosePicker = useCallback(() => {
    if (pickerStateRef.current?.locked) return;
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
    }
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null;
      if (!pickerStateRef.current?.locked) {
        setPicker(null);
      }
    }, HOVER_CLOSE_DELAY_MS);
  }, []);

  const cancelCloseTimer = useCallback(() => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  }, []);

  const isMultiArtistBucket = useCallback(
    (bucket: IndexRailBucket) => !isDecade && bucket.artists.length >= 2,
    [isDecade]
  );

  const openPickerForBucket = useCallback(
    (
      bucket: IndexRailBucket,
      el: HTMLElement,
      opts: { locked: boolean; focusFirstOnOpen: boolean }
    ) => {
      clearTimers();
      setTooltip(null);
      const { top, right } = computePickerCoords(el);
      setActiveArtistIdx(0);
      setPicker({
        bucket,
        top,
        right,
        locked: opts.locked,
        focusFirstOnOpen: opts.focusFirstOnOpen,
      });
    },
    [clearTimers]
  );

  const showTooltipForBucket = useCallback(
    (bucket: IndexRailBucket, el: HTMLElement) => {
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

  const shouldDeferForSafeTriangle = useCallback((pointer: Point2D | null) => {
    const curPicker = pickerStateRef.current;
    const popEl = pickerRef.current;
    if (!curPicker || !popEl || !pointer) return false;
    const prev = lastPointerRef.current;
    if (!prev) return false;
    const rect = popEl.getBoundingClientRect();
    // Moving rightward into the rail or stationary should not trigger safe aim.
    if (pointer.x >= rect.right + 48 || pointer.x > prev.x + 2) return false;
    const topRight: Point2D = { x: rect.right, y: rect.top - 12 };
    const bottomRight: Point2D = { x: rect.right, y: rect.bottom + 12 };
    return isPointInSafeTriangle(pointer, prev, topRight, bottomRight);
  }, []);

  const handleTickMouseEnter = useCallback(
    (bucket: IndexRailBucket, el: HTMLElement, pointer: Point2D) => {
      if (bucket.count === 0) return;
      cancelCloseTimer();

      const curPicker = pickerStateRef.current;
      if (curPicker?.locked) return;

      if (curPicker && curPicker.bucket.key === bucket.key) {
        lastPointerRef.current = pointer;
        return;
      }

      if (curPicker && shouldDeferForSafeTriangle(pointer)) {
        lastPointerRef.current = pointer;
        return;
      }
      lastPointerRef.current = pointer;

      if (isMultiArtistBucket(bucket)) {
        if (openTimerRef.current !== null) {
          window.clearTimeout(openTimerRef.current);
        }
        openTimerRef.current = window.setTimeout(() => {
          openTimerRef.current = null;
          openPickerForBucket(bucket, el, {
            locked: false,
            focusFirstOnOpen: false,
          });
        }, HOVER_OPEN_DELAY_MS);
      } else {
        if (openTimerRef.current !== null) {
          window.clearTimeout(openTimerRef.current);
          openTimerRef.current = null;
        }
        setPicker(null);
        showTooltipForBucket(bucket, el);
      }
    },
    [
      cancelCloseTimer,
      shouldDeferForSafeTriangle,
      isMultiArtistBucket,
      openPickerForBucket,
      showTooltipForBucket,
    ]
  );

  // Track pointer position when picker is open for safe-aim triangle check.
  useEffect(() => {
    if (!picker) {
      lastPointerRef.current = null;
      return;
    }
    const onMove = (e: MouseEvent) => {
      lastPointerRef.current = { x: e.clientX, y: e.clientY };
    };
    window.addEventListener("mousemove", onMove, { passive: true });
    return () => window.removeEventListener("mousemove", onMove);
  }, [picker]);

  // Focus first artist item when opened via keyboard.
  useEffect(() => {
    if (!picker || !picker.focusFirstOnOpen) return;
    const raf = window.requestAnimationFrame(() => {
      const first = pickerRef.current?.querySelector<HTMLButtonElement>(
        ".pc-rail-picker-item"
      );
      first?.focus({ preventScroll: true });
    });
    return () => window.cancelAnimationFrame(raf);
  }, [picker]);

  // Reset when sort or buckets change.
  useEffect(() => {
    closeAll();
  }, [buckets, sort, closeAll]);

  // Close on scroll, outside click, or Escape.
  useEffect(() => {
    if (!tooltip && !picker) return;
    const onScroll = () => closeAll();
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (railRef.current?.contains(target)) return;
      if (pickerRef.current?.contains(target)) return;
      closeAll();
    };
    const onKeyDown = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape" && pickerStateRef.current) {
        e.preventDefault();
        e.stopPropagation();
        closeAll(pickerStateRef.current.bucket.key);
      }
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    document.addEventListener("mousedown", onPointerDown);
    window.addEventListener("keydown", onKeyDown, true);
    return () => {
      window.removeEventListener("scroll", onScroll);
      document.removeEventListener("mousedown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown, true);
    };
  }, [tooltip, picker, closeAll]);

  useEffect(() => clearTimers, [clearTimers]);

  const handleSelectArtistEntry = useCallback(
    (artist: IndexRailArtistEntry) => {
      closeAll();
      if (onSelectArtist) {
        onSelectArtist(artist);
      }
    },
    [closeAll, onSelectArtist]
  );

  const handleTickKeyDown = (
    e: KeyboardEvent<HTMLButtonElement>,
    bucket: IndexRailBucket
  ) => {
    const enabledBuckets = (buckets ?? []).filter((b) => b.count > 0);
    const curIdx = enabledBuckets.findIndex((b) => b.key === bucket.key);

    if (e.key === "ArrowDown") {
      e.preventDefault();
      const next = enabledBuckets[(curIdx + 1) % enabledBuckets.length];
      if (next) tickRefs.current.get(next.key)?.focus();
      return;
    }
    if (e.key === "ArrowUp") {
      e.preventDefault();
      const prev =
        enabledBuckets[
          (curIdx - 1 + enabledBuckets.length) % enabledBuckets.length
        ];
      if (prev) tickRefs.current.get(prev.key)?.focus();
      return;
    }

    if (isMultiArtistBucket(bucket)) {
      if (e.key === "ArrowLeft" || e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        openPickerForBucket(bucket, e.currentTarget, {
          locked: true,
          focusFirstOnOpen: true,
        });
      }
    }
  };

  const handlePickerKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (!picker) return;
    const items = Array.from(
      pickerRef.current?.querySelectorAll<HTMLButtonElement>(
        ".pc-rail-picker-item"
      ) ?? []
    );
    if (items.length === 0) return;

    if (e.key === "ArrowDown") {
      e.preventDefault();
      const next = (activeArtistIdx + 1) % items.length;
      setActiveArtistIdx(next);
      items[next]?.focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      const prev = (activeArtistIdx - 1 + items.length) % items.length;
      setActiveArtistIdx(prev);
      items[prev]?.focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      setActiveArtistIdx(0);
      items[0]?.focus();
    } else if (e.key === "End") {
      e.preventDefault();
      const last = items.length - 1;
      setActiveArtistIdx(last);
      items[last]?.focus();
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      closeAll(picker.bucket.key);
    }
  };

  const pickerId = "pc-rail-artist-picker";

  return (
    <>
      <aside
        ref={railRef}
        className={`pc-index-rail${visible ? " is-visible" : ""}${isDecade ? " is-decade" : ""}`}
        aria-hidden={!visible}
        aria-label="快速索引标尺"
        onMouseLeave={() => {
          if (openTimerRef.current !== null) {
            window.clearTimeout(openTimerRef.current);
            openTimerRef.current = null;
          }
          setTooltip(null);
          scheduleClosePicker();
        }}
      >
        {visible &&
          buckets.map((bucket) => {
            const isEmpty = bucket.count === 0;
            const multi = isMultiArtistBucket(bucket);
            const isOpen = picker?.bucket.key === bucket.key;
            return (
              <button
                key={bucket.key}
                ref={(el) => {
                  if (el) tickRefs.current.set(bucket.key, el);
                  else tickRefs.current.delete(bucket.key);
                }}
                type="button"
                className={`pc-rail-tick${isEmpty ? " is-empty" : ""}${isOpen ? " is-active" : ""}`}
                disabled={isEmpty}
                tabIndex={isEmpty ? -1 : 0}
                aria-label={`${bucket.key} (${bucket.count} 张${multi ? `，${bucket.artists.length} 位艺人` : ""})`}
                aria-haspopup={multi ? "listbox" : undefined}
                aria-expanded={multi ? isOpen : undefined}
                aria-controls={multi && isOpen ? pickerId : undefined}
                onMouseEnter={(e) =>
                  handleTickMouseEnter(bucket, e.currentTarget, {
                    x: e.clientX,
                    y: e.clientY,
                  })
                }
                onFocus={(e) => {
                  if (multi) {
                    showTooltipForBucket(bucket, e.currentTarget);
                  } else {
                    setPicker(null);
                    showTooltipForBucket(bucket, e.currentTarget);
                  }
                }}
                onBlur={() => setTooltip(null)}
                onKeyDown={(e) => handleTickKeyDown(e, bucket)}
                onClick={(e) => {
                  if (multi) {
                    if (isOpen && picker?.locked) {
                      closeAll();
                    } else {
                      openPickerForBucket(bucket, e.currentTarget, {
                        locked: true,
                        focusFirstOnOpen: false,
                      });
                    }
                    return;
                  }
                  closeAll();
                  onJumpToBucket(bucket);
                }}
              >
                {bucket.key}
              </button>
            );
          })}
      </aside>

      <div
        className={`pc-rail-tooltip${tooltip && !picker ? " is-visible" : ""}`}
        role="tooltip"
        aria-hidden={!tooltip || Boolean(picker)}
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

      {picker &&
        shellContainer &&
        createPortal(
          <div
            ref={pickerRef}
            id={pickerId}
            className="pc-rail-picker"
            style={{
              top: `${picker.top}px`,
              right: `${picker.right}px`,
              width: `${PICKER_WIDTH_FALLBACK}px`,
            }}
            onMouseEnter={cancelCloseTimer}
            onMouseLeave={scheduleClosePicker}
            onKeyDown={handlePickerKeyDown}
          >
            <div className="pc-rail-picker-header">
              <span className="pc-rail-tooltip-badge">{picker.bucket.key}</span>
              <span className="pc-rail-picker-summary">
                {picker.bucket.artists.length} 位艺人 · {picker.bucket.count} 张
              </span>
            </div>
            <div
              className="pc-rail-picker-list"
              role="listbox"
              aria-label={`${picker.bucket.key} 下的艺人`}
            >
              {picker.bucket.artists.map((artist, idx) => (
                <button
                  key={artist.artistKey}
                  type="button"
                  role="option"
                  aria-selected={idx === activeArtistIdx}
                  className={`pc-rail-picker-item${idx === activeArtistIdx ? " is-active" : ""}`}
                  title={artist.name}
                  onMouseEnter={() => setActiveArtistIdx(idx)}
                  onFocus={() => setActiveArtistIdx(idx)}
                  onClick={() => handleSelectArtistEntry(artist)}
                >
                  <span className="pc-rail-picker-name-wrap">
                    <span className="pc-rail-picker-name">{artist.name}</span>
                    {artist.disambiguator && (
                      <span className="pc-rail-picker-sub">
                        {artist.disambiguator}
                      </span>
                    )}
                  </span>
                  <span className="pc-rail-picker-count">
                    {artist.albumCount} 张
                  </span>
                </button>
              ))}
            </div>
          </div>,
          shellContainer
        )}
    </>
  );
}
