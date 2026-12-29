/**
 * 流行馆机械棘轮触感与可选阻尼短音。
 * - 强制 >= 35ms 节流，避免快速滑动滚轮/标尺时产生高频嗡鸣。
 * - 开启 prefers-reduced-motion: reduce 时自动静默震动与音效。
 */

export const DETENT_THROTTLE_MS = 35;

type AudioContextCtor = new () => AudioContext;

let lastDetentAt = -Infinity;
let audioCtx: AudioContext | null = null;

function getNow(): number {
  if (typeof performance !== "undefined" && typeof performance.now === "function") {
    return performance.now();
  }
  return Date.now();
}

export function isReducedMotionPreferred(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return false;
  }
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function getOrCreateAudioContext(): AudioContext | null {
  if (typeof window === "undefined") return null;
  if (!audioCtx) {
    const win = window as unknown as {
      AudioContext?: AudioContextCtor;
      webkitAudioContext?: AudioContextCtor;
    };
    const Ctor = win.AudioContext ?? win.webkitAudioContext;
    if (!Ctor) return null;
    try {
      audioCtx = new Ctor();
    } catch {
      return null;
    }
  }
  if (audioCtx.state === "suspended") {
    audioCtx.resume().catch(() => {
      // ignore autoplay policy rejection
    });
  }
  return audioCtx;
}

function playDetentTick(): void {
  const ctx = getOrCreateAudioContext();
  if (!ctx) return;
  try {
    const now = ctx.currentTime;
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = "triangle";
    osc.frequency.setValueAtTime(1650, now);
    osc.frequency.exponentialRampToValueAtTime(420, now + 0.014);
    gain.gain.setValueAtTime(0.055, now);
    gain.gain.exponentialRampToValueAtTime(0.0001, now + 0.016);
    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start(now);
    osc.stop(now + 0.018);
  } catch {
    // ignore Web Audio failure on constrained devices
  }
}

export function triggerDetent(options?: {
  soundEnabled?: boolean;
  now?: number;
  reducedMotion?: boolean;
}): boolean {
  const reduced = options?.reducedMotion ?? isReducedMotionPreferred();
  if (reduced) return false;

  const now = options?.now ?? getNow();
  if (now - lastDetentAt < DETENT_THROTTLE_MS) {
    return false;
  }
  lastDetentAt = now;

  if (typeof navigator !== "undefined" && typeof navigator.vibrate === "function") {
    try {
      navigator.vibrate(10);
    } catch {
      // ignore unsupported vibration errors
    }
  }

  if (options?.soundEnabled) {
    playDetentTick();
  }

  return true;
}

export function resetDetentThrottle(): void {
  lastDetentAt = -Infinity;
}

function playCelebrationChord(): void {
  const ctx = getOrCreateAudioContext();
  if (!ctx) return;
  try {
    const notes = [523.25, 659.25, 783.99, 1046.5];
    notes.forEach((freq, i) => {
      const startAt = ctx.currentTime + i * 0.075;
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = "sine";
      osc.frequency.setValueAtTime(freq, startAt);
      gain.gain.setValueAtTime(0.045, startAt);
      gain.gain.exponentialRampToValueAtTime(0.0001, startAt + 0.42);
      osc.connect(gain);
      gain.connect(ctx.destination);
      osc.start(startAt);
      osc.stop(startAt + 0.45);
    });
  } catch {
    // ignore Web Audio failure on constrained devices
  }
}

/**
 * 艺人全集补齐庆祝：三段式节拍震动 + 可选柔和四音和弦。
 * 开启 prefers-reduced-motion: reduce 时自动跳过。
 */
export function triggerCelebration(options?: {
  soundEnabled?: boolean;
  reducedMotion?: boolean;
}): boolean {
  const reduced = options?.reducedMotion ?? isReducedMotionPreferred();
  if (reduced) return false;

  if (typeof navigator !== "undefined" && typeof navigator.vibrate === "function") {
    try {
      navigator.vibrate([18, 60, 18, 60, 42]);
    } catch {
      // ignore unsupported vibration errors
    }
  }

  if (options?.soundEnabled) {
    playCelebrationChord();
  }

  return true;
}
