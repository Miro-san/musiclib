// Node 22.6+   node --experimental-strip-types --test web/test/popGalleryAdapter.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { collectionApi } from "../src/api/collectionApi.ts";
import {
  adaptCopiesToPopAlbums,
  buildReleaseArchive,
  buildTodayFeed,
  clampAmbientRgb,
  clearCoverGlowCache,
  DEFAULT_AMBIENT_RGB,
  deriveCopyDigitalStates,
  evaluateArtistCertification,
  extractCoverGlowColor,
  filterPopAlbumsByQuery,
  getArtistInitial,
  getCachedCoverGlow,
  getPopStageAlbums,
  groupPopAlbumsByArtistInitial,
  groupPopAlbumsByDecade,
  loadPopAlbums,
  normalizePopFormat,
  samplePixelsDominantRgb,
  shouldTriggerArtistCelebration,
  sortPopAlbumsByArtist,
  sortPopAlbumsByDecade,
  sortPopAlbumsByRecent,
} from "../src/lib/popGalleryAdapter.ts";
import {
  DETENT_THROTTLE_MS,
  resetDetentThrottle,
  triggerCelebration,
  triggerDetent,
} from "../src/lib/popHaptics.ts";
import {
  loadPopPersistence,
  makeArtistAlbumKey,
  saveCelebratedArtist,
  saveLastViewed,
  saveSyntheticCompleted,
  saveWishlist,
} from "../src/lib/popStorage.ts";

function makeView(overrides = {}) {
  return {
    copy: {
      id: "copy-1",
      releaseId: "rel-1",
      kind: "physical",
      inventoryNo: "AAAAAAAA",
      ...overrides.copy,
    },
    release: {
      id: "rel-1",
      workId: "work-1",
      format: "LP",
      label: "Columbia",
      catalogNo: "CL 1355",
      country: "US",
      releaseYear: 1959,
      status: "confirmed",
      ...overrides.release,
    },
    work: {
      id: "work-1",
      repertoire: "popular",
      title: "Sample Album",
      artist: "Sample Artist",
      year: 1959,
      ...overrides.work,
    },
    duplicateCount: overrides.duplicateCount ?? 1,
    duplicateIndex: overrides.duplicateIndex ?? 1,
  };
}

test("adaptCopiesToPopAlbums filters out classical works and aggregates Kind of Blue into Vinyl ×3", async () => {
  collectionApi.setDataSource("synthetic");
  const views = await collectionApi.listCopies("standard");
  const albums = adaptCopiesToPopAlbums(views, { dataSource: "synthetic" });

  assert.deepEqual(
    albums.map((a) => a.title),
    ["Kind of Blue", "Undercurrent", "Live at Pit Inn 1979"]
  );

  const kob = albums[0];
  assert.equal(kob.copies.length, 3);
  assert.equal(kob.mergedFormats.length, 1);
  assert.deepEqual(kob.mergedFormats[0], {
    format: "Vinyl",
    count: 3,
    label: "Vinyl ×3",
    firstCopyId: "c-jz-kob-1",
  });
  assert.equal(kob.playbackStatus, "playable");
  assert.equal(kob.backupStatus, "backed_up");
});

test("adaptCopiesToPopAlbums includes live records when repertoire is omitted", () => {
  const unlabeled = makeView({
    work: {
      id: "live-w-1",
      repertoire: undefined,
      title: "Unlabeled Live Album",
      artist: "Live Artist",
      year: 1977,
    },
    release: {
      id: "live-r-1",
      workId: "live-w-1",
      format: "Vinyl Limited Deluxe",
      label: "",
      catalogNo: "",
      country: "",
      releaseYear: 1977,
      status: "pending_confirmation",
    },
  });

  const albums = adaptCopiesToPopAlbums([unlabeled], { dataSource: "live" });
  assert.equal(albums.length, 1);
  assert.equal(albums[0].title, "Unlabeled Live Album");
  assert.equal(albums[0].mergedFormats[0].label, "Vinyl");
  assert.equal(albums[0].releaseArchive.isPendingOnly, true);
});

