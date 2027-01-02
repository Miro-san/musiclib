import test from "node:test";
import assert from "node:assert/strict";
import {
  buildIntakeSearchParams,
  createInitialNavState,
  formatCatalogueCode,
  getWindowedIndices,
  navClearAll,
  navPop,
  navPush,
  navReplaceTop,
  navTop,
  resolveSearchHitTarget,
  stripMobileLrcTimestamps,
} from "../src/mobile/navigation.ts";
import {
  buildAdaptivePalette,
  CLASSICAL_PALETTE,
  DECADE_DATA,
  DEFAULT_POP_PALETTE,
  getDecadePalette,
  POP_NEUTRAL_PALETTE,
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

test("buildAdaptivePalette generates valid day/night Silk tokens and falls back gracefully", () => {
  assert.deepEqual(buildAdaptivePalette(null), DEFAULT_POP_PALETTE);
  assert.deepEqual(buildAdaptivePalette("not-a-hex"), DEFAULT_POP_PALETTE);

  const pal = buildAdaptivePalette("#3D6A9E");
  assert.match(pal.day.bg, /^#[0-9a-f]{6}$/i);
  assert.match(pal.night.bg, /^#[0-9a-f]{6}$/i);
  assert.notEqual(pal.day.bg, pal.night.bg);
  assert.match(pal.day.accent, /^#[0-9a-f]{6}$/i);
  assert.match(pal.night.accent, /^#[0-9a-f]{6}$/i);
  assert.match(pal.day.silk1, /radial-gradient/);
  assert.match(pal.day.silk2, /radial-gradient/);
  assert.match(pal.night.silk1, /radial-gradient/);
  assert.match(pal.night.silk2, /radial-gradient/);
  assert.match(pal.day.shellBg, /linear-gradient/);
  assert.match(pal.day.accentGlow, /^rgba\(/);
  assert.match(CLASSICAL_PALETTE.day.silk1, /radial-gradient/);
  assert.match(POP_NEUTRAL_PALETTE.night.silk1, /radial-gradient/);
  assert.equal(DECADE_DATA.length, 8);
  assert.ok(DECADE_DATA.some((d) => d.decade === "1950s" && d.verdict.length > 0));
  assert.equal(getDecadePalette("unknown"), POP_NEUTRAL_PALETTE);
  assert.match(getDecadePalette("1970s").day.accent, /^#[0-9a-f]{6}$/i);
});

test("formatCatalogueCode formats system and number cleanly", () => {
  assert.equal(formatCatalogueCode("BWV", "988"), "BWV 988");
  assert.equal(formatCatalogueCode("Op.", "125"), "Op. 125");
  assert.equal(formatCatalogueCode(null, "988"), "988");
  assert.equal(formatCatalogueCode("", ""), "");
});

test("resolveSearchHitTarget routes all live /api/v1/search hit shapes accurately", () => {
  // Pop album hit with live work_id + release_id must route to pop-album (NOT classical-work)
  assert.deepEqual(
    resolveSearchHitTarget({
      id: "rel-lamp-1",
      group: "albums",
      repertoire: "pop",
      title: "恋人へ",
      matched_field: "primary",
      cover_url: null,
      nav: { view: "pop", release_id: "rel-lamp-1", work_id: "work-lamp-1", artist_id: "art-lamp" },
    }),
    { type: "pop-album", id: "work-lamp-1" }
  );

  // Pop catalog hit falls back to release_id when work_id is absent
  assert.deepEqual(
    resolveSearchHitTarget({
      id: "rel-lamp-2",
      group: "catalogs",
      repertoire: "pop",
      title: "Motel Bleu MBRC-005",
      matched_field: "catalog",
      cover_url: null,
      nav: { view: "pop", release_id: "rel-lamp-2" },
    }),
    { type: "pop-album", id: "rel-lamp-2" }
  );

  // Classical composer person hit has artist_id without recording_id
  assert.deepEqual(
    resolveSearchHitTarget({
      id: "art-bach",
      group: "people",
      repertoire: "classical",
      title: "巴赫",
      matched_field: "primary",
      cover_url: null,
      nav: { view: "classical", artist_id: "art-bach" },
    }),
    { type: "classical-composer", id: "art-bach" }
  );

  // Bound classical performer has artist_id + recording_id
  assert.deepEqual(
    resolveSearchHitTarget({
      id: "art-gould",
      group: "people",
      repertoire: "classical",
      title: "Glenn Gould",
      matched_field: "primary",
      cover_url: null,
      nav: { view: "classical", artist_id: "art-gould", work_id: "w-bwv988", recording_id: "rec-1" },
    }),
    { type: "classical-performer", id: "art-gould" }
  );

  // Unbound classical performer has empty id and maps to name:<lower>
  assert.deepEqual(
    resolveSearchHitTarget({
      id: "",
      group: "people",
      repertoire: "classical",
      title: "Martha Argerich",
      matched_field: "primary",
      cover_url: null,
      nav: { view: "classical", work_id: "w-k448", recording_id: "rec-2" },
    }),
    { type: "classical-performer", id: "name:martha argerich" }
  );

  // Pop artist hit routes to pop-artist
  assert.deepEqual(
    resolveSearchHitTarget({
      id: "art-lamp",
      group: "people",
      repertoire: "pop",
      title: "Lamp",
      matched_field: "primary",
      cover_url: null,
      nav: { view: "pop", artist_id: "art-lamp" },
    }),
    { type: "pop-artist", id: "art-lamp" }
  );
});

test("buildIntakeSearchParams enforces 3-way mutually exclusive backend search contract", () => {
  assert.deepEqual(buildIntakeSearchParams({ barcode: "4526180005124" }), {
    params: { barcode: "4526180005124" },
  });
  assert.deepEqual(buildIntakeSearchParams({ label: "Motel Bleu", catno: "MBRC-005" }), {
    params: { label: "Motel Bleu", catno: "MBRC-005" },
  });
  assert.deepEqual(buildIntakeSearchParams({ artist: "Lamp", title: "恋人へ" }), {
    params: { artist: "Lamp", title: "恋人へ" },
  });
  assert.ok(buildIntakeSearchParams({}).error);
  assert.ok(buildIntakeSearchParams({ catno: "MBRC-005" }).error);
  assert.ok(buildIntakeSearchParams({ artist: "Lamp" }).error);
  assert.ok(buildIntakeSearchParams({ barcode: "123", artist: "Lamp", title: "恋人へ" }).error);
});

test("stripMobileLrcTimestamps cleans synced LRC timestamps cleanly", () => {
  const raw = "[00:12.34]風が冷たくなって\n[00:16.50][00:17.00]冬の匂いがする";
  assert.equal(stripMobileLrcTimestamps(raw), "風が冷たくなって\n冬の匂いがする");
});
