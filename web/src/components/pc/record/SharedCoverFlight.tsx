import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { motion, useReducedMotion } from "motion/react";
import { usePcShellContainer } from "../GalleryShell.tsx";
import type { PcRecordAlbum } from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";

export type RectSnapshot = {
  left: number;
  top: number;
  width: number;
  height: number;
};

export type CoverFlightRequest = {
  id: number;
  album: PcRecordAlbum;
  fromRect: RectSnapshot;
  toSelector: string;
  durationSec?: number;
  ease?: [number, number, number, number];
};

export type SharedCoverFlightProps = {
  flight: CoverFlightRequest | null;
  onComplete: (flightId: number) => void;
};

type FlightGeometry = {
  id: number;
  album: PcRecordAlbum;
  left: number;
  top: number;
  width: number;
  height: number;
  dx: number;
  dy: number;
  sx: number;
  sy: number;
  durationSec: number;
  ease: [number, number, number, number];
};

const DEFAULT_DURATION_SEC = 0.4;
const DEFAULT_EASE: [number, number, number, number] = [0.05, 0.7, 0.1, 1];

/**
 * Transform-only shared-element cover flight rendered via Portal into
 * `.pc-gallery-shell`. Respects `prefers-reduced-motion` (skips spatial flight)
 * and cleans up cleanly when interrupted by rapid clicks.
 */
export function SharedCoverFlight({
  flight,
  onComplete,
}: SharedCoverFlightProps) {
  const shellContainer = usePcShellContainer();
  const reducedMotion = useReducedMotion();
  const [geometry, setGeometry] = useState<FlightGeometry | null>(null);
  const completedIdRef = useRef<number | null>(null);
  const onCompleteRef = useRef(onComplete);
  onCompleteRef.current = onComplete;

  const finishFlight = (id: number) => {
    if (completedIdRef.current === id) return;
    completedIdRef.current = id;
    setGeometry((cur) => (cur?.id === id ? null : cur));
    onCompleteRef.current(id);
  };

  useLayoutEffect(() => {
    if (!flight) {
      setGeometry(null);
      return;
    }

    if (reducedMotion || typeof document === "undefined") {
      setGeometry(null);
      onCompleteRef.current(flight.id);
      return;
    }

    const toEl = document.querySelector<HTMLElement>(flight.toSelector);
    const toRect = toEl?.getBoundingClientRect();
    const { fromRect } = flight;

    if (
      !toRect ||
      toRect.width <= 0 ||
      toRect.height <= 0 ||
      fromRect.width <= 0 ||
      fromRect.height <= 0
    ) {
      setGeometry(null);
      onCompleteRef.current(flight.id);
      return;
    }

    const durationSec = flight.durationSec ?? DEFAULT_DURATION_SEC;
    const ease = flight.ease ?? DEFAULT_EASE;

    completedIdRef.current = null;
    setGeometry({
      id: flight.id,
      album: flight.album,
      left: toRect.left,
      top: toRect.top,
      width: toRect.width,
      height: toRect.height,
      dx: fromRect.left - toRect.left,
      dy: fromRect.top - toRect.top,
      sx: fromRect.width / toRect.width,
      sy: fromRect.height / toRect.height,
      durationSec,
      ease,
    });
  }, [flight, reducedMotion]);

  useEffect(() => {
    if (!geometry) return;
    const timer = window.setTimeout(
      () => finishFlight(geometry.id),
      Math.round(geometry.durationSec * 1000) + 160
    );
    return () => window.clearTimeout(timer);
  }, [geometry]);

  if (!geometry || !shellContainer) {
    return null;
  }

  return createPortal(
    <motion.div
      key={geometry.id}
      className="pc-shared-cover-clone"
      aria-hidden="true"
      style={{
        left: `${geometry.left}px`,
        top: `${geometry.top}px`,
        width: `${geometry.width}px`,
        height: `${geometry.height}px`,
      }}
      initial={{
        x: geometry.dx,
        y: geometry.dy,
        scaleX: geometry.sx,
        scaleY: geometry.sy,
      }}
      animate={{
        x: 0,
        y: 0,
        scaleX: 1,
        scaleY: 1,
      }}
      transition={{
        duration: geometry.durationSec,
        ease: geometry.ease,
      }}
      onAnimationComplete={() => finishFlight(geometry.id)}
    >
      <CoverVisual album={geometry.album} priority />
    </motion.div>,
    shellContainer
  );
}