test("normalizePopFormat strips edition suffixes and never fabricates unknown physical format", () => {
  assert.equal(normalizePopFormat("LP", "physical"), "Vinyl");
  assert.equal(normalizePopFormat("2LP", "physical"), "Vinyl");
  assert.equal(
    normalizePopFormat("180g Vinyl (Deluxe Limited Edition)", "physical"),
    "Vinyl"
  );
  assert.equal(
    normalizePopFormat("SHM-CD Remastered Deluxe", "physical"),
    "CD"
  );
  assert.equal(normalizePopFormat("SACD", "physical"), "CD");
  assert.equal(normalizePopFormat("Cassette Limited", "physical"), "Cassette");
  assert.equal(
    normalizePopFormat("Digital FLAC 24/192 (Deluxe)", "digital"),
    "Digital"
  );
  assert.equal(normalizePopFormat("", "digital"), "Digital");
  assert.equal(normalizePopFormat("", "physical"), null);
  assert.equal(normalizePopFormat("Special Edition", "physical"), null);
});

test("outer merged format labels never leak Deluxe, Limited, Remaster, 180g, or 45RPM", () => {
  const views = [
    makeView({
      copy: { id: "c1" },
      release: {
        id: "r1",
        format: "2LP 180g 45RPM Vinyl (Limited Deluxe Edition)",
      },
    }),
    makeView({
      copy: { id: "c2" },
      release: {
        id: "r2",
        format: "CD Remastered Deluxe",
      },
    }),
    makeView({
      copy: { id: "c3", kind: "digital" },
      release: {
        id: "r3",
        format: "Digital Limited Hi-Res",
      },
    }),
  ];

  const [album] = adaptCopiesToPopAlbums(views);
  assert.deepEqual(
    album.mergedFormats.map((f) => f.label),
    ["Vinyl", "CD", "Digital"]
  );
  for (const fmt of album.mergedFormats) {
    assert.doesNotMatch(
      fmt.label,
      /deluxe|limited|remaster|180g|45rpm/i
    );
  }
});

test("deriveCopyDigitalStates strictly separates playbackStatus and backupStatus for live B2 assets", () => {
  const playableSingle = deriveCopyDigitalStates({
    id: "c1",
    releaseId: "r1",
    kind: "digital",
    inventoryNo: "11111111",
    assetStatus: {
      digitizationStatus: "digitized",
      backupStatus: "single_copy_only",
      consistencyVerified: false,
      storageIndependence: "unknown",
      lastVerifiedAt: null,
      playable: true,
      copyCount: 1,
      fileSetCount: 1,
      distinctLocations: 1,
      verifiedLocations: 0,
      fileSets: [],
    },
  });
  assert.equal(playableSingle.playbackStatus, "playable");
  assert.equal(playableSingle.backupStatus, "single");

  const unverifiedBackup = deriveCopyDigitalStates({
    id: "c2",
    releaseId: "r1",
    kind: "physical",
    inventoryNo: "22222222",
    assetStatus: {
      digitizationStatus: "digitized",
      backupStatus: "backed_up_unverified",
      consistencyVerified: false,
      storageIndependence: "distinct_device_unconfirmed",
      lastVerifiedAt: null,
      playable: false,
      copyCount: 1,
      fileSetCount: 1,
      distinctLocations: 2,
      verifiedLocations: 0,
      fileSets: [],
    },
  });
  assert.equal(unverifiedBackup.playbackStatus, "unverified");
  assert.equal(unverifiedBackup.backupStatus, "single");
  assert.equal(unverifiedBackup.backupDetailText, "有备份待验证");

  const verifiedBoth = deriveCopyDigitalStates({
    id: "c3",
    releaseId: "r1",
    kind: "digital",
    inventoryNo: "33333333",
    assetStatus: {
      digitizationStatus: "archived",
      backupStatus: "verified_backed_up",
      consistencyVerified: true,
      storageIndependence: "distinct_device_unconfirmed",
      lastVerifiedAt: "2026-12-20T00:00:00Z",
      playable: true,
      copyCount: 1,
      fileSetCount: 2,
      distinctLocations: 2,
      verifiedLocations: 2,
      fileSets: [],
    },
  });
  assert.equal(verifiedBoth.playbackStatus, "playable");
  assert.equal(verifiedBoth.backupStatus, "backed_up");

  const noFiles = deriveCopyDigitalStates({
    id: "c4",
    releaseId: "r1",
    kind: "physical",
    inventoryNo: "44444444",
    assetStatus: {
      digitizationStatus: "not_recorded",
      backupStatus: "no_files",
      consistencyVerified: false,
      storageIndependence: "unknown",
      lastVerifiedAt: null,
      playable: false,
      copyCount: 0,
      fileSetCount: 0,
      distinctLocations: 0,
      verifiedLocations: 0,
      fileSets: [],
    },
  });
  assert.equal(noFiles.playbackStatus, "none");
  assert.equal(noFiles.backupStatus, "none");
});

