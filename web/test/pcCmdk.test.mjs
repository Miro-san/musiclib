// Node 22.6+   node --experimental-strip-types --test test/pcCmdk.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { adaptApiPopAlbumToPcAlbum } from "../src/components/pc/adapter/pcRecordAdapter.ts";
import { getPcSyntheticAlbums } from "../src/components/pc/adapter/pcSyntheticData.ts";
import {
  isFileOrPathQuery,
  parseCmdkScopeQuery,
} from "../src/components/pc/cmdk/cmdkScopeParser.ts";
import {
  createDefaultRecordCmdkRegistry,
  resolveCmdkSections,
} from "../src/components/pc/cmdk/sectionRegistry.ts";
import { buildEntityRowData, computeIndexRailBuckets, computeVisibleAlbums } from "../src/components/pc/record/recordWallModel.ts";

function makeCtx(albums, scope = null) {
  const calls = [];
  return {
    calls,
    ctx: {
      albums,
      activeScope: scope,
      onOpenAlbum: (album) => calls.push({ type: "album", id: album.id }),
      onOpenCopy: (album, copyId, revealRipPath) =>
        calls.push({
          type: "copy",
          id: album.id,
          copyId,
          revealRipPath: Boolean(revealRipPath),
        }),
      onOpenArtist: (name) => calls.push({ type: "artist", name }),
    },
  };
}

test("parseCmdkScopeQuery parses media/decade combinations and matches wall filter counts", () => {
  const scale = getPcSyntheticAlbums("scale-320");

  const scope90Cd = parseCmdkScopeQuery("90s CD", scale);
  assert.ok(scope90Cd);
  assert.equal(scope90Cd.decade, "1990s");
  assert.deepEqual(scope90Cd.media, ["CD"]);
  const wall90Cd = computeVisibleAlbums(scale, "added", {
    media: scope90Cd.media,
    decade: scope90Cd.decade,
  });
  assert.equal(scope90Cd.hitCount, wall90Cd.length);
  assert.ok(scope90Cd.hitCount > 0);

  const scopeVinyl60 = parseCmdkScopeQuery("黑胶 60s", scale);
  assert.ok(scopeVinyl60);
  assert.equal(scopeVinyl60.decade, "1960s");
  assert.deepEqual(scopeVinyl60.media, ["Vinyl"]);

  const scopeMissing = parseCmdkScopeQuery("缺年份", scale);
  assert.ok(scopeMissing);
  assert.equal(scopeMissing.decade, "缺年份");
  assert.deepEqual(scopeMissing.media, []);

  assert.equal(parseCmdkScopeQuery("CL 1355", scale), null);
  assert.equal(parseCmdkScopeQuery("EAC .flac", scale), null);
  assert.equal(parseCmdkScopeQuery("90s CD Miles", scale), null);
  assert.equal(parseCmdkScopeQuery("", scale), null);
});

test("catalog exact match pins first (normalized, uncapped) and deduplicates from copies", () => {
  const registry = createDefaultRecordCmdkRegistry();
  const base = getPcSyntheticAlbums("visual-12");

  // Exact match with spaces / stripped / hyphenated forms
  for (const q of ["CL 1355", "cl1355", "CL-1355"]) {
    const { ctx, calls } = makeCtx(base);
    const sections = resolveCmdkSections(registry, "record", q, ctx);
    assert.equal(sections[0].id, "record-catalog-exact");
    assert.equal(sections[0].title, "目录号");
    assert.equal(sections[0].visibleItems.length, 1);
    assert.equal(sections[0].hasMore, false);
    assert.equal(
      sections.some((s) => s.id === "record-copies"),
      false,
      "exact catalog hit should not duplicate inside record-copies"
    );
    sections[0].visibleItems[0].onSelect();
    assert.deepEqual(calls[0], {
      type: "copy",
      id: "kind-of-blue",
      copyId: "kind-of-blue-copy-2",
      revealRipPath: false,
    });
  }

  // Uncapped behavior when > 3 copies share the same catalog code
  const dupAlbum = {
    ...base[0],
    id: "dup-cat",
    copies: Array.from({ length: 4 }, (_, i) => ({
      ...base[0].copies[0],
      copyId: `dup-${i + 1}`,
      catalogCode: "DUP-999",
    })),
  };
  const { ctx } = makeCtx([dupAlbum]);
  const dupSections = resolveCmdkSections(registry, "record", "DUP 999", ctx);
  assert.equal(dupSections[0].id, "record-catalog-exact");
  assert.equal(dupSections[0].visibleItems.length, 4);
  assert.equal(dupSections[0].hasMore, false);
});

test("same catalog number keeps pending and confirmed copies distinguishable", () => {
  const release = (id, status, shelf) => ({
    release: { id, status, catalog_number: "CL 1355", format: "LP" },
    copies: [{
      item: { id, kind: "physical", shelf_location: shelf },
      asset_status: { file_sets: [] },
    }],
  });
  const album = adaptApiPopAlbumToPcAlbum({
    id: "blue", title: "Kind of Blue", artist_display: "Miles Davis",
    releases: [
      release("one", "pending_confirmation", "A-2"),
      release("two", "confirmed", "B-3"),
    ],
  });
  const { ctx, calls } = makeCtx([album]);
  const [pinned] = resolveCmdkSections(createDefaultRecordCmdkRegistry(), "record", "CL 1355", ctx);
  assert.equal(pinned.visibleItems.length, 2);
  const [pending, confirmed] = pinned.visibleItems;
  assert.match(pending.title, /版次待确认/);
  assert.doesNotMatch(confirmed.title, /版次待确认/);
  assert.match(pending.subtitle, /A-2/);
  assert.match(confirmed.subtitle, /B-3/);
  pending.onSelect();
  assert.equal(calls[0].copyId, "one");
});

