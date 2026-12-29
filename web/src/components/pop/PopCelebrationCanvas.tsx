import { useEffect, useRef } from "react";
import { isReducedMotionPreferred } from "../../lib/popHaptics";

const PARTICLE_COUNT = 32;
const DURATION_MS = 1200;

/**
 * 轻量低饱和暗金粒子微爆（<= 36 颗，持续 1.2s）。
 * prefers-reduced-motion: reduce 时自动跳过渲染，直接完成回调。
 */
export function PopCelebrationCanvas({
  triggerKey,
  onDone,
}: {
  triggerKey: number;
  onDone: () => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    if (triggerKey === 0) return;
    if (isReducedMotionPreferred()) {
      onDone();
      return;
    }

    const canvas = canvasRef.current;
    if (!canvas) {
      onDone();
      return;
    }
    const ctx = canvas.getContext("2d");
    if (!ctx) {
      onDone();
      return;
    }

    const width = window.innerWidth;
    const height = window.innerHeight;
    canvas.width = width;
    canvas.height = height;

    const originX = width * 0.5;
    const originY = height * 0.34;
    const palette = ["#F0DEC0", "#DFC28C", "#B8955A"];

    const particles = Array.from({ length: PARTICLE_COUNT }, (_, i) => {
      const angle = (Math.PI * 2 * i) / PARTICLE_COUNT + (Math.random() - 0.5) * 0.2;
      const speed = 2.0 + Math.random() * 4.4;
      return {
        x: originX,
        y: originY,
        vx: Math.cos(angle) * speed,
        vy: Math.sin(angle) * speed - 1.1,
        radius: 1.8 + Math.random() * 2.4,
        color: palette[i % palette.length],
      };
    });

    const startAt = performance.now();
    let rafId = 0;

    const frame = (now: number) => {
      const elapsed = now - startAt;
      const progress = Math.min(1, elapsed / DURATION_MS);
      const alpha = Math.max(0, 1 - progress);

      ctx.clearRect(0, 0, width, height);
      ctx.globalAlpha = alpha;

      for (const p of particles) {
        p.x += p.vx;
        p.y += p.vy;
        p.vy += 0.09;
        p.vx *= 0.985;
        ctx.fillStyle = p.color;
        ctx.beginPath();
        ctx.arc(p.x, p.y, p.radius, 0, Math.PI * 2);
        ctx.fill();
      }

      if (progress < 1) {
        rafId = window.requestAnimationFrame(frame);
      } else {
        ctx.clearRect(0, 0, width, height);
        onDone();
      }
    };

    rafId = window.requestAnimationFrame(frame);
    return () => {
      window.cancelAnimationFrame(rafId);
      ctx.clearRect(0, 0, width, height);
    };
  }, [triggerKey, onDone]);

  if (triggerKey === 0) return null;

  return (
    <canvas
      ref={canvasRef}
      className="pop-celebration-canvas"
      aria-hidden="true"
    />
  );
}