test("album-level playbackStatus rolls up playable > unverified > none independently", () => {
  const mixedUnv = adaptCopiesToPopAlbums([
    makeView({
      copy: {
        id: "c1",
        assetStatus: {
          digitizationStatus: "not_recorded",
          backupStatus: "no_files",
          consistencyVerified: false,
          storageIndependence: "unknown",
          lastVerifiedAt: null,
          playable: false,
          copyCount: 0,
          fileSetCount: 0,
          distinctLocations: 0,
          verifiedLocations: 0,
          fileSets: [],
        },
      },
    }),
    makeView({
      copy: {
        id: "c2",
        assetStatus: {
          digitizationStatus: "digitized",
          backupStatus: "single_copy_only",
          consistencyVerified: false,
          storageIndependence: "unknown",
          lastVerifiedAt: null,
          playable: false,
          copyCount: 1,
          fileSetCount: 1,
          distinctLocations: 1,
          verifiedLocations: 0,
          fileSets: [],
        },
      },
    }),
  ]);
  assert.equal(mixedUnv[0].playbackStatus, "unverified");
  assert.equal(mixedUnv[0].backupStatus, "single");
});

test("buildReleaseArchive degrades gracefully across editorial, credits, and minimal tiers with zero 暂无", () => {
  const work = {
    id: "w1",
    repertoire: "popular",
    title: "Test Album",
    artist: "Test Artist",
  };

  const editorial = buildReleaseArchive(
    work,
    [
      {
        id: "r1",
        workId: "w1",
        format: "LP",
        label: "Blue Note",
        catalogNo: "BLP 1501",
        country: "US",
        releaseYear: 1956,
        status: "confirmed",
      },
    ],
    {
      linerNotes: "Recorded at Van Gelder Studio in Hackensack.",
      credits: [{ role: "制作人", name: "Alfred Lion" }],
    }
  );
  assert.equal(editorial.tier, "editorial");
  assert.equal(editorial.credits.length, 1);
  assert.equal(editorial.primaryFacts.length, 4);

  const credits = buildReleaseArchive(work, [
    {
      id: "r2",
      workId: "w1",
      format: "Cassette",
      label: "Pit Inn Archive",
      catalogNo: "待核对",
      country: "",
      status: "pending_confirmation",
    },
  ]);
  assert.equal(credits.tier, "credits");
  assert.equal(credits.isPendingOnly, true);
  assert.deepEqual(
    credits.primaryFacts.map((f) => f.key),
    ["label"]
  );

  const minimal = buildReleaseArchive(work, [
    {
      id: "r3",
      workId: "w1",
      format: "",
      label: "",
      catalogNo: "待核对",
      country: "",
      status: "pending_confirmation",
    },
  ]);
  assert.equal(minimal.tier, "minimal");
  assert.deepEqual(minimal.primaryFacts, []);
  assert.equal(JSON.stringify(minimal).includes("暂无"), false);
});

