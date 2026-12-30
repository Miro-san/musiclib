// Node 22.6+   node --experimental-strip-types --test test/pcRecordWall.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { getPcSyntheticAlbums } from "../src/components/pc/adapter/pcSyntheticData.ts";
import {
  buildEntityRowData,
  computeDecadeCounts,
  computeIndexRailBuckets,
  computeVisibleAlbums,
  DECADE_ORDER,
  findTypeaheadMatch,
  isPointInSafeTriangle,
  matchesScopeFilters,
  resolveScopeFilterTransition,
  sortRecordAlbums,
} from "../src/components/pc/record/recordWallModel.ts";

test("sortRecordAlbums orders added desc, artist A-Z with # last, and decade with 缺年份 last", () => {
  const scale = getPcSyntheticAlbums("scale-320");
  assert.equal(scale.length, 320);

  const byAdded = sortRecordAlbums(scale, "added");
  assert.equal(byAdded[0].id, "kind-of-blue");
  for (let i = 1; i < byAdded.length; i++) {
    assert.ok(byAdded[i - 1].addedSortKey >= byAdded[i].addedSortKey);
  }

  const byArtist = sortRecordAlbums(scale, "artist");
  const firstHashIdx = byArtist.findIndex((a) => a.artistGroup === "#");
  const lastAlphaIdx = byArtist.reduce(
    (acc, a, idx) => (a.artistGroup !== "#" ? idx : acc),
    -1
  );
  assert.ok(firstHashIdx > lastAlphaIdx, "# group must strictly follow Z");
  const tenCc = byArtist.slice(firstHashIdx).find((a) => a.artist === "10cc");
  assert.ok(tenCc, "10cc should be grouped under # after Z");

  const byDecade = sortRecordAlbums(scale, "decade");
  const firstMissingIdx = byDecade.findIndex((a) => a.decade === "缺年份");
  assert.ok(firstMissingIdx > 0, "scale set must include missing-year albums");
  assert.ok(
    byDecade.slice(firstMissingIdx).every((a) => a.decade === "缺年份"),
    "缺年份 must sit at the end"
  );
});

test("matchesScopeFilters applies AND across multiple media and decade", () => {
  const scale = getPcSyntheticAlbums("scale-320");
  const visual = getPcSyntheticAlbums("visual-12");

  const bothVinylAndCd = computeVisibleAlbums(visual, "added", {
    media: ["Vinyl", "CD"],
    decade: null,
  });
  assert.deepEqual(
    bothVinylAndCd.map((a) => a.id),
    ["kind-of-blue", "blue-train"]
  );

  const cd90s = computeVisibleAlbums(scale, "decade", {
    media: ["CD"],
    decade: "1990s",
  });
  assert.ok(cd90s.length > 0);
  for (const album of cd90s) {
    assert.equal(album.decade, "1990s");
    assert.equal(album.mediaSet.has("CD"), true);
    assert.equal(
      matchesScopeFilters(album, { media: ["CD"], decade: "1990s" }),
      true
    );
  }

  const missingYear = computeVisibleAlbums(scale, "added", {
    media: [],
    decade: "缺年份",
  });
  assert.ok(missingYear.length >= 2);
  assert.ok(missingYear.every((a) => a.year === null));
});

test("computeDecadeCounts sums accurately on visual-12 and scale-320", () => {
  for (const tier of ["visual-12", "scale-320"]) {
    const albums = getPcSyntheticAlbums(tier);
    const { total, byDecade } = computeDecadeCounts(albums);
    assert.equal(total, albums.length);
    const sum = DECADE_ORDER.reduce((acc, d) => acc + (byDecade[d] ?? 0), 0);
    assert.equal(sum, albums.length);
  }
});

