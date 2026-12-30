import {
  useEffect,
  useRef,
  useState,
  type CSSProperties,
} from "react";
import { createPortal } from "react-dom";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { X } from "lucide-react";
import type { DataSourceMode } from "../../../types/collection.ts";
import { usePcShellContainer } from "../GalleryShell.tsx";
import { usePcCoverColor } from "../hooks/usePcCoverColor.ts";
import type { PcRecordAlbum, PcRecordTrack } from "../types.ts";
import { RecordDetailContent } from "./RecordDetailContent.tsx";

export type RecordDetailOverlayProps = {
  album: PcRecordAlbum | null;
  dataSource: DataSourceMode;
  highlightCopyId?: string;
  revealRipCopyId?: string;
  revealRipNonce?: number;
  cmdkOpen: boolean;
  onClose: () => void;
  onOpenArtist: (album: PcRecordAlbum) => void;
  onOpenLabel: (labelName: string) => void;
};

const FOCUSABLE_SELECTOR = [
  "a[href]",
  "button:not(:disabled)",
  "input:not(:disabled)",
  "select:not(:disabled)",
  "textarea:not(:disabled)",
  '[tabindex]:not([tabindex="-1"])',
].join(",");

/**
 * Centered Non-Fullscreen Desktop Detail Overlay (`>=1024px`).
 * - Portaled strictly inside `.pc-gallery-shell` via `usePcShellContainer()`.
 * - Opaque L3 surface (`--pc-surface-l3`) + subtle cover-hue top wash; zero `backdrop-filter`.
 * - Layered at `--pc-z-detail-overlay` (70), safely below `⌘K` (80).
 * - Uses native `inert` on background shell chrome/stage + lightweight focus trap + scroll lock.
 * - `Esc` closes in-overlay lyric reader first, then closes the overlay.
 */