test("ambient color helpers clamp neon values, skip invalid pixels, and cache results", async () => {
  const neon = clampAmbientRgb(255, 0, 255);
  assert.equal(neon.length, 3);
  for (const ch of neon) {
    assert.ok(ch >= 0 && ch <= 255);
  }
  assert.ok(Math.max(...neon) - Math.min(...neon) < 130);

  const grey = clampAmbientRgb(180, 180, 180);
  assert.equal(grey[0], grey[1]);
  assert.equal(grey[1], grey[2]);

  // Transparent, near-black, and near-white pixels must fall back to default
  const skipped = samplePixelsDominantRgb([
    255, 0, 0, 0,
    5, 5, 5, 255,
    250, 250, 250, 255,
  ]);
  assert.deepEqual(skipped, DEFAULT_AMBIENT_RGB);

  clearCoverGlowCache();
  assert.equal(getCachedCoverGlow("https://example.test/cover.jpg"), undefined);
  const first = await extractCoverGlowColor("https://example.test/cover.jpg");
  const second = await extractCoverGlowColor("https://example.test/cover.jpg");
  assert.deepEqual(first, DEFAULT_AMBIENT_RGB);
  assert.deepEqual(second, first);
  assert.deepEqual(
    getCachedCoverGlow("https://example.test/cover.jpg"),
    DEFAULT_AMBIENT_RGB
  );
  clearCoverGlowCache();
});

test("getArtistInitial maps English, accented Latin, CJK pinyin, and fallback symbols", () => {
  assert.equal(getArtistInitial("miles davis"), "M");
  assert.equal(getArtistInitial("Miles Davis"), "M");
  assert.equal(getArtistInitial("Édith Piaf"), "E");
  assert.equal(getArtistInitial("王菲"), "W");
  assert.equal(getArtistInitial("万能青年旅店"), "W");
  assert.equal(getArtistInitial("伍佰 & China Blue"), "W");
  assert.equal(getArtistInitial("本田竹広 Trio"), "B");
  assert.equal(getArtistInitial("林忆莲"), "L");
  assert.equal(getArtistInitial("周杰伦"), "Z");
  assert.equal(getArtistInitial("陈奕迅"), "C");
  assert.equal(getArtistInitial("邓丽君"), "D");
  assert.equal(getArtistInitial("齐秦"), "Q");
  assert.equal(getArtistInitial("阿妹"), "A");
  assert.equal(getArtistInitial("2Pac"), "#");
  assert.equal(getArtistInitial("   "), "#");
});

test("decade and recent sorting/grouping place undated items last and record first indexes", () => {
  const sample = [
    makeView({
      copy: { id: "c-1", acquiredAt: "2024-03-14" },
      release: { id: "r-1", workId: "w-a", releaseYear: 1959 },
      work: { id: "w-a", title: "Kind of Blue", artist: "Miles Davis", year: 1959 },
    }),
    makeView({
      copy: { id: "c-2", acquiredAt: "2026-12-20" },
      release: { id: "r-2", workId: "w-b", releaseYear: 1996 },
      work: { id: "w-b", title: "浮躁", artist: "王菲", year: 1996 },
    }),
    makeView({
      copy: { id: "c-3" },
      release: { id: "r-3", workId: "w-c", releaseYear: undefined },
      work: { id: "w-c", title: "Undated Session", artist: "Unknown", year: undefined },
    }),
    makeView({
      copy: { id: "c-4", acquiredAt: "2025-07-01" },
      release: { id: "r-4", workId: "w-d", releaseYear: 1994 },
      work: { id: "w-d", title: "浪人情歌", artist: "伍佰 & China Blue", year: 1994 },
    }),
  ];

  const albums = adaptCopiesToPopAlbums(sample);
  const byDecade = sortPopAlbumsByDecade(albums);
  assert.deepEqual(
    byDecade.map((a) => a.id),
    ["w-b", "w-d", "w-a", "w-c"]
  );

  const decadeGroups = groupPopAlbumsByDecade(byDecade);
  assert.deepEqual(decadeGroups, [
    { decade: "1990s", firstAlbumId: "w-b", firstIndex: 0, count: 2 },
    { decade: "1950s", firstAlbumId: "w-a", firstIndex: 2, count: 1 },
  ]);

  const byRecent = sortPopAlbumsByRecent(albums);
  assert.deepEqual(
    byRecent.map((a) => a.id),
    ["w-b", "w-d", "w-a", "w-c"]
  );
});

