import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import {
  DEFAULT_DECADE_INITIAL_LIMIT,
  expandDecadeLimit,
  generateSyntheticMobileAlbums,
  getDecadeVisibleCount,
  groupAlbumsByDecade,
  resolveActiveDecadeFromIntersections,
} from "../src/mobile/decadeWindow.ts";
import {
  createInitialNavState,
  getWindowedIndices,
  navPop,
  navPush,
  navTop,
} from "../src/mobile/navigation.ts";
import { DECADE_DATA } from "../src/mobile/palettes.ts";
import {
  computeSheetPullOffset,
  shouldDismissSheet,
  shouldStartSheetPull,
} from "../src/mobile/sheetGesture.ts";

test("1,200+ synthetic albums stay bounded in stage carousel and decade grid windowing", () => {
  const albums = generateSyntheticMobileAlbums(1200);
  assert.equal(albums.length, 1200);

  // Stage carousel mounts at most 3 slides at every cursor position.
  for (const idx of [0, 1, 599, 1198, 1199]) {
    assert.ok(getWindowedIndices(idx, albums.length, 1).length <= 3);
  }

  // Decade grouping keeps initial mounted card budget bounded.
  const grouped = groupAlbumsByDecade(albums, DECADE_DATA);
  let totalGrouped = grouped.older.length;
  let initialRendered = getDecadeVisibleCount("older", grouped.older.length, {});
  for (const d of DECADE_DATA) {
    const list = grouped.map.get(d.decade) ?? [];
    totalGrouped += list.length;
    initialRendered += getDecadeVisibleCount(d.decade, list.length, {});
  }
  assert.equal(totalGrouped, 1200);
  assert.ok(initialRendered <= (DECADE_DATA.length + 1) * DEFAULT_DECADE_INITIAL_LIMIT);

  // Expanding a decade loads the next batch cleanly.
  const firstDecade = "1990s";
  const decadeCount = (grouped.map.get(firstDecade) ?? []).length;
  assert.ok(decadeCount > DEFAULT_DECADE_INITIAL_LIMIT);
  const expanded = expandDecadeLimit({}, firstDecade);
  assert.equal(
    getDecadeVisibleCount(firstDecade, decadeCount, expanded),
    Math.min(decadeCount, DEFAULT_DECADE_INITIAL_LIMIT + 24)
  );
});

test("decade capsule scroll sync picks topmost visible decade and respects 450ms jump lock", () => {
  const entries = [
    { isIntersecting: true, top: 240, decade: "1980s" },
    { isIntersecting: true, top: 40, decade: "1990s" },
    { isIntersecting: false, top: -100, decade: "2000s" },
  ];
  assert.equal(
    resolveActiveDecadeFromIntersections(entries, 1000, 1200, "2020s"),
    "2020s"
  );
  assert.equal(
    resolveActiveDecadeFromIntersections(entries, 1250, 1200, "2020s"),
    "1990s"
  );
  assert.equal(
    resolveActiveDecadeFromIntersections([], 2000, 1200, "1970s"),
    "1970s"
  );
});

test("NavigationController restores exact scrollY across deep stack transitions on 1,200+ list", () => {
  let nav = createInitialNavState();
  nav = navPush(nav, "pop-album", "syn-stress-420").state;
  nav = navPush(nav, "pop-artist", "syn-art-60", 1480).state;
  nav = navPush(nav, "pop-album", "syn-stress-999", 620).state;
  assert.equal(navTop(nav)?.id, "syn-stress-999");

  // Pop restores previous scrollY precisely.
  nav = navPop(nav);
  assert.equal(navTop(nav)?.id, "syn-art-60");
  assert.equal(navTop(nav)?.scrollY, 620);

  // Pop-to-Existing unwinds to root entry with preserved scrollY.
  const back = navPush(nav, "pop-album", "syn-stress-420");
  assert.equal(back.action, "popped-to-existing");
  assert.equal(navTop(back.state)?.scrollY, 1480);
});

test("bottom sheet gesture arbitration protects internal scroll and horizontal swipes", () => {
  // Yield to internal scrolling when scrolled down and not on grabber handle.
  assert.equal(
    shouldStartSheetPull({ scrollTop: 32, startedOnHandle: false, dx: 2, dy: 24 }),
    false
  );
  // Handle drag always initiates pull-down even when inner list is scrolled.
  assert.equal(
    shouldStartSheetPull({ scrollTop: 120, startedOnHandle: true, dx: 2, dy: 16 }),
    true
  );
  // At scrollTop === 0, downward vertical drag starts pull; horizontal swipe does not.
  assert.equal(
    shouldStartSheetPull({ scrollTop: 0, startedOnHandle: false, dx: 4, dy: 18 }),
    true
  );
  assert.equal(
    shouldStartSheetPull({ scrollTop: 0, startedOnHandle: false, dx: 30, dy: 18 }),
    false
  );
  assert.equal(computeSheetPullOffset(-10), 0);
  assert.equal(computeSheetPullOffset(500), 360);
  assert.equal(shouldDismissSheet({ dy: 90, velocityPxPerMs: 0.1 }), true);
  assert.equal(shouldDismissSheet({ dy: 45, velocityPxPerMs: 0.5 }), true);
  assert.equal(shouldDismissSheet({ dy: 45, velocityPxPerMs: 0.1 }), false);
});

test("iOS PWA safe-area viewport, Silk canvas, linear() springs, and passive:false sheet rules are present", () => {
  const html = readFileSync(new URL("../index.html", import.meta.url), "utf8");
  assert.match(html, /viewport-fit=cover/);

  const css = readFileSync(
    new URL("../src/mobile/mobile.css", import.meta.url),
    "utf8"
  );
  assert.match(css, /env\(safe-area-inset-top/);
  assert.match(css, /env\(safe-area-inset-bottom/);
  assert.match(css, /overscroll-behavior:\s*contain/);
  assert.match(css, /\.ml-sheet-handle/);
  assert.match(css, /linear\(/);
  assert.match(css, /\.ml-silk-1/);
  assert.match(css, /\.ml-silk-2/);

  const sheetSrc = readFileSync(
    new URL("../src/mobile/components/BottomSheet.tsx", import.meta.url),
    "utf8"
  );
  assert.match(sheetSrc, /addEventListener\("touchmove",\s*handleTouchMove,\s*\{\s*passive:\s*false\s*\}\)/);
});