export function RecordDetailOverlay({
  album,
  dataSource,
  highlightCopyId,
  revealRipCopyId,
  revealRipNonce,
  cmdkOpen,
  onClose,
  onOpenArtist,
  onOpenLabel,
}: RecordDetailOverlayProps) {
  const shellContainer = usePcShellContainer();
  const reducedMotion = useReducedMotion();
  const glowHex = usePcCoverColor(album?.coverUrl, album?.dominantRgb);
  const open = album !== null;

  const dialogRef = useRef<HTMLDivElement | null>(null);
  const closeBtnRef = useRef<HTMLButtonElement | null>(null);
  const rightColumnRef = useRef<HTMLDivElement | null>(null);
  const prevFocusRef = useRef<HTMLElement | null>(null);
  const pointerDownOnBackdropRef = useRef(false);
  const isComposingRef = useRef(false);
  const cmdkOpenRef = useRef(cmdkOpen);
  cmdkOpenRef.current = cmdkOpen;

  const [activeLyricTrack, setActiveLyricTrack] =
    useState<PcRecordTrack | null>(null);
  const activeLyricRef = useRef<PcRecordTrack | null>(null);
  activeLyricRef.current = activeLyricTrack;

  useEffect(() => {
    setActiveLyricTrack(null);
  }, [album?.id]);

  // Scroll lock without horizontal jitter (compensate only if clientWidth actually changed).
  useEffect(() => {
    if (!open || typeof document === "undefined") return;
    const html = document.documentElement;
    const prevOverflow = html.style.overflow;
    const prevPadRight = html.style.paddingRight;
    const prevWidth = html.clientWidth;

    html.style.overflow = "hidden";
    const delta = html.clientWidth - prevWidth;
    if (delta > 0) {
      const currentPad =
        Number.parseFloat(window.getComputedStyle(html).paddingRight) || 0;
      html.style.paddingRight = `${currentPad + delta}px`;
    }

    return () => {
      html.style.overflow = prevOverflow;
      html.style.paddingRight = prevPadRight;
    };
  }, [open]);

  // Apply native `inert` to shell background layers (never `.pc-cmdk-backdrop`).
  useEffect(() => {
    if (!open || !shellContainer) return;
    const targets = Array.from(
      shellContainer.querySelectorAll<HTMLElement>(
        ".pc-chrome-l1, .pc-hall-stage, .pc-notes-trigger, .pc-index-rail"
      )
    );
    const prevStates = targets.map((el) => ({
      el,
      inert: el.hasAttribute("inert"),
    }));
    for (const el of targets) {
      el.setAttribute("inert", "");
    }
    return () => {
      for (const { el, inert } of prevStates) {
        if (!inert) el.removeAttribute("inert");
      }
    };
  }, [open, shellContainer]);

  // Save & restore focus around overlay lifecycle.
  useEffect(() => {
    if (!open) return;
    prevFocusRef.current = document.activeElement as HTMLElement | null;
    const raf = window.requestAnimationFrame(() => {
      if (!cmdkOpenRef.current) {
        closeBtnRef.current?.focus({ preventScroll: true });
      }
    });
    return () => {
      window.cancelAnimationFrame(raf);
      const prev = prevFocusRef.current;
      prevFocusRef.current = null;
      if (prev && prev.isConnected) {
        window.requestAnimationFrame(() => {
          prev.focus({ preventScroll: true });
        });
      }
    };
  }, [open]);

  // Auto-scroll highlighted copy into view inside right column.
  useEffect(() => {
    if (!open || !highlightCopyId) return;
    const timer = window.setTimeout(() => {
      const container = rightColumnRef.current;
      if (!container) return;
      const target = container.querySelector<HTMLElement>(
        `[data-copy-id="${CSS.escape(highlightCopyId)}"]`
      );
      if (target) {
        target.scrollIntoView({ block: "center", behavior: "instant" });
      }
    }, 30);
    return () => window.clearTimeout(timer);
  }, [open, album?.id, highlightCopyId, revealRipNonce]);

  // Keyboard: Esc layering (⌘K -> lyric reader -> overlay) & Tab focus trap.
  useEffect(() => {
    if (!open) return;

    const onCompositionStart = () => {
      isComposingRef.current = true;
    };
    const onCompositionEnd = () => {
      isComposingRef.current = false;
    };

    const onKeyDown = (event: KeyboardEvent) => {
      if (cmdkOpenRef.current) return;
      if (
        event.isComposing ||
        isComposingRef.current ||
        event.keyCode === 229
      ) {
        return;
      }

      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        if (activeLyricRef.current !== null) {
          setActiveLyricTrack(null);
        } else {
          onClose();
        }
        return;
      }

      if (event.key === "Tab" && dialogRef.current) {
        const focusables = Array.from(
          dialogRef.current.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)
        ).filter((el) => el.offsetParent !== null);
        if (focusables.length === 0) return;
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        const active = document.activeElement as HTMLElement | null;
        if (event.shiftKey) {
          if (!active || active === first || !dialogRef.current.contains(active)) {
            event.preventDefault();
            last.focus();
          }
        } else {
          if (!active || active === last || !dialogRef.current.contains(active)) {
            event.preventDefault();
            first.focus();
          }
        }
      }
    };

    document.addEventListener("compositionstart", onCompositionStart);
    document.addEventListener("compositionend", onCompositionEnd);
    window.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("compositionstart", onCompositionStart);
      document.removeEventListener("compositionend", onCompositionEnd);
      window.removeEventListener("keydown", onKeyDown, true);
    };
  }, [open, onClose]);

  if (!shellContainer) {
    return null;
  }

  const dialogStyle = {
    "--pc-booth-glow-color": glowHex,
  } as CSSProperties;

  return createPortal(
    <AnimatePresence>
      {album && (
        <motion.div
          key="pc-detail-backdrop"
          className="pc-detail-backdrop"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{
            duration: reducedMotion ? 0.15 : 0.16,
            ease: [0.2, 0, 0, 1],
          }}
          onPointerDown={(e) => {
            pointerDownOnBackdropRef.current = e.target === e.currentTarget;
          }}
          onClick={(e) => {
            if (
              pointerDownOnBackdropRef.current &&
              e.target === e.currentTarget
            ) {
              onClose();
            }
            pointerDownOnBackdropRef.current = false;
          }}
        >
          <motion.div
            ref={dialogRef}
            className="pc-detail-dialog"
            style={dialogStyle}
            role="dialog"
            aria-modal="true"
            aria-label={album.title}
            initial={
              reducedMotion
                ? false
                : { scale: 0.975, y: 8 }
            }
            animate={
              reducedMotion
                ? undefined
                : { scale: 1, y: 0 }
            }
            exit={
              reducedMotion
                ? undefined
                : { scale: 0.985, y: 4 }
            }
            transition={{
              duration: reducedMotion ? 0.15 : 0.2,
              ease: [0.05, 0.7, 0.1, 1],
            }}
          >
            <button
              ref={closeBtnRef}
              type="button"
              className="pc-detail-close-btn"
              aria-label="关闭专辑详情"
              onClick={onClose}
            >
              <X size={16} aria-hidden="true" />
            </button>

            <RecordDetailContent
              album={album}
              dataSource={dataSource}
              highlightCopyId={highlightCopyId}
              revealRipCopyId={revealRipCopyId}
              revealRipNonce={revealRipNonce}
              activeLyricTrack={activeLyricTrack}
              onSelectLyricTrack={setActiveLyricTrack}
              onOpenArtist={onOpenArtist}
              onOpenLabel={onOpenLabel}
              rightColumnRef={rightColumnRef}
            />
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>,
    shellContainer
  );
}
