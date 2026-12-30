import { useEffect, useState } from "react";
import {
  Hct,
  hexFromArgb,
  QuantizerCelebi,
  Score,
} from "@material/material-color-utilities";
import {
  defaultCoverColorCache,
  resolveCoverColorAsync,
  resolveInitialCoverHex,
  selectScoredCoverHex,
  type RgbTuple,
} from "./coverColorCore.ts";

// Alpha-0 sentinel can never collide with opaque pixels (alpha === 0xff).
const MONOCHROME_SENTINEL_ARGB = 0x00000001;
const SAMPLE_CANVAS_SIZE = 48;

function loadImagePixels(url: string): Promise<Uint8ClampedArray | null> {
  return new Promise((resolve) => {
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.decoding = "async";

    img.onload = () => {
      try {
        const canvas = document.createElement("canvas");
        canvas.width = SAMPLE_CANVAS_SIZE;
        canvas.height = SAMPLE_CANVAS_SIZE;
        const ctx = canvas.getContext("2d", { willReadFrequently: true });
        if (!ctx) {
          resolve(null);
          return;
        }
        ctx.drawImage(img, 0, 0, SAMPLE_CANVAS_SIZE, SAMPLE_CANVAS_SIZE);
        const { data } = ctx.getImageData(
          0,
          0,
          SAMPLE_CANVAS_SIZE,
          SAMPLE_CANVAS_SIZE
        );
        resolve(data);
      } catch {
        // Cross-origin tainted canvas: fail silently without console noise.
        resolve(null);
      }
    };

    img.onerror = () => {
      resolve(null);
    };

    img.src = url;
  });
}

function liftChromaticArgb(argb: number): string {
  // Lift dark low-key album seeds in HCT space so top/outer booth glow remains
  // luminous against dark canvases while preserving hue.
  const seed = Hct.fromInt(argb);
  const tone = Math.max(48, Math.min(68, seed.tone));
  const chroma =
    seed.chroma >= 8 ? Math.max(30, Math.min(58, seed.chroma)) : seed.chroma;
  return hexFromArgb(Hct.from(seed.hue, chroma, tone).toInt());
}

function quantizeAndScoreArgb(
  pixels: number[],
  serverDominantRgb?: RgbTuple
): string | undefined {
  const quantized = QuantizerCelebi.quantize(pixels, 64);
  const ranked = Score.score(quantized, {
    desired: 1,
    fallbackColorARGB: MONOCHROME_SENTINEL_ARGB,
    filter: true,
  });
  return selectScoredCoverHex({
    rankedFirst: ranked[0],
    sentinelArgb: MONOCHROME_SENTINEL_ARGB,
    serverDominantRgb,
    liftChromatic: liftChromaticArgb,
  });
}

/**
 * Extracts a refined seed hex color from the single currently selected cover
 * (NEVER batch-decodes the wall) using `@material/material-color-utilities`.
 *
 * Paint order:
 *   1. Cached MCU hex or server-supplied `dominantRgb` (zero flash).
 *   2. Async offscreen 48×48 canvas decode with `crossOrigin="anonymous"`.
 *   3. Monochrome covers fall back to album `dominantRgb` (or neutral gray).
 *   4. Silent fallback on CORS taint / decode error (zero console noise).
 */
export function usePcCoverColor(
  coverUrl?: string,
  serverDominantRgb?: RgbTuple
): string {
  const r = serverDominantRgb?.[0];
  const g = serverDominantRgb?.[1];
  const b = serverDominantRgb?.[2];

  const [glowHex, setGlowHex] = useState<string>(() =>
    resolveInitialCoverHex(coverUrl, serverDominantRgb, defaultCoverColorCache)
  );

  useEffect(() => {
    const rgb: RgbTuple | undefined =
      r !== undefined && g !== undefined && b !== undefined
        ? [r, g, b]
        : undefined;

    const immediate = resolveInitialCoverHex(
      coverUrl,
      rgb,
      defaultCoverColorCache
    );
    setGlowHex(immediate);

    if (!coverUrl || defaultCoverColorCache.has(coverUrl)) {
      return;
    }

    let cancelled = false;
    resolveCoverColorAsync({
      coverUrl,
      serverDominantRgb: rgb,
      cache: defaultCoverColorCache,
      loadPixels: loadImagePixels,
      quantizeAndScore: quantizeAndScoreArgb,
    }).then((res) => {
      if (!cancelled) {
        setGlowHex(res.hex);
      }
    });

    return () => {
      cancelled = true;
    };
  }, [coverUrl, r, g, b]);

  return glowHex;
}