test("computeIndexRailBuckets hides rail on added and produces factual tooltips otherwise", () => {
  const scale = getPcSyntheticAlbums("scale-320");
  assert.equal(computeIndexRailBuckets(scale, "added"), null);
  assert.equal(computeIndexRailBuckets([], "artist"), null);

  const artistBuckets = computeIndexRailBuckets(
    sortRecordAlbums(scale, "artist"),
    "artist"
  );
  assert.equal(artistBuckets.length, 27);
  assert.equal(artistBuckets[26].key, "#");
  assert.ok(artistBuckets[26].count > 0);
  for (const b of artistBuckets) {
    if (b.count > 0) {
      assert.equal(b.tooltipText.includes("点击"), false);
      assert.ok(b.tooltipText.includes(`${b.count} 张`));
    }
  }

  const decadeBuckets = computeIndexRailBuckets(
    sortRecordAlbums(scale, "decade"),
    "decade"
  );
  assert.equal(decadeBuckets.length, DECADE_ORDER.length);
  const b1990 = decadeBuckets.find((b) => b.key === "1990s");
  assert.ok(b1990 && b1990.count > 0);
  assert.equal(b1990.tooltipText, `1990s · ${b1990.count} 张`);
});

test("findTypeaheadMatch resolves English, Chinese pinyin, and Japanese romaji", () => {
  const scale = sortRecordAlbums(getPcSyntheticAlbums("scale-320"), "artist");
  assert.equal(findTypeaheadMatch(scale, "md")?.artist, "Miles Davis");
  assert.equal(findTypeaheadMatch(scale, "wf")?.artist, "王菲");
  assert.equal(findTypeaheadMatch(scale, "wangfei")?.artist, "王菲");
  assert.equal(findTypeaheadMatch(scale, "sak")?.artist, "坂本龍一");
  assert.equal(findTypeaheadMatch(scale, "yt")?.artist, "山下達郎");
  assert.equal(findTypeaheadMatch(scale, "zzzzzz"), null);
});

test("buildEntityRowData handles >=6, <6 few-album records, single album, and dotted names", () => {
  const scale = getPcSyntheticAlbums("scale-320");
  const visual = getPcSyntheticAlbums("visual-12");

  const miles = buildEntityRowData(scale, {
    type: "artist",
    name: "Miles Davis",
  });
  assert.ok(miles.albums.length >= 6);
  assert.equal(miles.isFew, false);
  assert.equal(miles.records.length, 0);

  const coltrane = buildEntityRowData(visual, {
    type: "artist",
    name: "John Coltrane",
  });
  assert.equal(coltrane.albums.length, 1);
  assert.equal(coltrane.isFew, true);
  assert.equal(coltrane.isSingle, true);
  assert.equal(coltrane.records.length, 2);

  const blueNote = buildEntityRowData(visual, {
    type: "label",
    name: "Blue Note",
  });
  assert.equal(blueNote.albums.length, 2);
  assert.equal(blueNote.isFew, true);
  assert.equal(blueNote.isSingle, false);
  assert.equal(blueNote.totalCopies, 3);
  assert.equal(blueNote.records.length, 3);

  const bbKing = buildEntityRowData(scale, {
    type: "artist",
    name: "B.B. King",
  });
  assert.ok(bbKing.albums.length >= 1);

  const warner = buildEntityRowData(scale, {
    type: "label",
    name: "Warner Bros.",
  });
  assert.ok(warner.albums.length >= 1);
});

