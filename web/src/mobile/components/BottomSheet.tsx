import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  computeSheetPullOffset,
  shouldDismissSheet,
  shouldStartSheetPull,
} from "../sheetGesture";

interface BottomSheetProps {
  open?: boolean;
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

const SHEET_EXIT_MS = 190;

/**
 * Mobile V5.4 floating smoked-glass bottom sheet with pull-down-to-dismiss
 * and crisp enter/exit transitions. Registers native `touchmove` with
 * `{ passive: false }` so `preventDefault()` genuinely prevents background
 * scroll bleed on iOS Safari.
 */
export function BottomSheet({
  open = true,
  onClose,
  ariaLabel,
  children,
}: BottomSheetProps) {
  const panelRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<DragState | null>(null);
  const onCloseRef = useRef(onClose);
  const exitTimerRef = useRef<number | null>(null);
  const [pullY, setPullY] = useState(0);
  const [isDragging, setIsDragging] = useState(false);
  const [shouldRender, setShouldRender] = useState(open);
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    let raf1 = 0;
    let raf2 = 0;
    if (open) {
      if (exitTimerRef.current !== null) {
        window.clearTimeout(exitTimerRef.current);
        exitTimerRef.current = null;
      }
      setShouldRender(true);
      raf1 = window.requestAnimationFrame(() => {
        raf2 = window.requestAnimationFrame(() => {
          setVisible(true);
        });
      });
    } else if (shouldRender) {
      setVisible(false);
      exitTimerRef.current = window.setTimeout(() => {
        exitTimerRef.current = null;
        setShouldRender(false);
        setPullY(0);
        setIsDragging(false);
      }, SHEET_EXIT_MS);
    }
    return () => {
      if (raf1) window.cancelAnimationFrame(raf1);
      if (raf2) window.cancelAnimationFrame(raf2);
    };
  }, [open, shouldRender]);

  useEffect(() => {
    return () => {
      if (exitTimerRef.current !== null) {
        window.clearTimeout(exitTimerRef.current);
        exitTimerRef.current = null;
      }
    };
  }, []);

  useEffect(() => {
    if (!shouldRender) return;
    const panel = panelRef.current;
    if (!panel) return;

    const resetDrag = () => {
      dragRef.current = null;
      setIsDragging(false);
      setPullY(0);
    };

    const handleTouchStart = (e: TouchEvent) => {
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

    const handleTouchMove = (e: TouchEvent) => {
      e.stopPropagation();
      const drag = dragRef.current;
      const t = e.touches[0];
      if (!drag || !t) return;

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

    const handleTouchEnd = (e: TouchEvent) => {
      e.stopPropagation();
      const drag = dragRef.current;
      if (!drag) return;
      const elapsed = Math.max(1, Date.now() - drag.startTime);
      const dy = drag.lastDy;
      const velocityPxPerMs = dy / elapsed;
      const shouldClose = drag.dragging && shouldDismissSheet({ dy, velocityPxPerMs });
      resetDrag();
      if (shouldClose) {
        onCloseRef.current();
      }
    };

    panel.addEventListener("touchstart", handleTouchStart, { passive: true });
    panel.addEventListener("touchmove", handleTouchMove, { passive: false });
    panel.addEventListener("touchend", handleTouchEnd, { passive: true });
    panel.addEventListener("touchcancel", resetDrag, { passive: true });

    return () => {
      panel.removeEventListener("touchstart", handleTouchStart);
      panel.removeEventListener("touchmove", handleTouchMove);
      panel.removeEventListener("touchend", handleTouchEnd);
      panel.removeEventListener("touchcancel", resetDrag);
    };
  }, [shouldRender]);

  if (!shouldRender) return null;

  return (
    <div
      className={`ml-sheet-backdrop ${visible ? "is-open" : ""}`}
      aria-hidden={!visible}
      onClick={onClose}
      onTouchStart={(e) => e.stopPropagation()}
      onTouchEnd={(e) => e.stopPropagation()}
    >
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        className={`ml-sheet-panel ${visible ? "is-open" : ""}`}
        style={
          pullY > 0
            ? {
                transform: `translateY(${pullY}px)`,
                transition: isDragging ? "none" : "transform var(--dur-mid) var(--spring-sheet)",
              }
            : undefined
        }
        onClick={(e) => e.stopPropagation()}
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