test("artist sorting and letter grouping merge multiple W artists and place # last", () => {
  const sample = [
    makeView({
      copy: { id: "c1" },
      release: { id: "r1", workId: "w1", releaseYear: 1996 },
      work: { id: "w1", title: "浮躁", artist: "王菲", year: 1996 },
    }),
    makeView({
      copy: { id: "c2" },
      release: { id: "r2", workId: "w2", releaseYear: 2020 },
      work: { id: "w2", title: "冀西南林路行", artist: "万能青年旅店", year: 2020 },
    }),
    makeView({
      copy: { id: "c3" },
      release: { id: "r3", workId: "w3", releaseYear: 1994 },
      work: { id: "w3", title: "浪人情歌", artist: "伍佰 & China Blue", year: 1994 },
    }),
    makeView({
      copy: { id: "c4" },
      release: { id: "r4", workId: "w4", releaseYear: 1977 },
      work: { id: "w4", title: "Heavy Weather", artist: "Weather Report", year: 1977 },
    }),
    makeView({
      copy: { id: "c5" },
      release: { id: "r5", workId: "w5", releaseYear: 1960 },
      work: { id: "w5", title: "Incredible Jazz Guitar", artist: "Wes Montgomery", year: 1960 },
    }),
    makeView({
      copy: { id: "c6" },
      release: { id: "r6", workId: "w6", releaseYear: 1998 },
      work: { id: "w6", title: "100% Album", artist: "99ers", year: 1998 },
    }),
  ];

  const albums = adaptCopiesToPopAlbums(sample);
  const byArtist = sortPopAlbumsByArtist(albums);
  assert.equal(byArtist[byArtist.length - 1].artist, "99ers");

  const groups = groupPopAlbumsByArtistInitial(byArtist);
  assert.deepEqual(
    groups.map((g) => g.letter),
    ["W", "#"]
  );
  assert.equal(groups[0].artists.length, 5);
  assert.equal(groups[1].artists[0].artist, "99ers");

  const filtered = filterPopAlbumsByQuery(byArtist, "1996");
  assert.deepEqual(
    filtered.map((a) => a.title),
    ["浮躁"]
  );

  const stage = getPopStageAlbums(albums, "decades", "199");
  assert.deepEqual(
    stage.map((a) => a.id),
    ["w6", "w1", "w3"]
  );
});

test("triggerDetent enforces >= 35ms throttle and suppresses on reduced motion", () => {
  resetDetentThrottle();
  assert.ok(DETENT_THROTTLE_MS >= 35);
  assert.equal(triggerDetent({ now: 100, reducedMotion: true }), false);
  assert.equal(triggerDetent({ now: 100, reducedMotion: false }), true);
  assert.equal(triggerDetent({ now: 110, reducedMotion: false }), false);
  assert.equal(triggerDetent({ now: 134, reducedMotion: false }), false);
  assert.equal(triggerDetent({ now: 135, reducedMotion: false }), true);
  resetDetentThrottle();
});