test("resolveScopeFilterTransition restores selectedAlbumId alongside sort and scrollY on clear", () => {
  const scale = sortRecordAlbums(getPcSyntheticAlbums("scale-320"), "added");
  const album277 = scale[276];
  assert.ok(album277);

  // Enter filter from album #277 scrolled down
  const entered = resolveScopeFilterTransition({
    albums: scale,
    currentFilters: { media: [], decade: null },
    nextFilters: { media: ["CD"], decade: null },
    currentSort: "added",
    currentScrollY: 4800,
    currentSelectedAlbumId: album277.id,
    preFilterSnapshot: null,
  });
  assert.equal(entered.resetScrollTop, true);
  assert.equal(entered.restoreScrollY, null);
  assert.deepEqual(entered.nextPreFilterSnapshot, {
    sort: "added",
    scrollY: 4800,
    selectedAlbumId: album277.id,
  });
  assert.notEqual(entered.nextSelectedAlbumId, album277.id);

  // Refine filter to CD + 1990s (must retain original preFilterSnapshot)
  const refined = resolveScopeFilterTransition({
    albums: scale,
    currentFilters: entered.nextFilters,
    nextFilters: { media: ["CD"], decade: "1990s" },
    currentSort: entered.nextSort,
    currentScrollY: 0,
    currentSelectedAlbumId: entered.nextSelectedAlbumId,
    preFilterSnapshot: entered.nextPreFilterSnapshot,
  });
  assert.deepEqual(refined.nextPreFilterSnapshot, entered.nextPreFilterSnapshot);

  // Clear filters after selecting another album inside the filtered result
  const otherFilteredAlbumId = computeVisibleAlbums(scale, "added", {
    media: ["CD"],
    decade: "1990s",
  }).at(-1).id;
  const cleared = resolveScopeFilterTransition({
    albums: scale,
    currentFilters: refined.nextFilters,
    nextFilters: { media: [], decade: null },
    currentSort: refined.nextSort,
    currentScrollY: 120,
    currentSelectedAlbumId: otherFilteredAlbumId,
    preFilterSnapshot: refined.nextPreFilterSnapshot,
  });
  assert.equal(cleared.nextSort, "added");
  assert.equal(cleared.restoreScrollY, 4800);
  assert.equal(cleared.nextSelectedAlbumId, album277.id);
  assert.equal(cleared.nextPreFilterSnapshot, null);
  assert.deepEqual(cleared.nextFilters, { media: [], decade: null });

  // Missing-album guard: never restore a deleted/absent album ID
  const missingCleared = resolveScopeFilterTransition({
    albums: scale,
    currentFilters: { media: ["CD"], decade: "1990s" },
    nextFilters: { media: [], decade: null },
    currentSort: "added",
    currentScrollY: 120,
    currentSelectedAlbumId: otherFilteredAlbumId,
    preFilterSnapshot: {
      sort: "artist",
      scrollY: 900,
      selectedAlbumId: "deleted-album-id",
    },
  });
  assert.equal(missingCleared.nextSort, "artist");
  assert.equal(missingCleared.restoreScrollY, 900);
  assert.equal(missingCleared.nextSelectedAlbumId, otherFilteredAlbumId);
});

test("computeIndexRailBuckets groups artists by artistKey with disambiguation and counts owned albums", () => {
  const scale = getPcSyntheticAlbums("scale-320");
  const sorted = sortRecordAlbums(scale, "artist");
  const buckets = computeIndexRailBuckets(sorted, "artist");
  const wBucket = buckets.find((b) => b.key === "W");
  assert.ok(wBucket && wBucket.artists.length >= 2);
  const sumW = wBucket.artists.reduce((acc, a) => acc + a.albumCount, 0);
  assert.equal(sumW, wBucket.count);
  assert.equal(wBucket.uniqueArtistCount, wBucket.artists.length);

  // Decade buckets have empty artists list.
  const dBuckets = computeIndexRailBuckets(sortRecordAlbums(scale, "decade"), "decade");
  assert.ok(dBuckets.every((b) => b.artists.length === 0));

  // Homonymous artists with distinct artistId must remain separate and disambiguated.
  const base = getPcSyntheticAlbums("visual-12")[0];
  const homoA = {
    ...base,
    id: "homo-a",
    title: "First Echo",
    artistId: "art-1",
    artist: "Same Name",
    artistGroup: "S",
  };
  const homoB = {
    ...base,
    id: "homo-b",
    title: "Second Horizon",
    artistId: "art-2",
    artist: "Same Name",
    artistGroup: "S",
  };
  const homoBuckets = computeIndexRailBuckets([homoA, homoB], "artist");
  const sBucket = homoBuckets.find((b) => b.key === "S");
  assert.equal(sBucket.artists.length, 2);
  assert.equal(sBucket.artists[0].artistKey, "id:art-1");
  assert.equal(sBucket.artists[0].disambiguator, "First Echo");
  assert.equal(sBucket.artists[1].artistKey, "id:art-2");
  assert.equal(sBucket.artists[1].disambiguator, "Second Horizon");
});

test("isPointInSafeTriangle detects corridor points moving toward picker popover", () => {
  const prev = { x: 1400, y: 300 };
  const topRight = { x: 1360, y: 200 };
  const botRight = { x: 1360, y: 420 };
  assert.equal(isPointInSafeTriangle({ x: 1380, y: 310 }, prev, topRight, botRight), true);
  assert.equal(isPointInSafeTriangle({ x: 1380, y: 120 }, prev, topRight, botRight), false);
});
