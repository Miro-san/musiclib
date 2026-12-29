import { useEffect, useRef } from "react";
import type { ReactNode } from "react";
import { Volume2, VolumeX } from "lucide-react";
import { isReducedMotionPreferred, triggerDetent } from "../../lib/popHaptics";

export type PopWheelItem = {
  id: string;
  label: string;
  meta?: string;
};

export type PopWheelPaneProps = {
  heading: string;
  items: PopWheelItem[];
  selectedId: string;
  onSelect: (id: string) => void;
  onActivateSelected?: (id: string) => void;
  soundEnabled: boolean;
  onToggleSound: () => void;
  footer?: ReactNode;
  rightPeek?: {
    coverUrl?: string;
    title?: string;
    onEnter: () => void;
  };
};

/**
 * 垂直 scroll-snap 棘轮滚轮面板（复用于 Depth 0 馆别滚轮与 Depth 1 维度滚轮）。
 * 选项越过中心吸附线时触发 >= 35ms 节流的机械棘轮震动与可选阻尼短音。
 */
export function PopWheelPane({
  heading,
  items,
  selectedId,
  onSelect,
  onActivateSelected,
  soundEnabled,
  onToggleSound,
  footer,
  rightPeek,
}: PopWheelPaneProps) {
  const viewportRef = useRef<HTMLDivElement | null>(null);
  const itemRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const lastIdxRef = useRef<number>(-1);
  const syncingInitialRef = useRef(true);

  useEffect(() => {
    const targetIdx = items.findIndex((item) => item.id === selectedId);
    if (targetIdx < 0) return;
    lastIdxRef.current = targetIdx;
    const viewport = viewportRef.current;
    const itemEl = itemRefs.current[targetIdx];
    if (!viewport || !itemEl) return;

    const desiredTop =
      itemEl.offsetTop + itemEl.offsetHeight / 2 - viewport.clientHeight / 2;
    viewport.scrollTo({ top: desiredTop, behavior: "auto" });
    const raf = window.requestAnimationFrame(() => {
      syncingInitialRef.current = false;
    });
    return () => window.cancelAnimationFrame(raf);
  }, [items, selectedId]);

  const handleScroll = () => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    const center = viewport.scrollTop + viewport.clientHeight / 2;
    let bestIdx = 0;
    let bestDist = Number.POSITIVE_INFINITY;

    for (let i = 0; i < items.length; i += 1) {
      const el = itemRefs.current[i];
      if (!el) continue;
      const mid = el.offsetTop + el.offsetHeight / 2;
      const dist = Math.abs(mid - center);
      if (dist < bestDist) {
        bestDist = dist;
        bestIdx = i;
      }
    }

    if (bestIdx !== lastIdxRef.current) {
      const shouldHaptic = !syncingInitialRef.current && lastIdxRef.current !== -1;
      lastIdxRef.current = bestIdx;
      if (shouldHaptic) {
        triggerDetent({ soundEnabled });
      }
      const next = items[bestIdx];
      if (next && next.id !== selectedId) {
        onSelect(next.id);
      }
    }
  };

  const handleItemClick = (item: PopWheelItem, idx: number) => {
    if (item.id === selectedId && onActivateSelected) {
      triggerDetent({ soundEnabled });
      onActivateSelected(item.id);
      return;
    }
    const el = itemRefs.current[idx];
    if (el) {
      el.scrollIntoView({
        behavior: isReducedMotionPreferred() ? "auto" : "smooth",
        block: "center",
      });
    }
    triggerDetent({ soundEnabled });
    onSelect(item.id);
  };

  return (
    <section className="pop-rail-pane pop-wheel-pane" aria-label={heading}>
      <div className="pop-wheel-header">
        <h2 className="pop-wheel-heading">{heading}</h2>
        <button
          type="button"
          className="pop-sound-btn"
          aria-pressed={soundEnabled}
          aria-label={soundEnabled ? "关闭棘轮声音" : "开启棘轮声音"}
          onClick={() => {
            const next = !soundEnabled;
            onToggleSound();
            if (next) {
              triggerDetent({ soundEnabled: true });
            }
          }}
        >
          {soundEnabled ? (
            <Volume2 className="h-4 w-4" aria-hidden="true" />
          ) : (
            <VolumeX className="h-4 w-4" aria-hidden="true" />
          )}
        </button>
      </div>

      <div className="pop-wheel-box">
        <div className="pop-wheel-center-line" aria-hidden="true" />
        <div
          ref={viewportRef}
          className="pop-wheel-viewport"
          onScroll={handleScroll}
        >
          <div className="pop-wheel-spacer" aria-hidden="true" />
          {items.map((item, idx) => {
            const active = item.id === selectedId;
            return (
              <button
                key={item.id}
                ref={(el) => {
                  itemRefs.current[idx] = el;
                }}
                type="button"
                className={`pop-wheel-item ${active ? "is-active" : ""}`}
                aria-current={active ? "true" : undefined}
                onClick={() => handleItemClick(item, idx)}
              >
                <span className="truncate">{item.label}</span>
                {item.meta && (
                  <span className="pop-wheel-meta pop-tabular shrink-0">
                    {item.meta}
                  </span>
                )}
              </button>
            );
          })}
          <div className="pop-wheel-spacer" aria-hidden="true" />
        </div>
      </div>

      {footer && <div className="pop-wheel-footer">{footer}</div>}

      {rightPeek && (
        <button
          type="button"
          className="pop-edge-peek-cover"
          aria-label={rightPeek.title ? `返回《${rightPeek.title}》` : "返回画廊"}
          onClick={() => {
            triggerDetent({ soundEnabled });
            rightPeek.onEnter();
          }}
        >
          {rightPeek.coverUrl ? (
            <img src={rightPeek.coverUrl} alt="" width={34} height={200} />
          ) : (
            <span className="pop-edge-peek-blank" aria-hidden="true" />
          )}
        </button>
      )}
    </section>
  );
}