test("evaluateArtistCertification enforces studio-only, vinylComplete, and losslessVerified boundaries", async () => {
  collectionApi.setDataSource("synthetic");
  const albums = await loadPopAlbums("standard", "synthetic");

  // Bill Evans & Jim Hall: 2 studio albums owned (live excluded), Digital only, playable
  const evans = evaluateArtistCertification("Bill Evans & Jim Hall", albums, {
    dataSource: "synthetic",
  });
  assert.equal(evans.hasDiscographyCatalog, true);
  assert.equal(evans.ownedStudioCount, 2);
  assert.equal(evans.totalStudioCount, 2);
  assert.equal(evans.studioComplete, true);
  assert.equal(evans.vinylComplete, false);
  assert.equal(evans.losslessVerified, true);

  // Cannonball Adderley: 1/2 studio albums (compilation excluded), Vinyl + playable
  const cbBefore = evaluateArtistCertification("Cannonball Adderley", albums, {
    dataSource: "synthetic",
  });
  assert.equal(cbBefore.ownedStudioCount, 1);
  assert.equal(cbBefore.totalStudioCount, 2);
  assert.equal(cbBefore.studioComplete, false);
  assert.equal(cbBefore.vinylComplete, false);
  assert.equal(cbBefore.losslessVerified, true);

  const completedKey = makeArtistAlbumKey(
    "Cannonball Adderley",
    "Know What I Mean?"
  );
  const cbAfter = evaluateArtistCertification("Cannonball Adderley", albums, {
    dataSource: "synthetic",
    syntheticCompleted: { [completedKey]: true },
  });
  assert.equal(cbAfter.ownedStudioCount, 2);
  assert.equal(cbAfter.studioComplete, true);
  assert.equal(cbAfter.vinylComplete, true);
  assert.equal(cbAfter.losslessVerified, true);

  // Honda Trio: Live at Pit Inn 1979 is live, so studio owned count stays 0/1
  const honda = evaluateArtistCertification("本田竹広 Trio", albums, {
    dataSource: "synthetic",
  });
  assert.equal(honda.ownedStudioCount, 0);
  assert.equal(honda.totalStudioCount, 1);
  assert.equal(honda.studioComplete, false);
  assert.equal(honda.otherOwnedAlbums.length, 1);
  assert.equal(honda.losslessVerified, false);
});

test("evaluateArtistCertification and buildTodayFeed degrade honestly in live mode", () => {
  const liveAlbums = adaptCopiesToPopAlbums(
    [
      makeView({
        copy: {
          id: "live-c1",
          assetStatus: {
            digitizationStatus: "archived",
            backupStatus: "verified_backed_up",
            consistencyVerified: true,
            storageIndependence: "distinct_device_unconfirmed",
            lastVerifiedAt: "2026-12-20T00:00:00Z",
            playable: true,
            copyCount: 1,
            fileSetCount: 2,
            distinctLocations: 2,
            verifiedLocations: 2,
            fileSets: [],
          },
        },
        release: { id: "live-r1", workId: "live-w1", releaseYear: 2023 },
        work: {
          id: "live-w1",
          repertoire: undefined,
          title: "Recent Live Album",
          artist: "Miles Davis",
          year: 2023,
        },
      }),
    ],
    { dataSource: "live" }
  );

  // Even if artist name matches synthetic catalog, live mode MUST NOT fabricate totals
  const liveCert = evaluateArtistCertification("Miles Davis", liveAlbums, {
    dataSource: "live",
  });
  assert.equal(liveCert.hasDiscographyCatalog, false);
  assert.equal(liveCert.totalStudioCount, null);
  assert.equal(liveCert.studioComplete, false);
  assert.equal(liveCert.vinylComplete, false);
  assert.equal(liveCert.losslessVerified, true);

  // With no matching editorial items, live Today degrades gracefully to all albums
  const liveFeed = buildTodayFeed(liveAlbums, {
    dataSource: "live",
    now: new Date("2026-12-29T00:00:00Z"),
    artistCerts: { "Miles Davis": liveCert },
  });
  assert.equal(liveFeed.length, 1);
  assert.equal(liveFeed[0].editorial, undefined);
  assert.equal(liveFeed[0].album.id, "live-w1");
});

