import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs/promises";

test("mobile stage cover uses object-fit contain with soft dark backdrop and pixel-aligned typography", async () => {
  const css = await fs.readFile(new URL("../src/mobile/mobile.css", import.meta.url), "utf8");

  const flipStageMatch = css.match(/\.ml-mobile-root \.ml-flip-stage \{[\s\S]*?\}/);
  assert.ok(flipStageMatch, "missing .ml-flip-stage block");
  assert.ok(flipStageMatch[0].includes("width: 100%;"));
  assert.ok(flipStageMatch[0].includes("max-width: min(348px, 46vh);"));
  assert.ok(flipStageMatch[0].includes("margin: 0 auto;"));

  const infoMatch = css.match(/\.ml-mobile-root \.ml-slide-info-frameless \{[\s\S]*?\}/);
  assert.ok(infoMatch, "missing .ml-slide-info-frameless block");
  assert.ok(infoMatch[0].includes("width: 100%;"));
  assert.ok(infoMatch[0].includes("max-width: min(348px, 46vh);"));
  assert.ok(infoMatch[0].includes("margin: 0 auto;"));

  const coverImgMatch = css.match(/\.ml-mobile-root \.ml-cover-front img \{[\s\S]*?\}/);
  assert.ok(coverImgMatch, "missing .ml-cover-front img block");
  assert.ok(coverImgMatch[0].includes("object-fit: contain;"));
  assert.ok(!coverImgMatch[0].includes("object-fit: cover;"));

  assert.ok(css.includes(".ml-mobile-root .ml-cover-front:has(> img)"));
  assert.ok(css.includes(".ml-mobile-root[data-mobile-theme=\"night\"] .ml-cover-front:has(> img)"));
});
