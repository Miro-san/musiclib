// Node 22.6+   node --experimental-strip-types --test web/test/popGalleryAdapter.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { collectionApi } from "../src/api/collectionApi.ts";
import {
  adaptCopiesToPopAlbums,
  buildReleaseArchive,
  clampAmbientRgb,
  clearCoverGlowCache,
  DEFAULT_AMBIENT_RGB,
  deriveCopyDigitalStates,
  extractCoverGlowColor,
  getCachedCoverGlow,
  normalizePopFormat,
  samplePixelsDominantRgb,
} from "../src/lib/popGalleryAdapter.ts";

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
