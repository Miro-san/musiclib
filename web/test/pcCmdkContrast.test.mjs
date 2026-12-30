import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const css = (name) => readFileSync(new URL("../src/styles/" + name, import.meta.url), "utf8");
const themes = css("pc-tokens.css");
const gallery = css("pc-gallery.css");
const block = (sheet, selector) => sheet.split(selector + " {")[1]?.split("}")[0] ?? "";
const rgb = (hex) => hex.match(/[0-9a-f]{2}/gi).map((pair) => parseInt(pair, 16));

function luminance(channels) {
  const [r, g, b] = channels.map((c) => c / 255)
    .map((v) => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

for (const theme of ["purple-ink", "warm-gallery", "warm-charcoal"]) {
  test(`selected command metadata meets 4.5:1 on ${theme}`, () => {
    const tokens = block(themes, `[data-pc-theme="${theme}"]`);
    const token = (name) => tokens.split(name + ":")[1].split(";")[0].trim();
    const selected = block(gallery, '.pc-cmdk-item[data-selected="true"] .pc-cmdk-item-right');
    const rule = selected || block(gallery, ".pc-cmdk-item-right");
    const fg = rgb(token(rule.match(/color:\s*var\((--pc-text-[\w-]+)\)/)[1]));
    const base = rgb(token("--pc-surface-l4"));
    const overlay = token("--pc-surface-cmdk-active").match(/[\d.]+/g).map(Number);
    const bg = base.map((c, i) => Math.round(c + (overlay[i] - c) * overlay[3]));
    const [dark, light] = [luminance(fg), luminance(bg)].sort((a, b) => a - b);
    const ratio = (light + 0.05) / (dark + 0.05);
    assert.ok(ratio >= 4.5, `${theme}: ${ratio.toFixed(2)}:1`);
  });

  test(`V4.1 detail overlay and rail picker tokens meet 4.5:1 on ${theme}`, () => {
    const tokens = block(themes, `[data-pc-theme="${theme}"]`);
    const token = (name) => tokens.split(name + ":")[1].split(";")[0].trim();
    const bgL3 = rgb(token("--pc-surface-l3"));
    for (const fgToken of ["--pc-text-primary", "--pc-text-secondary", "--pc-text-muted", "--pc-accent"]) {
      const fg = rgb(token(fgToken));
      const [dark, light] = [luminance(fg), luminance(bgL3)].sort((a, b) => a - b);
      const ratio = (light + 0.05) / (dark + 0.05);
      assert.ok(ratio >= 4.5, `${theme} ${fgToken} on L3: ${ratio.toFixed(2)}:1`);
    }
  });
}

test("CSS redlines: zero transition: all and backdrop-filter restricted to .pc-chrome-l1", () => {
  const codeOnly = gallery.replace(/\/\*[\s\S]*?\*\//g, "");
  assert.equal(/transition\s*:\s*all\b/i.test(codeOnly), false, "forbidden transition: all found");
  const bfMatches = [...codeOnly.matchAll(/backdrop-filter\s*:/gi)];
  assert.equal(bfMatches.length, 2, "expected only backdrop-filter and -webkit-backdrop-filter on .pc-chrome-l1");
  const chromeBlock = block(codeOnly, ".pc-chrome-l1");
  assert.match(chromeBlock, /backdrop-filter\s*:/);
});
