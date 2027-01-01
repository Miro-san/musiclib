import test from "node:test";
import assert from "node:assert/strict";
import {
  createInitialNavState,
  formatCatalogueCode,
  getWindowedIndices,
  navClearAll,
  navPop,
  navPush,
  navReplaceTop,
  navTop,
} from "../src/mobile/navigation.ts";
import {
  buildAdaptivePalette,
  DEFAULT_POP_PALETTE,
} from "../src/mobile/palettes.ts";

test("NavigationController enforces Pop-to-Existing cycle prevention and preserves scrollY", () => {
  let nav = createInitialNavState();
  assert.equal(navTop(nav), null);

  const r1 = navPush(nav, "classical-work", "w-bwv988");
  nav = r1.state;
  assert.equal(r1.action, "pushed");
  assert.equal(nav.stack.length, 1);

  const r2 = navPush(nav, "classical-composer", "art-bach", 320);
  nav = r2.state;
  assert.equal(r2.action, "pushed");
  assert.equal(nav.stack.length, 2);
  assert.equal(nav.stack[0].scrollY, 320);

  const r3 = navPush(nav, "classical-performer", "art-gould", 140);
  nav = r3.state;
  assert.equal(nav.stack.length, 3);

  // Pushing w-bwv988 again must pop back to existing instance instead of creating a cycle
  const rBack = navPush(nav, "classical-work", "w-bwv988");
  nav = rBack.state;
  assert.equal(rBack.action, "popped-to-existing");
  assert.equal(nav.stack.length, 1);
  assert.equal(navTop(nav)?.id, "w-bwv988");
  assert.equal(navTop(nav)?.scrollY, 320);

  // Pushing the already-top entry is a clean noop
  const rNoop = navPush(nav, "classical-work", "w-bwv988");
  assert.equal(rNoop.action, "noop");

  // navReplaceTop swaps top without growing depth
  nav = navReplaceTop(nav, "pop-album", "pop-1");
  assert.equal(nav.stack.length, 1);
  assert.equal(navTop(nav)?.type, "pop-album");

  nav = navPop(nav);
  assert.equal(nav.stack.length, 0);

  nav = navPush(nav, "pop-artist", "art-lamp").state;
  nav = navPush(nav, "pop-album", "pop-1").state;
  nav = navClearAll(nav);
  assert.equal(nav.stack.length, 0);
});

test("getWindowedIndices bounds mounted slides to at most 3 even for 1500+ items", () => {
  assert.deepEqual(getWindowedIndices(0, 0), []);
  assert.deepEqual(getWindowedIndices(0, 1), [0]);
  assert.deepEqual(getWindowedIndices(0, 1500), [0, 1]);
  assert.deepEqual(getWindowedIndices(750, 1500), [749, 750, 751]);
  assert.deepEqual(getWindowedIndices(1499, 1500), [1498, 1499]);
  assert.deepEqual(getWindowedIndices(9999, 1500), [1498, 1499]);
});

test("buildAdaptivePalette generates valid day/night tokens and falls back gracefully", () => {
  assert.deepEqual(buildAdaptivePalette(null), DEFAULT_POP_PALETTE);
  assert.deepEqual(buildAdaptivePalette("not-a-hex"), DEFAULT_POP_PALETTE);

  const pal = buildAdaptivePalette("#3D6A9E");
  assert.match(pal.day.bg, /^#[0-9a-f]{6}$/i);
  assert.match(pal.night.bg, /^#[0-9a-f]{6}$/i);
  assert.notEqual(pal.day.bg, pal.night.bg);
  assert.match(pal.day.accent, /^#[0-9a-f]{6}$/i);
  assert.match(pal.night.accent, /^#[0-9a-f]{6}$/i);
});

test("formatCatalogueCode formats system and number cleanly", () => {
  assert.equal(formatCatalogueCode("BWV", "988"), "BWV 988");
  assert.equal(formatCatalogueCode("Op.", "125"), "Op. 125");
  assert.equal(formatCatalogueCode(null, "988"), "988");
  assert.equal(formatCatalogueCode("", ""), "");
});
