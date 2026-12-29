import { useEffect } from "react";
import type { RefObject } from "react";

const MAX_TILT_DEG = 6;
const MAX_SHEEN_SHIFT_PCT = 24;
const LERP_FACTOR = 0.16;
const SETTLE_EPSILON = 0.002;

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

/**
 * 封面 ±6° 轻量 3D 视差 + 静态漫反射高光位移。
 * - 支持移动端 DeviceOrientationEvent 与桌面精细指针 hover 模拟。
 * - rAF 平滑插值并在静止时自动停帧，离开 Depth 2 或打开 Zoom/Sheet 时立即暂停归位。
 * - 严格尊重 prefers-reduced-motion: reduce，开启时自动关闭。
 */
export function useCoverParallax({
  enabled,
  tiltRef,
  sheenRef,
}: {
  enabled: boolean;
  tiltRef: RefObject<HTMLDivElement | null>;
  sheenRef: RefObject<HTMLDivElement | null>;
}): void {
  useEffect(() => {
    const clearTransforms = () => {
      if (tiltRef.current) tiltRef.current.style.transform = "";
      if (sheenRef.current) sheenRef.current.style.transform = "";
    };

    if (
      !enabled ||
      typeof window === "undefined" ||
      typeof window.matchMedia !== "function"
    ) {
      clearTransforms();
      return;
    }

    const mq = window.matchMedia("(prefers-reduced-motion: reduce)");
    if (mq.matches) {
      clearTransforms();
      return;
    }

    let rafId: number | null = null;
    let disposed = false;
    let targetX = 0;
    let targetY = 0;
    let curX = 0;
    let curY = 0;

    const applyFrame = () => {
      rafId = null;
      if (disposed) return;

      curX += (targetX - curX) * LERP_FACTOR;
      curY += (targetY - curY) * LERP_FACTOR;

      const settled =
        Math.abs(targetX - curX) < SETTLE_EPSILON &&
        Math.abs(targetY - curY) < SETTLE_EPSILON;
      if (settled) {
        curX = targetX;
        curY = targetY;
      }

      if (tiltRef.current) {
        const rx = (-curY * MAX_TILT_DEG).toFixed(2);
        const ry = (curX * MAX_TILT_DEG).toFixed(2);
        tiltRef.current.style.transform = `perspective(1100px) rotateX(${rx}deg) rotateY(${ry}deg)`;
      }
      if (sheenRef.current) {
        const sx = (curX * MAX_SHEEN_SHIFT_PCT).toFixed(1);
        const sy = (curY * MAX_SHEEN_SHIFT_PCT).toFixed(1);
        sheenRef.current.style.transform = `translate3d(${sx}%, ${sy}%, 0)`;
      }

      if (!settled) {
        rafId = window.requestAnimationFrame(applyFrame);
      }
    };

    const scheduleFrame = () => {
      if (rafId === null && !disposed) {
        rafId = window.requestAnimationFrame(applyFrame);
      }
    };

    const setTarget = (nx: number, ny: number) => {
      targetX = clamp(nx, -1, 1);
      targetY = clamp(ny, -1, 1);
      scheduleFrame();
    };

    const onOrientation = (e: DeviceOrientationEvent) => {
      if (e.gamma === null || e.beta === null) return;
      setTarget(e.gamma / 28, (e.beta - 42) / 28);
    };

    const onPointerMove = (e: PointerEvent) => {
      if (e.pointerType === "touch") return;
      const el = tiltRef.current;
      if (!el) return;
      const rect = el.getBoundingClientRect();
      if (rect.width === 0 || rect.height === 0) return;
      const nx = ((e.clientX - rect.left) / rect.width) * 2 - 1;
      const ny = ((e.clientY - rect.top) / rect.height) * 2 - 1;
      setTarget(nx, ny);
    };

    const onReset = () => setTarget(0, 0);

    const onMotionPrefChange = (event: MediaQueryListEvent) => {
      if (event.matches) {
        if (rafId !== null) {
          window.cancelAnimationFrame(rafId);
          rafId = null;
        }
        targetX = 0;
        targetY = 0;
        curX = 0;
        curY = 0;
        clearTransforms();
      }
    };

    window.addEventListener("deviceorientation", onOrientation, { passive: true });
    window.addEventListener("pointermove", onPointerMove, { passive: true });
    window.addEventListener("pointerleave", onReset);
    window.addEventListener("blur", onReset);
    mq.addEventListener("change", onMotionPrefChange);

    return () => {
      disposed = true;
      if (rafId !== null) {
        window.cancelAnimationFrame(rafId);
      }
      window.removeEventListener("deviceorientation", onOrientation);
      window.removeEventListener("pointermove", onPointerMove);
      window.removeEventListener("pointerleave", onReset);
      window.removeEventListener("blur", onReset);
      mq.removeEventListener("change", onMotionPrefChange);
      clearTransforms();
    };
  }, [enabled, tiltRef, sheenRef]);
}