test("rip path search triggers only on path-like queries and works for live rel_dir", () => {
  assert.equal(isFileOrPathQuery("Kind of Blue"), false);
  assert.equal(isFileOrPathQuery("EAC"), true);
  assert.equal(isFileOrPathQuery(".flac"), true);
  assert.equal(isFileOrPathQuery("Miles/1959"), true);

  const registry = createDefaultRecordCmdkRegistry();
  const visual = getPcSyntheticAlbums("visual-12");
  const { ctx, calls } = makeCtx(visual);

  const sections = resolveCmdkSections(registry, "record", "EAC .flac", ctx);
  assert.equal(sections[0].id, "record-rip-files");
  assert.equal(sections[0].title, "抓轨文件");
  assert.equal(sections[0].visibleItems.length, 3);
  assert.equal(sections[0].hasMore, true);
  sections[0].visibleItems[0].onSelect();
  assert.equal(calls[0].revealRipPath, true);

  const expanded = resolveCmdkSections(
    registry,
    "record",
    "EAC .flac",
    ctx,
    { "record-rip-files": true }
  );
  assert.ok(expanded[0].visibleItems.length > 3);
  assert.equal(expanded[0].hasMore, false);

  // Live API adapted file_sets[].rel_dir match
  const liveAlbum = adaptApiPopAlbumToPcAlbum({
    id: "live-rel-1",
    work_id: "w-live-1",
    title: "Live Session",
    artist_display: "Miles Davis",
    releases: [
      {
        release: {
          id: "rel-1",
          format: "CD",
          label: "Columbia",
          catalog_number: "CK 1234",
          release_year: 1995,
          status: "confirmed",
          artists: [],
        },
        copies: [
          {
            item: {
              id: "copy-live-1",
              kind: "physical",
              created_at: "2026-01-01T00:00:00Z",
            },
            asset_status: {
              playable: true,
              digitization_status: "digitized",
              backup_status: "single_copy",
              distinct_locations: 1,
              verified_locations: 0,
              file_sets: [
                {
                  location_name: "NAS",
                  rel_dir: "Jazz/Miles Davis/Live Session [EAC]",
                },
              ],
            },
          },
        ],
      },
    ],
  });
  const live = makeCtx([liveAlbum]);
  const liveSections = resolveCmdkSections(
    registry,
    "record",
    "Jazz/Miles",
    live.ctx
  );
  assert.equal(liveSections[0].id, "record-rip-files");
  liveSections[0].visibleItems[0].onSelect();
  assert.equal(live.calls[0].revealRipPath, true);
  assert.equal(live.calls[0].copyId, "copy-live-1");
});

test("sections enforce fixed ordering (notes strictly bottom) and multi-lingual aliases", () => {
  const registry = createDefaultRecordCmdkRegistry();
  const scale = getPcSyntheticAlbums("scale-320");

  // Multi-lingual alias match
  const sSak = resolveCmdkSections(
    registry,
    "record",
    "Sakamoto",
    makeCtx(scale).ctx
  );
  assert.ok(
    sSak
      .find((s) => s.id === "record-artists")
      ?.visibleItems.some((item) => item.title === "坂本龍一")
  );

  const sWf = resolveCmdkSections(
    registry,
    "record",
    "wangfei",
    makeCtx(scale).ctx
  );
  assert.ok(
    sWf
      .find((s) => s.id === "record-artists")
      ?.visibleItems.some((item) => item.title === "王菲")
  );

  // Ordering with notes strictly bottom (query "CL 1355" hits catalog + notes)
  const ord = resolveCmdkSections(
    registry,
    "record",
    "CL 1355",
    makeCtx(scale).ctx
  );
  assert.equal(ord[0].id, "record-catalog-exact");
  assert.equal(ord[ord.length - 1].id, "record-notes");

  // Standard 4-group priority check on broad term
  const broad = resolveCmdkSections(
    registry,
    "record",
    "Blue",
    makeCtx(scale).ctx
  );
  const ids = broad.map((s) => s.id);
  const expectedOrder = [
    "record-albums",
    "record-artists",
    "record-copies",
    "record-notes",
  ].filter((id) => ids.includes(id));
  assert.deepEqual(ids, expectedOrder);
});

test("distinct artist IDs stay separate from namesakes in search, rail and artist rows", () => {
  const template = getPcSyntheticAlbums("visual-12")[0];
  const albums = ["a", "b", "a"].map((artistId, i) => ({
    ...template, artistId, artist: "Twin", artistGroup: "T",
    id: "record-" + i, title: "Album " + i,
  }));
  const { ctx } = makeCtx(albums);
  const destinations = [];
  ctx.onOpenArtist = (name, artistId) => {
    const row = buildEntityRowData(albums, { type: "artist", name, artistId });
    destinations.push(row.albums.map((a) => a.id).sort());
  };
  const sections = resolveCmdkSections(createDefaultRecordCmdkRegistry(), "record", "Twin", ctx);
  const artists = sections.find((s) => s.id === "record-artists").visibleItems;
  assert.equal(artists.length, 2);
  assert.notEqual(artists[0].id, artists[1].id);
  assert.match(artists[0].subtitle, /2 张专辑 · Album 0/);
  assert.match(artists[1].subtitle, /1 张专辑 · Album 1/);
  for (const artist of artists) artist.onSelect();
  assert.deepEqual(destinations, [["record-0", "record-2"], ["record-1"]]);
  const rail = computeIndexRailBuckets(albums, "artist");
  assert.equal(rail.find((b) => b.key === "T").uniqueArtistCount, 2);
  assert.equal(buildEntityRowData(albums, { type: "artist", name: "Twin" }).albums.length, 3);
});
