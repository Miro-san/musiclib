// Node 22.6+   node --experimental-strip-types --test test/pcRecordAdapter.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import {
  adaptApiPopAlbumToPcAlbum,
  getArtistGroupAndSortKey,
  loadPcRecordAlbums,
} from "../src/components/pc/adapter/pcRecordAdapter.ts";
import { getPcSyntheticAlbums } from "../src/components/pc/adapter/pcSyntheticData.ts";
import {
  createCmdkSectionRegistry,
  createDefaultRecordCmdkRegistry,
} from "../src/components/pc/cmdk/sectionRegistry.ts";

function makeLiveAlbumDto(overrides = {}) {
  return {
    id: "release:rel-1",
    title: "Kind of Blue",
    primary_artist_id: "artist-md",
    artist_display: "Miles Davis",
    first_release_year: 1959,
    vinyl_available: true,
    studio_catalog_order: null,
    archive: {
      tier: "minimal",
      credits: [],
      liner_notes: "",
      release_status: "confirmed",
    },
    last_viewed_at: null,
    view_count: 0,
    copy_count: 1,
    release_count: 1,
    releases: [
      {
        release: {
          id: "rel-1",
          title: "Kind of Blue",
          label: "Columbia",
          catalog_number: "CL 1355",
          barcode: "",
          release_year: 1959,
          year_precision: "exact",
          release_date_text: "1959",
          country: "US",
          format: "LP",
          status: "confirmed",
          notes: "",
          artist_display: "Miles Davis",
          artists: [
            {
              artist_id: "artist-md",
              position: 1,
              role: "main",
              credited_name: "Miles Davis",
              canonical_name: "Miles Davis",
            },
          ],
          version: 1,
          created_at: "2026-12-01T00:00:00Z",
          updated_at: "2026-12-01T00:00:00Z",
        },
        copies: [
          {
            item: {
              id: "item-11111111",
              release_id: "rel-1",
              kind: "physical",
              status: "active",
              acquired_on: "",
              created_at: "2026-12-10T08:00:00Z",
              updated_at: "2026-12-10T08:00:00Z",
              condition: "VG+",
              shelf_location: "Rack A",
              notes: "六眼单声道",
            },
            release: {
              id: "rel-1",
              title: "Kind of Blue",
              label: "Columbia",
              catalog_number: "CL 1355",
              barcode: "",
              release_year: 1959,
              year_precision: "exact",
              release_date_text: "1959",
              country: "US",
              format: "LP",
              status: "confirmed",
              notes: "",
              artist_display: "Miles Davis",
              artists: [],
              version: 1,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
            duplicate_count: 1,
            duplicate_index: 1,
            asset_status: {
              digitization_status: "digitized",
              backup_status: "single_copy_only",
              consistency_verified: false,
              storage_independence: "unknown",
              last_verified_at: null,
              playable: true,
              copy_count: 1,
              file_set_count: 1,
              distinct_locations: 1,
              verified_locations: 0,
              file_sets: [
                {
                  file_set_id: "fs-1",
                  digital_copy_id: "dc-1",
                  root_id: "nas",
                  location_name: "NAS",
                  location_kind: "primary_library",
                  role: "primary",
                  rel_dir: "Miles Davis/1959 - Kind of Blue [EAC]",
                  verify_status: "unverified",
                  audio_files: 5,
                  total_files: 7,
                  total_bytes: 300000000,
                },
              ],
            },
          },
        ],
        tracks: [],
        archive: {
          tier: "minimal",
          credits: [],
          liner_notes: "",
          release_status: "confirmed",
        },
        repertoire: "pop",
      },
    ],
    ...overrides,
  };
}

test("live adapter retains file_sets[].rel_dir, falls back to created_at, obeys R8, and counts K2 honestly", () => {
  const album = adaptApiPopAlbumToPcAlbum(makeLiveAlbumDto(), {
    "release:rel-1": "2026-12-25T10:00:00Z",
  });

  assert.equal(album.copies.length, 1);
  const copy = album.copies[0];
  // Must retain file_sets[].rel_dir (fixing popGalleryAdapter dropping it).
  assert.deepEqual(copy.ripPaths, [
    "NAS: Miles Davis/1959 - Kind of Blue [EAC]",
  ]);
  // Must fall back to item.created_at when acquired_on is empty.
  assert.equal(album.addedSortKey, "2026-12-10T08:00:00Z");
  // R8 honesty: never invent role, personal notes, or codec bitrates.
  assert.equal(copy.role, undefined);
  assert.equal(copy.attachedRipLabel, "已关联数字抓轨");
  assert.equal(album.albumNote, undefined);
  // K2: physical rip does NOT count as a Digital copy.
  assert.equal(album.mediaSet.has("Vinyl"), true);
  assert.equal(album.mediaSet.has("Digital"), false);
  // Merged localStorage lastViewed for unlinked release:<uuid>.
  assert.equal(album.lastViewedAt, "2026-12-25T10:00:00Z");
});

test("PC counts owned media by item kind even when the shared release format disagrees", () => {
  const dto = makeLiveAlbumDto();
  const group = dto.releases[0];
  group.release.format = "CD";
  const digital = structuredClone(group.copies[0]);
  digital.item = { ...digital.item, id: "digital-1", kind: "digital" };
  group.copies.push(digital);
  const mixed = adaptApiPopAlbumToPcAlbum(dto);
  assert.deepEqual(mixed.copies.map((copy) => copy.medium), ["CD", "Digital"]);
  assert.deepEqual([...mixed.mediaSet], ["CD", "Digital"]);
  assert.equal(mixed.copies[1].attachedRipLabel, undefined);

  group.copies.pop();
  group.release.format = "Digital FLAC";
  const physical = adaptApiPopAlbumToPcAlbum(dto);
  assert.equal(physical.copies.length, 1);
  assert.equal(physical.copies[0].medium, null);
  assert.equal(physical.copies[0].rawFormat, undefined);
  assert.equal(physical.mediaSet.has("Digital"), false);
});

test("getArtistGroupAndSortKey maps English, Japanese Romaji, and Chinese Pinyin", () => {
  assert.equal(getArtistGroupAndSortKey("Miles Davis").artistGroup, "M");
  assert.equal(getArtistGroupAndSortKey("坂本龍一").artistGroup, "S");
  assert.equal(getArtistGroupAndSortKey("山下達郎").artistGroup, "Y");
  assert.equal(getArtistGroupAndSortKey("王菲").artistGroup, "W");
  assert.equal(getArtistGroupAndSortKey("10cc").artistGroup, "#");
});

test("synthetic visual-12 and scale-320 datasets stay clean and use root /covers/ paths", () => {
  const visual = getPcSyntheticAlbums("visual-12");
  assert.equal(visual.length, 12);
  const realCovers = visual.filter((a) => a.coverUrl);
  assert.equal(realCovers.length, 4);
  for (const a of realCovers) {
    assert.ok(a.coverUrl.startsWith("/covers/"));
  }

  const scale = getPcSyntheticAlbums("scale-320");
  assert.equal(scale.length, 320);
  for (const a of scale) {
    assert.ok(!(a.albumNote || "").includes("沉浸感"));
    assert.ok(!(a.albumNote || "").includes("用于验证规模数据"));
    for (const c of a.copies) {
      assert.ok(!(c.attachedRipLabel || "").includes("不另计藏品"));
      assert.ok(!(c.note || "").includes("规模验证样本"));
    }
  }
});

test("PC distinguishes an empty live ledger from an incomplete or failed read", async () => {
  const load = (response) => loadPcRecordAlbums({
    dataSource: "live",
    syntheticTier: "visual-12",
    storage: null,
    fetchPopAlbumsImpl: async () => response,
  });
  assert.deepEqual(await load({ albums: [], total: 0 }), []);
  await assert.rejects(load({ total: 1 }), /收藏数据/);
  await assert.rejects(load({ albums: [], total: 1 }), /收藏数据/);
  await assert.rejects(load(Promise.reject(new Error("HTTP 503"))), /HTTP 503/);
  assert.equal((await load({ albums: [makeLiveAlbumDto()], total: 1 })).length, 1);
});

test("loadPcRecordAlbums live mode sorts by acquired_on || created_at desc and badges lastViewed", async () => {
  const older = makeLiveAlbumDto({ id: "release:old", title: "Older" });
  older.releases[0].copies[0].item.created_at = "2026-01-01T00:00:00Z";
  const newer = makeLiveAlbumDto({
    id: "release:new",
    title: "Newer",
    last_viewed_at: "2026-12-29T00:00:00Z",
  });
  newer.releases[0].copies[0].item.created_at = "2026-12-20T00:00:00Z";

  const albums = await loadPcRecordAlbums({
    dataSource: "live",
    syntheticTier: "visual-12",
    fetchPopAlbumsImpl: async () => ({ albums: [older, newer], total: 2 }),
    storage: null,
  });

  assert.deepEqual(
    albums.map((a) => a.title),
    ["Newer", "Older"]
  );
  assert.equal(albums[0].factLabel, "上次看到这里");
  assert.equal(albums[1].factLabel, undefined);
});

test("cmdk Section Registry registers Record Hall 4 core groups + catalog/files and allows future hall registration", () => {
  const registry = createDefaultRecordCmdkRegistry();
  const recordIds = registry.getForHall("record").map((s) => s.id);
  assert.deepEqual(recordIds, [
    "record-catalog-exact",
    "record-rip-files",
    "record-albums",
    "record-artists",
    "record-copies",
    "record-notes",
  ]);
  assert.equal(registry.getForHall("classical").length, 0);

  // Verify exact catalog match hits uncapped with CL 1355 normalized lookup.
  const albums = getPcSyntheticAlbums("visual-12");
  const ctx = {
    albums,
    onOpenAlbum: () => {},
    onOpenCopy: () => {},
    onOpenArtist: () => {},
  };
  const catSection = registry
    .getForHall("record")
    .find((s) => s.id === "record-catalog-exact");
  assert.equal(catSection.maxVisible, null);
  assert.equal(catSection.when("cl1355", ctx), true);
  const hits = catSection.resolve("cl1355", ctx);
  assert.equal(hits.length, 1);
  assert.ok(hits[0].title.includes("Kind of Blue"));

  // Future Stage 5 Classical Hall plug-in check.
  const custom = createCmdkSectionRegistry();
  custom.register({
    id: "classical-works",
    hall: "classical",
    title: "作品",
    priority: 10,
    maxVisible: 3,
    resolve: () => [],
  });
  assert.equal(custom.getForHall("record").length, 0);
  assert.equal(custom.getForHall("classical").length, 1);
});

test("PC never promotes location counts to verified backups or non-audio sets to rips", () => {
  const dto = makeLiveAlbumDto();
  const status = dto.releases[0].copies[0].asset_status;
  const read = () => adaptApiPopAlbumToPcAlbum(dto).copies[0];
  status.distinct_locations = 3;
  status.verified_locations = 2;
  for (const [state, expected] of [
    ["attention_required", "可播放 · 备份需检查"],
    ["backed_up_unverified", "可播放 · 备份未验证"],
    ["verified_backed_up", "可播放 · 已校验备份"],
    ["single_copy_only", "可播放 · 单份"],
  ]) {
    status.backup_status = state;
    assert.equal(read().scanStatusText, expected);
  }
  status.playable = false;
  status.digitization_status = "not_recorded";
  status.file_sets[0].audio_files = 0;
  assert.equal(read().attachedRipLabel, undefined);
  assert.equal(read().scanStatusText, undefined);
  status.backup_status = "attention_required";
  assert.equal(read().scanStatusText, "备份需检查");
});

test("live adapter maps multi-disc tracks, credits, liner notes, release archive, and acquisition fields with R8 honesty", () => {
  const dto = makeLiveAlbumDto({
    archive: {
      tier: "editorial",
      credits: [
        { role: "Producer", value: "Irving Townsend" },
        { role: "", value: "ignored" },
      ],
      liner_notes: "Album liner note.",
      release_status: "confirmed",
    },
  });
  const relGroup = dto.releases[0];
  relGroup.release.barcode = "074646493526";
  relGroup.release.release_date_text = "1959-08-17";
  relGroup.release.country = "US";
  relGroup.release.notes = "Six-eye mono pressing";
  relGroup.copies[0].item.acquired_on = "2024-05-12";
  relGroup.copies[0].item.acquisition_channel = "Disk Union";
  relGroup.tracks = [
    { disc_number: 2, track_number: 1, title: "Bonus", duration: "4:00", has_lyrics: false },
    { disc_number: 1, track_number: 2, title: "Second", duration: "5:10", has_lyrics: true },
    { disc_number: 1, track_number: 1, title: "First", duration: "3:45", has_lyrics: true },
  ];
  relGroup.archive = {
    tier: "credits",
    credits: [
      { role: "Producer", value: "Irving Townsend" },
      { role: "Engineer", value: "Fred Plaut" },
    ],
    liner_notes: "Release liner note.",
    release_status: "confirmed",
  };

  const album = adaptApiPopAlbumToPcAlbum(dto);
  assert.equal(album.albumNote, "Album liner note.");
  assert.deepEqual(album.credits, [
    { role: "Producer", value: "Irving Townsend" },
    { role: "Engineer", value: "Fred Plaut" },
  ]);
  assert.deepEqual(
    album.tracks.map((t) => `${t.discNumber}-${t.trackNumber}-${t.hasLyrics}`),
    ["1-1-true", "1-2-true", "2-1-false"]
  );
  assert.equal(album.copies[0].acquiredAt, "2024-05-12");
  assert.equal(album.copies[0].acquisitionChannel, "Disk Union");
  assert.equal(album.copies[0].barcode, "074646493526");
  assert.equal(album.copies[0].releaseDateText, "1959-08-17");
  assert.equal(album.copies[0].country, "US");
  assert.equal(album.copies[0].releaseNotes, "Six-eye mono pressing");

  // Pending release strips unconfirmed archive fields honestly even when top-level dto.archive carries them.
  const pendingDto = makeLiveAlbumDto({
    archive: {
      tier: "minimal",
      credits: [{ role: "Guess", value: "Top-level leak" }],
      liner_notes: "Should not leak from dto.archive",
      release_status: "pending_confirmation",
    },
  });
  pendingDto.releases[0].release.status = "pending_confirmation";
  pendingDto.releases[0].release.barcode = "待核对";
  pendingDto.releases[0].archive = {
    tier: "minimal",
    credits: [{ role: "Guess", value: "Nope" }],
    liner_notes: "Should not leak",
    release_status: "pending_confirmation",
  };
  const pendingAlbum = adaptApiPopAlbumToPcAlbum(pendingDto);
  assert.equal(pendingAlbum.credits.length, 0);
  assert.equal(pendingAlbum.albumNote, undefined);
  assert.equal(pendingAlbum.releases[0].barcode, undefined);
  assert.equal(pendingAlbum.releases[0].linerNotes, undefined);

  // Visual-12 synthetic albums include tracks, credits, multi-disc & lyrics for offline experience.
  const visual = getPcSyntheticAlbums("visual-12");
  assert.ok(visual.every((a) => a.tracks.length > 0 && a.credits.length > 0));
  const inRainbows = visual.find((a) => a.id === "in-rainbows");
  assert.ok(inRainbows && new Set(inRainbows.tracks.map((t) => t.discNumber)).size === 2);
  assert.ok(visual.some((a) => a.tracks.some((t) => t.hasLyrics)));
});
