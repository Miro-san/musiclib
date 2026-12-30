export const DEFAULT_GLOW_HEX = "#3880cc";
export const NEUTRAL_MONOCHROME_HEX = "#747984";

export type RgbTuple = [number, number, number];

export type CoverColorCache = {
  get: (key: string) => string | undefined;
  set: (key: string, hex: string) => void;
  has: (key: string) => boolean;
  clear: () => void;
  readonly size: number;
};

export type CoverColorResolution = {
  hex: string;
  source: "cache" | "extracted" | "fallback";
};

function clampChannel(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(255, Math.round(value)));
}

function toHexByte(value: number): string {
  return clampChannel(value).toString(16).padStart(2, "0");
}

export function rgbTupleToHex(rgb?: RgbTuple): string | undefined {
  if (!rgb) return undefined;
  return `#${toHexByte(rgb[0])}${toHexByte(rgb[1])}${toHexByte(rgb[2])}`;
}

export function resolveMonochromeFallbackHex(
  serverDominantRgb?: RgbTuple
): string {
  return rgbTupleToHex(serverDominantRgb) ?? NEUTRAL_MONOCHROME_HEX;
}

/**
 * Distinguishes a genuine chromatic winner from `Score.score(..., { filter: true })`
 * returning its sentinel fallback on monochrome / low-chroma covers.
 * Never lets monochrome covers fall back to `#3880cc` blue.
 */
export function selectScoredCoverHex(params: {
  rankedFirst?: number;
  sentinelArgb: number;
  serverDominantRgb?: RgbTuple;
  liftChromatic: (argb: number) => string;
}): string | undefined {
  if (params.rankedFirst === undefined) return undefined;
  if (params.rankedFirst === params.sentinelArgb) {
    return resolveMonochromeFallbackHex(params.serverDominantRgb);
  }
  return params.liftChromatic(params.rankedFirst);
}

export function createCoverColorCache(): CoverColorCache {
  const map = new Map<string, string>();
  return {
    get: (key: string) => map.get(key),
    set: (key: string, hex: string) => {
      map.set(key, hex);
    },
    has: (key: string) => map.has(key),
    clear: () => {
      map.clear();
    },
    get size() {
      return map.size;
    },
  };
}

export const defaultCoverColorCache: CoverColorCache = createCoverColorCache();

/**
 * Zero-latency first-paint color priority:
 *   1. Cached MCU-refined hex for `coverUrl`
 *   2. Server-provided `dominantRgb` tuple
 *   3. Neutral `DEFAULT_GLOW_HEX`
 */
export function resolveInitialCoverHex(
  coverUrl?: string,
  serverDominantRgb?: RgbTuple,
  cache: CoverColorCache = defaultCoverColorCache
): string {
  if (coverUrl) {
    const cached = cache.get(coverUrl);
    if (cached) return cached;
  }
  return rgbTupleToHex(serverDominantRgb) ?? DEFAULT_GLOW_HEX;
}

/**
 * Packs opaque RGBA pixels (`alpha >= 200`) into unsigned ARGB ints and feeds
 * them into the injected quantize+score callback inside `try/catch`.
 * Silently returns `fallbackHex` on empty pixel sets or any thrown error.
 */
export function extractRefinedHexFromPixels(
  rgbaData: Uint8ClampedArray | ArrayLike<number>,
  quantizeAndScore: (argbPixels: number[]) => string | undefined,
  fallbackHex: string
): string {
  try {
    const pixels: number[] = [];
    for (let i = 0; i + 3 < rgbaData.length; i += 4) {
      const a = rgbaData[i + 3];
      if (a < 200) continue;
      const r = rgbaData[i];
      const g = rgbaData[i + 1];
      const b = rgbaData[i + 2];
      pixels.push(((0xff << 24) | (r << 16) | (g << 8) | b) >>> 0);
    }
    if (pixels.length === 0) return fallbackHex;
    const refined = quantizeAndScore(pixels);
    return refined || fallbackHex;
  } catch {
    return fallbackHex;
  }
}

export async function resolveCoverColorAsync(params: {
  coverUrl?: string;
  serverDominantRgb?: RgbTuple;
  cache?: CoverColorCache;
  loadPixels: (
    url: string
  ) => Promise<Uint8ClampedArray | ArrayLike<number> | null>;
  quantizeAndScore: (
    argbPixels: number[],
    serverDominantRgb?: RgbTuple
  ) => string | undefined;
}): Promise<CoverColorResolution> {
  const cache = params.cache ?? defaultCoverColorCache;
  const fallback = rgbTupleToHex(params.serverDominantRgb) ?? DEFAULT_GLOW_HEX;

  if (!params.coverUrl) {
    return { hex: fallback, source: "fallback" };
  }

  const cached = cache.get(params.coverUrl);
  if (cached) {
    return { hex: cached, source: "cache" };
  }

  try {
    const rgbaData = await params.loadPixels(params.coverUrl);
    if (!rgbaData) {
      return { hex: fallback, source: "fallback" };
    }
    const extracted = extractRefinedHexFromPixels(
      rgbaData,
      (pixels) => params.quantizeAndScore(pixels, params.serverDominantRgb),
      ""
    );
    if (!extracted) {
      return { hex: fallback, source: "fallback" };
    }
    cache.set(params.coverUrl, extracted);
    return { hex: extracted, source: "extracted" };
  } catch {
    // CORS taint, SecurityError, or image decode failure: keep fallback silently.
    return { hex: fallback, source: "fallback" };
  }
}
