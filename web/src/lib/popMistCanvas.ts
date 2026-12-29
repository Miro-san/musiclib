/**
 * 离屏 Canvas 预生成低分辨率模糊雾面图（替代滚动中实时 backdrop-filter blur）。
 * 每张封面仅生成一次并缓存在内存中，轻触擦散薄雾时仅做 opacity 淡出。
 */

const mistCache = new Map<string, string>();
const mistInFlight = new Map<string, Promise<string | null>>();

export function getCachedMistCover(coverUrl?: string): string | undefined {
  if (!coverUrl) return undefined;
  return mistCache.get(coverUrl);
}

export function clearMistCache(): void {
  mistCache.clear();
  mistInFlight.clear();
}

export function generatePreBlurredCover(
  coverUrl?: string
): Promise<string | null> {
  if (!coverUrl) return Promise.resolve(null);

  const cached = mistCache.get(coverUrl);
  if (cached) return Promise.resolve(cached);

  const inflight = mistInFlight.get(coverUrl);
  if (inflight) return inflight;

  if (typeof Image === "undefined" || typeof document === "undefined") {
    return Promise.resolve(null);
  }

  const task = new Promise<string | null>((resolve) => {
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.decoding = "async";

    const finish = (url: string | null) => {
      mistInFlight.delete(coverUrl);
      if (url) mistCache.set(coverUrl, url);
      resolve(url);
    };

    img.onload = () => {
      try {
        // 先降采样至 16x16，再双线性放大至 64x64 并叠暗雾，生成平滑低开销模糊位图
        const tiny = document.createElement("canvas");
        tiny.width = 16;
        tiny.height = 16;
        const tinyCtx = tiny.getContext("2d");
        if (!tinyCtx) {
          finish(null);
          return;
        }
        tinyCtx.imageSmoothingEnabled = true;
        tinyCtx.drawImage(img, 0, 0, 16, 16);

        const out = document.createElement("canvas");
        out.width = 64;
        out.height = 64;
        const outCtx = out.getContext("2d");
        if (!outCtx) {
          finish(null);
          return;
        }
        outCtx.imageSmoothingEnabled = true;
        outCtx.imageSmoothingQuality = "high";
        if ("filter" in outCtx) {
          outCtx.filter = "blur(4px) saturate(0.68) brightness(0.76)";
        }
        outCtx.drawImage(tiny, -6, -6, 76, 76);
        if ("filter" in outCtx) {
          outCtx.filter = "none";
        }
        outCtx.fillStyle = "rgba(12, 14, 20, 0.36)";
        outCtx.fillRect(0, 0, 64, 64);

        finish(out.toDataURL("image/jpeg", 0.72));
      } catch {
        finish(null);
      }
    };

    img.onerror = () => finish(null);
    img.src = coverUrl;
  });

  mistInFlight.set(coverUrl, task);
  return task;
}
