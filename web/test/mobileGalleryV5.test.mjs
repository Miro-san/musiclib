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
  contrastRatio,
  DECADE_DATA,
  DEFAULT_POP_PALETTE,
  getDecadePalette,
  hslToRgb,
  POP_NEUTRAL_PALETTE,
  rgbToHsl,
} from "../src/mobile/palettes.ts";
import {
  buildArtistDiscographyEntries,
  buildArtistOwnedAlbumViews,
  computeArtistHeroBadge,
  formatUncataloguedMeta,
  normalizeUncataloguedClassicalReleases,
  pickLatestAcquiredWork,
  sortAndFilterArtistWorks,
} from "../src/mobile/artistDetail.ts";
import {
  formatCreditRole,
  formatPopArtistCardCount,
  formatPopArtistDetailSubtitle,
  formatSearchHitSubtitle,
  resolveDisplayName,
  resolvePopArtistCoverUrl,
} from "../src/mobile/artistFallback.ts";
import {
  getAlbumHeaderOwnershipStatus,
  getCopyOwnershipBadge,
  isAlbumPendingRip,
} from "../src/mobile/copyStatus.ts";
import {
  countIntakeTextRecords,
  formatCloudPullCommitSummary,
  formatCloudPullPreviewSummary,
  resolveDefaultIntakeTab,
  summarizeIntakePreview,
} from "../src/mobile/intakeHelpers.ts";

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

  // Backend /api/v1/pop/albums returns dominant_rgb as CSV "R,G,B" (e.g. "50,88,146")
  const csvPal = buildAdaptivePalette("50,88,146");
  assert.notEqual(csvPal.day.bg, DEFAULT_POP_PALETTE.day.bg);
  assert.match(csvPal.day.silk1, /rgba\(50, 88, 146,/);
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
  assert.ok(css.includes(".ml-ambient-layer.is-base"));
  assert.ok(css.includes(".ml-ambient-layer.is-incoming"));
  assert.ok(css.includes(".ml-view-stage"));
  assert.ok(css.includes(".ml-view-pane"));
  assert.ok(css.includes("prefers-reduced-motion"));
  // --spring-sheet must remain critically damped (no linear() overshoot inside @supports)
  const supportsBlock = css.slice(css.indexOf("@supports"), css.indexOf(".ml-mobile-root[data-mobile-theme="));
  assert.ok(!supportsBlock.includes("--spring-sheet:"), "--spring-sheet must not override with linear() overshoot");
  // Detail overlay must be transparent and frozen head must be frosted translucent
  const detailOverlayMatch = css.match(/\.ml-mobile-root \.ml-detail-overlay \{[\s\S]*?\}/);
  assert.ok(detailOverlayMatch && detailOverlayMatch[0].includes("background: transparent;"));
  const frozenHeadMatch = css.match(/\.ml-mobile-root \.ml-detail-frozen-head \{[\s\S]*?\}/);
  assert.ok(frozenHeadMatch && frozenHeadMatch[0].includes("backdrop-filter:"));

  const detail = await fs.readFile(new URL("../src/mobile/components/DetailLayers.tsx", import.meta.url), "utf8");
  assert.ok(detail.includes("data.work.nickname"));
  assert.ok(detail.includes("data.composer.bio_short"));
  assert.ok(detail.includes("rel.tracks"));
  assert.ok(detail.includes("ml-cl-track-row"));
  assert.ok(detail.includes("getCopyOwnershipBadge"));
  assert.ok(detail.includes("getAlbumHeaderOwnershipStatus"));
  assert.ok(detail.includes("external_mbid"));
  assert.ok(!detail.includes("来自 MusicBrainz 全集目录缓存"));
  assert.ok(!detail.includes("通常直接从下方"));
  assert.ok(!detail.includes("逛唱片店前一眼对齐缺口"));

  const apiSrc = await fs.readFile(new URL("../src/mobile/api.ts", import.meta.url), "utf8");
  assert.ok(apiSrc.includes('"/api/v1/pop/wishlist"'));
  assert.ok(apiSrc.includes('method: "PUT"'));
  assert.ok(apiSrc.includes('"/api/v1/classical/uncatalogued"'));
});

