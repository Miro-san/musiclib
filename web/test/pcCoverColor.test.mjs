// Node 22.6+   node --experimental-strip-types --test test/pcCoverColor.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import {
  createCoverColorCache,
  DEFAULT_GLOW_HEX,
  extractRefinedHexFromPixels,
  resolveCoverColorAsync,
  resolveInitialCoverHex,
  rgbTupleToHex,
} from "../src/components/pc/hooks/coverColorCore.ts";

test("rgbTupleToHex formats and clamps RGB tuples cleanly", () => {
  assert.equal(rgbTupleToHex(undefined), undefined);
  assert.equal(rgbTupleToHex([56, 128, 204]), "#3880cc");
  assert.equal(rgbTupleToHex([-12, 260, 15.6]), "#00ff10");
});

test("resolveInitialCoverHex prioritizes cache > server dominantRgb > default", () => {
  const cache = createCoverColorCache();
  assert.equal(resolveInitialCoverHex(undefined, undefined, cache), DEFAULT_GLOW_HEX);
  assert.equal(
    resolveInitialCoverHex("/covers/kob.jpg", [180, 94, 67], cache),
    "#b45e43"
  );
  cache.set("/covers/kob.jpg", "#2277aa");
  assert.equal(
    resolveInitialCoverHex("/covers/kob.jpg", [180, 94, 67], cache),
    "#2277aa"
  );
});

test("extractRefinedHexFromPixels skips transparent pixels and falls back silently", () => {
  const received = [];
  const data = new Uint8ClampedArray([
    255, 0, 0, 100, // transparent, skipped
    10, 20, 30, 255, // opaque, kept
  ]);
  const hex = extractRefinedHexFromPixels(
    data,
    (pixels) => {
      received.push(...pixels);
      return "#0a141e";
    },
    "#fallback"
  );
  assert.equal(hex, "#0a141e");
  assert.equal(received.length, 1);
  assert.equal(received[0], 0xff0a141e);

  // Empty/transparent-only buffer returns fallback without calling quantizer
  let called = false;
  const emptyHex = extractRefinedHexFromPixels(
    new Uint8ClampedArray([255, 255, 255, 0]),
    () => {
      called = true;
      return "#111111";
    },
    "#fallback"
  );
  assert.equal(called, false);
  assert.equal(emptyHex, "#fallback");

  // Thrown quantizer error falls back silently
  const errHex = extractRefinedHexFromPixels(
    data,
    () => {
      throw new Error("boom");
    },
    "#fallback"
  );
  assert.equal(errHex, "#fallback");
});

test("resolveCoverColorAsync caches extracted hex and silently falls back on CORS error", async () => {
  const cache = createCoverColorCache();
  let loads = 0;

  const first = await resolveCoverColorAsync({
    coverUrl: "/covers/kob.jpg",
    serverDominantRgb: [56, 128, 204],
    cache,
    loadPixels: async () => {
      loads += 1;
      return new Uint8ClampedArray([40, 110, 190, 255]);
    },
    quantizeAndScore: () => "#286ebe",
  });
  assert.deepEqual(first, { hex: "#286ebe", source: "extracted" });
  assert.equal(loads, 1);
  assert.equal(cache.size, 1);

  const second = await resolveCoverColorAsync({
    coverUrl: "/covers/kob.jpg",
    serverDominantRgb: [56, 128, 204],
    cache,
    loadPixels: async () => {
      loads += 1;
      return null;
    },
    quantizeAndScore: () => "#000000",
  });
  assert.deepEqual(second, { hex: "#286ebe", source: "cache" });
  assert.equal(loads, 1);

  const corsFallback = await resolveCoverColorAsync({
    coverUrl: "https://cdn.example.com/blocked.jpg",
    serverDominantRgb: [180, 94, 67],
    cache,
    loadPixels: async () => {
      throw new Error("SecurityError: tainted canvas");
    },
    quantizeAndScore: () => "#ffffff",
  });
  assert.deepEqual(corsFallback, { hex: "#b45e43", source: "fallback" });
  assert.equal(cache.has("https://cdn.example.com/blocked.jpg"), false);
});
