import { useEffect, useState } from "react";
import {
  argbFromRgb,
  hexFromArgb,
  QuantizerCelebi,
  Score,
} from "@material/material-color-utilities";

const DEFAULT_GLOW_HEX = "#3880CC";
const colorCache = new Map<string, string>();

function rgbTupleToHex(rgb?: [number, number, number]): string | undefined {
  if (!rgb) return undefined;
  return hexFromArgb(argbFromRgb(rgb[0], rgb[1], rgb[2]));
}

/**
 * Extracts a refined seed hex color from the currently selected cover image ONLY
 * (never batch-decodes the entire wall) using `@material/material-color-utilities`.
 *
 * Paint order:
 *   1. Immediate cached MCU color or server-supplied `dominantRgb` (zero flash).
 *   2. Async offscreen 48x48 canvas decode with `crossOrigin="anonymous"`.
 *   3. Silent fallback on CORS taint / decode failure (never logs console errors).
 */
export function usePcCoverColor(
  coverUrl?: string,
  serverDominantRgb?: [number, number, number]
): string {
  const initialHex =
    (coverUrl ? colorCache.get(coverUrl) : undefined) ??
    rgbTupleToHex(serverDominantRgb) ??
    DEFAULT_GLOW_HEX;

  const [glowHex, setGlowHex] = useState<string>(initialHex);

  useEffect(() => {
    const fallback = rgbTupleToHex(serverDominantRgb) ?? DEFAULT_GLOW_HEX;
    if (!coverUrl) {
      setGlowHex(fallback);
      return;
    }
    const cached = colorCache.get(coverUrl);
    if (cached) {
      setGlowHex(cached);
      return;
    }

    setGlowHex(fallback);
    let cancelled = false;
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.decoding = "async";

    img.onload = () => {
      if (cancelled) return;
      try {
        const size = 48;
        const canvas = document.createElement("canvas");
        canvas.width = size;
        canvas.height = size;
        const ctx = canvas.getContext("2d", { willReadFrequently: true });
        if (!ctx) return;
        ctx.drawImage(img, 0, 0, size, size);
        const { data } = ctx.getImageData(0, 0, size, size);
        const pixels: number[] = [];
        for (let i = 0; i < data.length; i += 4) {
          const a = data[i + 3];
          if (a < 200) continue;
          pixels.push(argbFromRgb(data[i], data[i + 1], data[i + 2]));
        }
        if (pixels.length === 0) return;
        const quantized = QuantizerCelebi.quantize(pixels, 64);
        const ranked = Score.score(quantized, {
          desired: 1,
          fallbackColorARGB: argbFromRgb(56, 128, 204),
          filter: true,
        });
        const hex = hexFromArgb(ranked[0]);
        colorCache.set(coverUrl, hex);
        if (!cancelled) {
          setGlowHex(hex);
        }
      } catch {
        // Cross-origin tainted canvas or image decode error: keep server/default fallback silently.
      }
    };

    img.onerror = () => {
      // Keep fallback color without noisy console errors.
    };

    img.src = coverUrl;

    return () => {
      cancelled = true;
    };
  }, [coverUrl, serverDominantRgb]);

  return glowHex;
}