test("buildAdaptivePalette suppresses yellow-green chroma, uses HSL +24° silk2, and enforces WCAG AA contrast", () => {
  const parseFirstRgba = (grad) => {
    const m = grad.match(/rgba\((\d+),\s*(\d+),\s*(\d+),/);
    assert.ok(m, `expected rgba in ${grad}`);
    return [Number(m[1]), Number(m[2]), Number(m[3])];
  };
  const hexToRgb = (hex) => [
    parseInt(hex.slice(1, 3), 16),
    parseInt(hex.slice(3, 5), 16),
    parseInt(hex.slice(5, 7), 16),
  ];

  // Bright yellow accent from dark sleeve ("230,194,41"): warm neutral paper, suppressed chroma, high contrast
  const yellowPal = buildAdaptivePalette("230,194,41");
  const yBg = hexToRgb(yellowPal.day.bg);
  assert.ok(yBg[0] >= yBg[1] && yBg[1] >= yBg[2], `yellow day bg should stay warm-neutral, got ${yellowPal.day.bg}`);
  const [, ySilkSat] = rgbToHsl(...parseFirstRgba(yellowPal.day.silk1));
  assert.ok(ySilkSat <= 0.44, `yellow silk1 saturation should be suppressed, got ${ySilkSat}`);
  assert.ok(contrastRatio(hexToRgb(yellowPal.day.accent), yBg) >= 4.5);
  assert.ok(contrastRatio(hexToRgb(yellowPal.night.accent), hexToRgb(yellowPal.night.bg)) >= 4.5);

  // Yellow-green ("211,234,172") must also stay calm & suppressed
  const ygPal = buildAdaptivePalette("211,234,172");
  const [, ygSilkSat] = rgbToHsl(...parseFirstRgba(ygPal.day.silk1));
  assert.ok(ygSilkSat <= 0.44, `yellow-green silk1 saturation should be suppressed, got ${ygSilkSat}`);
  assert.ok(contrastRatio(hexToRgb(ygPal.day.accent), hexToRgb(ygPal.day.bg)) >= 4.5);
  assert.ok(contrastRatio(hexToRgb(ygPal.night.accent), hexToRgb(ygPal.night.bg)) >= 4.5);

  // Near-black / grayscale cover falls back to clean neutral paper/obsidian
  const darkPal = buildAdaptivePalette("16,17,19");
  assert.equal(darkPal.day.bg, "#ECEFF3");
  assert.equal(darkPal.night.bg, "#0A0D14");
  assert.ok(contrastRatio(hexToRgb(darkPal.day.accent), hexToRgb(darkPal.day.bg)) >= 4.5);
  assert.ok(contrastRatio(hexToRgb(darkPal.night.accent), hexToRgb(darkPal.night.bg)) >= 4.5);

  // Adjacent silk2 uses HSL hue + 24° (not fixed +34/+22/-14 RGB shift)
  const bluePal = buildAdaptivePalette("50,88,146");
  const [h1] = rgbToHsl(...parseFirstRgba(bluePal.day.silk1));
  const [h2] = rgbToHsl(...parseFirstRgba(bluePal.day.silk2));
  const delta = ((h2 - h1) + 360) % 360;
  assert.ok(delta >= 18 && delta <= 30, `expected silk2 hue delta ~24°, got ${delta.toFixed(1)}°`);

  // Round-trip sanity for hslToRgb / rgbToHsl
  const rt = hslToRgb(...rgbToHsl(60, 120, 200));
  assert.ok(Math.abs(rt[0] - 60) <= 2 && Math.abs(rt[1] - 120) <= 2 && Math.abs(rt[2] - 200) <= 2);
});

test("artistDetail helpers compute hero badges, spotlight, sort/filter, discography merge, and uncatalogued classical formatting", () => {
  assert.deepEqual(
    computeArtistHeroBadge({ badges: { studio_owned: 9, studio_total: 9, studio_complete: true }, works: [] }),
    { kind: "complete", label: "◎ 全集 9/9", owned: 9, total: 9, pct: 100 }
  );
  assert.deepEqual(
    computeArtistHeroBadge({ badges: { studio_owned: 2, studio_total: 8, studio_complete: false }, works: [] }),
    { kind: "progress", label: "馆藏 2/8", owned: 2, total: 8, pct: 25 }
  );
  assert.deepEqual(
    computeArtistHeroBadge({ badges: { studio_owned: 1, studio_total: 0, studio_complete: false }, works: [{ owned: true }, { owned: true }] }),
    { kind: "count", label: "馆藏 2 张", owned: 2, total: 0, pct: 0 }
  );

  const makeCopy = (kind, playable, acquiredOn) => ({
    item: { id: `${kind}-${acquiredOn}`, release_id: "r1", kind, status: "active", acquired_on: acquiredOn, version: 1, created_at: "", updated_at: "" },
    release: { id: "r1", title: "T", label: "JKP", catalog_number: "", barcode: "", release_year: 2008, year_precision: "exact", release_date_text: "", country: "DE", format: "CD", status: "confirmed", notes: "", artist_display: "", artists: [], version: 1, created_at: "", updated_at: "" },
    duplicate_count: 1,
    duplicate_index: 1,
    asset_status: {
      digitization_status: playable ? "archived" : "not_recorded",
      backup_status: "no_files",
      consistency_verified: playable,
      storage_independence: "unknown",
      last_verified_at: null,
      playable,
      copy_count: playable ? 1 : 0,
      file_set_count: playable ? 1 : 0,
      distinct_locations: 0,
      verified_locations: 0,
      file_sets: [],
    },
  });

  const albums = [
    { id: "w-old", work_id: "w-old", title: "Old Playable", artist_display: "A", first_release_year: 2015, vinyl_available: false, studio_catalog_order: 2, archive: { tier: "minimal", credits: [], liner_notes: "", release_status: "confirmed" }, last_viewed_at: null, view_count: 0, copy_count: 1, release_count: 1, releases: [{ release: { id: "r1", title: "T", label: "L1", catalog_number: "", barcode: "", release_year: 2015, year_precision: "exact", release_date_text: "", country: "", format: "CD", status: "confirmed", notes: "", artist_display: "", artists: [], version: 1, created_at: "", updated_at: "" }, copies: [makeCopy("physical", true, "2025-02-01")], tracks: [], archive: { tier: "minimal", credits: [], liner_notes: "", release_status: "confirmed" }, repertoire: "popular" }] },
    { id: "w-new", work_id: "w-new", title: "New Pending", artist_display: "A", first_release_year: 2008, vinyl_available: true, studio_catalog_order: 1, archive: { tier: "minimal", credits: [], liner_notes: "", release_status: "confirmed" }, last_viewed_at: null, view_count: 0, copy_count: 1, release_count: 1, releases: [{ release: { id: "r2", title: "T", label: "JKP", catalog_number: "", barcode: "", release_year: 2008, year_precision: "exact", release_date_text: "", country: "", format: "LP", status: "confirmed", notes: "", artist_display: "", artists: [], version: 1, created_at: "", updated_at: "" }, copies: [makeCopy("physical", false, "2027-01-01")], tracks: [], archive: { tier: "minimal", credits: [], liner_notes: "", release_status: "confirmed" }, repertoire: "popular" }] },
  ];

  assert.equal(isAlbumPendingRip(albums[0]), false);
  assert.equal(isAlbumPendingRip(albums[1]), true);

  const artist = {
    artist_id: "a1",
    canonical_name: "A",
    display_name: "A",
    studio_total_override: 5,
    badges: { studio_owned: 2, studio_total: 5, studio_complete: false, vinyl_owned: 1, vinyl_total: 3, vinyl_complete: false, lossless_verified_count: 1, lossless_verified: true },
    celebrated_studio_at: null,
    celebrated_vinyl_at: null,
    celebrated_lossless_at: null,
    wishlist: [
      { id: "wl-1", work_title: "Ballast", release_year: 2012, release_type: "studio", external_mbid: "mb-ballast" },
      { id: "wl-2", work_title: "Live in Wien", release_year: 2005, release_type: "live", note: "2LP" },
    ],
    missing_studio_albums: [
      { title: "Ballast", first_release_year: 2012, mbid: "mb-ballast" },
      { title: "Laune der Natur", first_release_year: 2017, mbid: "mb-laune" },
    ],
    works: [
      { work_id: "w-old", title: "Old Playable", first_release_year: 2015, vinyl_available: false, studio_catalog_order: 2, owned: true, has_vinyl_copy: false, lossless_verified: true },
      { work_id: "w-new", title: "New Pending", first_release_year: 2008, vinyl_available: true, studio_catalog_order: 1, owned: true, has_vinyl_copy: true, lossless_verified: false },
    ],
  };

  const views = buildArtistOwnedAlbumViews(artist, albums);
  assert.equal(pickLatestAcquiredWork(views)?.work_id, "w-new");
  assert.deepEqual(sortAndFilterArtistWorks(views, "year", false).map((w) => w.work_id), ["w-old", "w-new"]);
  assert.deepEqual(sortAndFilterArtistWorks(views, "acquired", false).map((w) => w.work_id), ["w-new", "w-old"]);
  assert.deepEqual(sortAndFilterArtistWorks(views, "year", true).map((w) => w.work_id), ["w-new"]);

  const discog = buildArtistDiscographyEntries(artist);
  assert.equal(discog.studioGapItems.length, 2);
  assert.equal(discog.studioGapItems[0].title, "Laune der Natur");
  assert.equal(discog.studioGapItems[0].wished, false);
  assert.equal(discog.studioGapItems[1].title, "Ballast");
  assert.equal(discog.studioGapItems[1].wished, true);
  assert.equal(discog.otherWishlist.length, 1);
  assert.equal(discog.wishedCount, 2);

  const uncat = normalizeUncataloguedClassicalReleases([
    { release_id: "rel-c1", title: "Mahler 5", artist_display: "Bernstein", label: "DG", catalog_number: "423 608-2", format: "CD", release_year: 1988, cover_url: null, copy_count: 1, has_digital: false, added_at: "2027-01-01" },
    { release_id: "", title: "Invalid", artist_display: "", label: null, catalog_number: null, format: null, release_year: null, cover_url: null, copy_count: 0, has_digital: false, added_at: "" },
  ]);
  assert.equal(uncat.length, 1);
  assert.equal(formatUncataloguedMeta(uncat[0]), "DG · 423 608-2 · CD · 1988");
});

test("copyStatus distinguishes physical pending-rip, physical+playable, digital, and mixed albums", () => {
  const makeCopy = (kind, playable, verified = false) => ({
    item: { id: `${kind}-${playable}-${verified}`, release_id: "r1", kind, status: "active", version: 1, created_at: "", updated_at: "" },
    release: { id: "r1", title: "T", label: "", catalog_number: "", barcode: "", release_year: null, year_precision: "exact", release_date_text: "", country: "", format: "CD", status: "pending_confirmation", notes: "", artist_display: "", artists: [], version: 1, created_at: "", updated_at: "" },
    duplicate_count: 1,
    duplicate_index: 1,
    asset_status: {
      digitization_status: playable ? (kind === "physical" ? "digitized" : "archived") : "not_recorded",
      backup_status: "no_files",
      consistency_verified: verified,
      storage_independence: "unknown",
      last_verified_at: null,
      playable,
      copy_count: playable ? 1 : 0,
      file_set_count: playable ? 1 : 0,
      distinct_locations: playable ? 1 : 0,
      verified_locations: verified ? 1 : 0,
      file_sets: [],
    },
  });

  const physPending = makeCopy("physical", false, false);
  const physPlayable = makeCopy("physical", true, true);
  const digPlayable = makeCopy("digital", true, false);
  const digUnlinked = makeCopy("digital", false, false);

  assert.deepEqual(getCopyOwnershipBadge(physPending), {
    kind: "physical_pending_rip",
    label: "实体已登记 · 待抓轨",
    playable: false,
    dotStatus: "none",
  });
  assert.deepEqual(getCopyOwnershipBadge(physPlayable), {
    kind: "physical_playable",
    label: "实体 + 已抓轨可播",
    playable: true,
    dotStatus: "verified",
  });
  assert.deepEqual(getCopyOwnershipBadge(digPlayable), {
    kind: "digital_playable",
    label: "数字可播 · 待核验",
    playable: true,
    dotStatus: "unverified",
  });
  assert.equal(getCopyOwnershipBadge(digUnlinked).playable, false);

  const albumOf = (...copies) => ({ releases: [{ copies }] });
  assert.equal(getAlbumHeaderOwnershipStatus(albumOf(physPending)).label, "实体已登记 · 待抓轨");
  assert.equal(getAlbumHeaderOwnershipStatus(albumOf(physPending)).dotStatus, "none");
  assert.equal(getAlbumHeaderOwnershipStatus(albumOf(physPlayable)).label, "实体 + 已抓轨可播");
  assert.equal(getAlbumHeaderOwnershipStatus(albumOf(physPlayable)).dotStatus, "verified");
  assert.equal(getAlbumHeaderOwnershipStatus(albumOf(physPlayable, physPending)).label, "实体 + 已抓轨可播（另有待抓轨）");
  assert.equal(getAlbumHeaderOwnershipStatus(albumOf(physPending, digPlayable)).label, "数字可播 · 实体待抓轨");
  assert.equal(getAlbumHeaderOwnershipStatus(albumOf(digPlayable)).label, "数字待核验");
});

test("intakeHelpers counts NDJSON/JSON records and summarizes preview responses", () => {
  assert.deepEqual(countIntakeTextRecords(""), { lineCount: 0, recordCount: 0 });
  assert.deepEqual(countIntakeTextRecords('{"artist":"Lamp","title":"恋人へ"}'), { lineCount: 1, recordCount: 1 });
  assert.deepEqual(countIntakeTextRecords('[{"a":1},{"a":2}]'), { lineCount: 1, recordCount: 2 });
  assert.deepEqual(countIntakeTextRecords('{"items":[{"a":1},{"a":2},{"a":3}]}'), { lineCount: 1, recordCount: 3 });
  assert.deepEqual(
    countIntakeTextRecords('{"artist":"A","title":"1"}\n\n{"artist":"B","title":"2"}\n'),
    { lineCount: 2, recordCount: 2 }
  );

  const batchSummary = summarizeIntakePreview({
    total: 4,
    items: [
      { index: 0, status: "ready", preview: { status: "ready" } },
      { index: 1, status: "needs_decision", preview: { status: "needs_decision", conflict_kind: "existing_work_match" } },
      { index: 2, status: "ready", preview: { status: "ready", replayed: true } },
      { index: 3, status: "needs_decision", preview: { status: "needs_decision", conflict_kind: "duplicate_edition", warnings: ["duplicate edition"] } },
    ],
  });
  assert.equal(batchSummary.total, 4);
  assert.equal(batchSummary.willAdd, 2);
  assert.equal(batchSummary.replayed, 1);
  assert.equal(batchSummary.blocked, 1);
  assert.equal(batchSummary.linkedExistingWork, 1);
  assert.ok(batchSummary.text.includes("将新增 2 / 重复重放 1 / 阻断 1"));
  assert.deepEqual(batchSummary.reasons, ["duplicate edition"]);

  const singleReplay = summarizeIntakePreview({ status: "ready", replayed: true });
  assert.equal(singleReplay.replayed, 1);
  assert.equal(singleReplay.willAdd, 0);
  assert.equal(singleReplay.blocked, 0);
});

test("cloud intake queue helpers and Mobile /m contracts are wired", async () => {
  assert.equal(resolveDefaultIntakeTab(true), "cloud");
  assert.equal(resolveDefaultIntakeTab(false), "lookup");

  assert.equal(
    formatCloudPullPreviewSummary({
      total: 0,
      will_add: 0,
      ready: 0,
      replayed: 0,
      needs_decision: 0,
      blocked: 0,
      failed: 0,
      items: [],
    }),
    "云端待入库队列为空。"
  );

  const pvText = formatCloudPullPreviewSummary({
    total: 4,
    will_add: 2,
    ready: 1,
    replayed: 1,
    needs_decision: 2,
    blocked: 1,
    failed: 0,
    linked_existing_work: 1,
    items: [],
  });
  assert.ok(pvText.includes("已拉取 4 条待入库"));
  assert.ok(pvText.includes("将新增 2 / 重复重放 1 / 阻断 1"));
  assert.ok(pvText.includes("自动关联已有专辑"));

  const cmText = formatCloudPullCommitSummary({
    total: 3,
    committed: 1,
    replayed: 1,
    blocked: 1,
    failed: 0,
    acked: 0,
    ack_warning: "ack failed",
    results: [],
  });
  assert.ok(cmText.includes("新增 1，重放 1，阻断 1，已出队 0"));
  assert.ok(cmText.includes("ack failed"));

  const fs = await import("node:fs/promises");
  const collectionApi = await fs.readFile(new URL("../src/api/collectionApi.ts", import.meta.url), "utf8");
  assert.ok(collectionApi.includes("intake_queue_configured: Boolean(meta.intake_queue_configured)"));

  const mobileApiSrc = await fs.readFile(new URL("../src/mobile/api.ts", import.meta.url), "utf8");
  assert.ok(mobileApiSrc.includes('"/api/v1/intake/pull-preview"'));
  assert.ok(mobileApiSrc.includes('"/api/v1/intake/pull-commit"'));

  const overlays = await fs.readFile(new URL("../src/mobile/components/Overlays.tsx", import.meta.url), "utf8");
  assert.ok(overlays.includes("云端同步"));
  assert.ok(overlays.includes("拉取云端待入库"));
  assert.ok(overlays.includes("确认同步入账"));
  assert.ok(overlays.includes("MUSICLIB_INTAKE_QUEUE_URL"));
  // Camera viewfinder path must be replaced with cloud-sync icon.
  assert.ok(!overlays.includes("M4 8V6a2 2 0 0 1 2-2h2M16 4h2a2 2 0 0 1 2 2v2"));
});
