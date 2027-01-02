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
  pickInitialStageIndex,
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
import {
  formatCreditRole,
  formatPopArtistCardCount,
  formatPopArtistDetailSubtitle,
  formatSearchHitSubtitle,
  resolveDisplayName,
  resolvePopArtistCoverUrl,
} from "../src/mobile/artistFallback.ts";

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

  // Backend /api/v1/pop/albums returns dominant_rgb as CSV "R,G,B" (e.g. "211,234,172")
  const csvPal = buildAdaptivePalette("211,234,172");
  assert.notEqual(csvPal.day.bg, DEFAULT_POP_PALETTE.day.bg);
  assert.match(csvPal.day.silk1, /rgba\(211, 234, 172,/);
  assert.deepEqual(buildAdaptivePalette("300,0,0"), DEFAULT_POP_PALETTE);
  assert.deepEqual(buildAdaptivePalette("rgb(3, 67, 155)").day.silk1, buildAdaptivePalette("#03439b").day.silk1);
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

test("real-data artist fallbacks handle empty display_name, unmarked studio, and missing hero_image_url", () => {
  // Display name fallback
  assert.equal(resolveDisplayName("", "宋冬野"), "宋冬野");
  assert.equal(resolveDisplayName("   ", "Linkin Park"), "Linkin Park");
  assert.equal(resolveDisplayName("宋冬野 (Song Dongye)", "宋冬野"), "宋冬野 (Song Dongye)");
  assert.equal(resolveDisplayName("", ""), "未知艺人");
  assert.equal(resolveDisplayName("", "", "作曲家"), "作曲家");

  // Unmarked studio (newly tidied album with studio_total === 0)
  const freshArtist = {
    artist_id: "art-song",
    hero_image_url: "",
    badges: { studio_owned: 0, studio_total: 0, studio_complete: false },
    works: [
      { owned: true, cover_url: "/api/v1/gallery/covers/cov-rethink" },
    ],
  };
  assert.deepEqual(formatPopArtistCardCount(freshArtist), {
    text: "1 专辑",
    studioComplete: false,
  });
  assert.equal(formatPopArtistDetailSubtitle(freshArtist), "馆藏 1 张专辑");
  assert.equal(resolvePopArtistCoverUrl(freshArtist), "/api/v1/gallery/covers/cov-rethink");

  // Marked studio counts and complete badge
  const studioArtist = {
    artist_id: "art-lamp",
    hero_image_url: "  ",
    badges: { studio_owned: 1, studio_total: 7, studio_complete: false },
    works: [{ owned: true, cover_url: "" }],
  };
  assert.deepEqual(formatPopArtistCardCount(studioArtist), {
    text: "已收 1/7",
    studioComplete: false,
  });
  assert.equal(formatPopArtistDetailSubtitle(studioArtist), "已收 1 / 7 张录音室专辑");
  assert.equal(
    resolvePopArtistCoverUrl(studioArtist, [
      { primary_artist_id: "art-lamp", cover_url: "/api/v1/gallery/covers/cov-koibito" },
    ]),
    "/api/v1/gallery/covers/cov-koibito"
  );

  const completeArtist = {
    artist_id: "art-complete",
    hero_image_url: "/api/v1/gallery/artists/art-complete/hero",
    badges: { studio_owned: 3, studio_total: 3, studio_complete: true },
    works: [{ owned: true, cover_url: "/api/v1/gallery/covers/cov-other" }],
  };
  assert.deepEqual(formatPopArtistCardCount(completeArtist), {
    text: "已收 3/3",
    studioComplete: true,
  });
  assert.equal(
    formatPopArtistDetailSubtitle(completeArtist),
    "已收 3 / 3 张录音室专辑 · ◎ 全集已齐"
  );
  assert.equal(
    resolvePopArtistCoverUrl(completeArtist),
    "/api/v1/gallery/artists/art-complete/hero"
  );

  // Completely coverless artist returns null so UI shows monogram placeholder
  assert.equal(
    resolvePopArtistCoverUrl({ artist_id: "art-none", hero_image_url: "", works: [] }, []),
    null
  );
});

test("formatSearchHitSubtitle and formatCreditRole localize English role and era tokens", () => {
  assert.equal(formatSearchHitSubtitle({ group: "people", subtitle: "main" }), "主艺人");
  assert.equal(
    formatSearchHitSubtitle({ group: "people", subtitle: "conductor / main" }),
    "指挥 / 主艺人"
  );
  assert.equal(
    formatSearchHitSubtitle({ group: "people", subtitle: "composer · classical" }),
    "作曲家 · 古典时期"
  );
  assert.equal(
    formatSearchHitSubtitle({ group: "people", subtitle: "conductor / conductor · romantic" }),
    "指挥 · 浪漫时期"
  );
  // Non-people groups pass through unchanged
  assert.equal(
    formatSearchHitSubtitle({ group: "albums", subtitle: "Herbert von Karajan · 2018" }),
    "Herbert von Karajan · 2018"
  );
  assert.equal(formatCreditRole("producer"), "制作人");
  assert.equal(formatCreditRole("arranger"), "编曲");
  assert.equal(formatCreditRole("混音师"), "混音师");
});

test("pickInitialStageIndex is deterministic with injected rng and bounds safely", () => {
  assert.equal(pickInitialStageIndex(0, () => 0.9), 0);
  assert.equal(pickInitialStageIndex(1, () => 0.9), 0);
  assert.equal(pickInitialStageIndex(8, () => 0), 0);
  assert.equal(pickInitialStageIndex(8, () => 0.49), 3);
  assert.equal(pickInitialStageIndex(8, () => 0.9999), 7);
  assert.equal(pickInitialStageIndex(8, () => 5), 7);
  assert.equal(pickInitialStageIndex(8, () => -1), 0);
});

test("mobile motion polish, search header, and classical detail parity contracts are present", async () => {
  const fs = await import("node:fs/promises");
  const overlays = await fs.readFile(new URL("../src/mobile/components/Overlays.tsx", import.meta.url), "utf8");
  assert.ok(overlays.includes('label: "专辑 / 发行"'));
  assert.ok(!overlays.includes('label: "流行 · 专辑"'));

  const css = await fs.readFile(new URL("../src/mobile/mobile.css", import.meta.url), "utf8");
  assert.ok(css.includes(".ml-ambient-layer"));
  assert.ok(css.includes(".ml-view-stage"));
  assert.ok(css.includes("prefers-reduced-motion"));

  const detail = await fs.readFile(new URL("../src/mobile/components/DetailLayers.tsx", import.meta.url), "utf8");
  assert.ok(detail.includes("data.work.nickname"));
  assert.ok(detail.includes("data.composer.bio_short"));
  assert.ok(detail.includes("rel.tracks"));
  assert.ok(detail.includes("ml-cl-track-row"));
});
