import { useRef, useState, type ReactNode } from "react";
import {
  computeSheetPullOffset,
  shouldDismissSheet,
  shouldStartSheetPull,
} from "../sheetGesture";

interface BottomSheetProps {
  onClose: () => void;
  ariaLabel?: string;
  children: ReactNode;
}

type DragState = {
  startX: number;
  startY: number;
  startTime: number;
  startedOnHandle: boolean;
  dragging: boolean;
  lastDy: number;
};

/**
 * Mobile V5.3 bottom sheet with pull-down-to-dismiss and scroll arbitration.
 * - Stops touch propagation so dragging inside the sheet never triggers
 *   DetailLayer's left-edge swipe-back gesture.
 * - Only pulls the sheet down when `panel.scrollTop <= 0` or dragging from the
 *   grabber handle bar; otherwise lets native vertical scrolling win.
 */
export function BottomSheet({ onClose, ariaLabel, children }: BottomSheetProps) {
  const panelRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<DragState | null>(null);
  const [pullY, setPullY] = useState(0);
  const [isDragging, setIsDragging] = useState(false);

  const resetDrag = () => {
    dragRef.current = null;
    setIsDragging(false);
    setPullY(0);
  };

  const handleTouchStart = (e: React.TouchEvent<HTMLDivElement>) => {
    e.stopPropagation();
    const t = e.touches[0];
    if (!t) return;
    const target = e.target as HTMLElement | null;
    const startedOnHandle = Boolean(target?.closest("[data-sheet-handle='true']"));
    dragRef.current = {
      startX: t.clientX,
      startY: t.clientY,
      startTime: Date.now(),
      startedOnHandle,
      dragging: false,
      lastDy: 0,
    };
  };

  const handleTouchMove = (e: React.TouchEvent<HTMLDivElement>) => {
    e.stopPropagation();
    const drag = dragRef.current;
    const t = e.touches[0];
    const panel = panelRef.current;
    if (!drag || !t || !panel) return;

    const dx = t.clientX - drag.startX;
    const dy = t.clientY - drag.startY;
    drag.lastDy = dy;

    if (!drag.dragging) {
      if (
        shouldStartSheetPull({
          scrollTop: panel.scrollTop,
          startedOnHandle: drag.startedOnHandle,
          dx,
          dy,
        })
      ) {
        drag.dragging = true;
        setIsDragging(true);
      } else {
        return;
      }
    }

    if (drag.dragging) {
      const offset = computeSheetPullOffset(dy);
      setPullY(offset);
      if (offset > 0 && e.cancelable) {
        e.preventDefault();
      }
    }
  };

  const handleTouchEnd = (e: React.TouchEvent<HTMLDivElement>) => {
    e.stopPropagation();
    const drag = dragRef.current;
    if (!drag) return;
    const elapsed = Math.max(1, Date.now() - drag.startTime);
    const dy = drag.lastDy;
    const velocityPxPerMs = dy / elapsed;
    const shouldClose = drag.dragging && shouldDismissSheet({ dy, velocityPxPerMs });
    resetDrag();
    if (shouldClose) {
      onClose();
    }
  };

  return (
    <div
      className="ml-sheet-backdrop"
      onClick={onClose}
      onTouchStart={(e) => e.stopPropagation()}
      onTouchEnd={(e) => e.stopPropagation()}
    >
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        className="ml-sheet-panel space-y-3"
        style={
          pullY > 0
            ? {
                transform: `translateY(${pullY}px)`,
                transition: isDragging ? "none" : "transform 200ms var(--spring-sheet)",
              }
            : undefined
        }
        onClick={(e) => e.stopPropagation()}
        onTouchStart={handleTouchStart}
        onTouchMove={handleTouchMove}
        onTouchEnd={handleTouchEnd}
        onTouchCancel={resetDrag}
      >
        <div
          data-sheet-handle="true"
          className="ml-sheet-handle-zone"
          aria-hidden="true"
        >
          <span className="ml-sheet-handle" />
        </div>
        {children}
      </div>
    </div>
  );
}
