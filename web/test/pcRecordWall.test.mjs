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
  matchesScopeFilters,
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