test("buildTodayFeed populates 3 curated cards in synthetic mode and clears long_unplayed once viewed", async () => {
  collectionApi.setDataSource("synthetic");
  const albums = await loadPopAlbums("standard", "synthetic");
  const artistCerts = {};
  for (const alb of albums) {
    artistCerts[alb.artist] = evaluateArtistCertification(alb.artist, albums, {
      dataSource: "synthetic",
    });
  }

  const feed = buildTodayFeed(albums, {
    dataSource: "synthetic",
    now: new Date("2026-12-29T00:00:00Z"),
    artistCerts,
  });
  assert.deepEqual(
    feed.map((e) => e.editorial?.type),
    ["on_this_day", "set_completed", "long_unplayed"]
  );
  assert.equal(feed[2].editorial.unplayedDays, 182);

  const clearedFeed = buildTodayFeed(albums, {
    dataSource: "synthetic",
    now: new Date("2026-12-29T00:00:00Z"),
    lastViewedMap: { "w-somethin": "2026-12-28T00:00:00Z" },
    artistCerts,
  });
  assert.deepEqual(
    clearedFeed.map((e) => e.editorial?.type),
    ["on_this_day", "set_completed"]
  );
});

test("shouldTriggerArtistCelebration is idempotent and triggerCelebration honors reducedMotion", () => {
  assert.equal(
    shouldTriggerArtistCelebration({
      wasStudioComplete: false,
      isStudioComplete: true,
      celebratedAt: undefined,
    }),
    true
  );
  assert.equal(
    shouldTriggerArtistCelebration({
      wasStudioComplete: false,
      isStudioComplete: true,
      celebratedAt: "2026-12-29T00:00:00Z",
    }),
    false
  );
  assert.equal(
    shouldTriggerArtistCelebration({
      wasStudioComplete: true,
      isStudioComplete: true,
      celebratedAt: undefined,
    }),
    false
  );
  assert.equal(
    shouldTriggerArtistCelebration({
      wasStudioComplete: false,
      isStudioComplete: false,
      celebratedAt: undefined,
    }),
    false
  );

  assert.equal(triggerCelebration({ reducedMotion: true }), false);
  assert.equal(triggerCelebration({ reducedMotion: false }), true);
});

test("popStorage persists and restores lastViewed, wishlist, syntheticCompleted, and celebrated", () => {
  const store = new Map();
  const mockStorage = {
    getItem: (k) => (store.has(k) ? store.get(k) : null),
    setItem: (k, v) => store.set(k, v),
  };

  saveLastViewed({ "w-somethin": "2026-12-29T00:00:00Z" }, mockStorage);
  saveWishlist({ "Miles Davis::Milestones": true }, mockStorage);
  saveSyntheticCompleted({ "Cannonball Adderley::Know What I Mean?": true }, mockStorage);
  saveCelebratedArtist({ "Cannonball Adderley": "2026-12-29T01:00:00Z" }, mockStorage);

  const loaded = loadPopPersistence(mockStorage);
  assert.deepEqual(loaded.lastViewed, { "w-somethin": "2026-12-29T00:00:00Z" });
  assert.deepEqual(loaded.wishlist, { "Miles Davis::Milestones": true });
  assert.deepEqual(loaded.syntheticCompleted, {
    "Cannonball Adderley::Know What I Mean?": true,
  });
  assert.deepEqual(loaded.celebrated, {
    "Cannonball Adderley": "2026-12-29T01:00:00Z",
  });
});
