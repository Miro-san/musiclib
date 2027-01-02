import assert from "node:assert/strict";
import test from "node:test";
import {
  appendCoverThumbWidth,
  toCoverThumbUrl,
} from "../src/lib/coverThumb.ts";
import {
  buildUnifiedFtsSections,
  createPcCmdkSearchController,
  resolvePcSearchHitAction,
} from "../src/components/pc/cmdk/pcCmdkSearch.ts";
import { getPcSyntheticAlbums } from "../src/components/pc/adapter/pcSyntheticData.ts";

function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

test("coverThumb appends ?w=300 only to backend gallery cover and artist hero routes", () => {
  assert.equal(
    toCoverThumbUrl("/api/v1/gallery/covers/cov-1", 300),
    "/api/v1/gallery/covers/cov-1?w=300"
  );
  assert.equal(
    toCoverThumbUrl("/api/v1/gallery/artists/art-1/hero", 600),
    "/api/v1/gallery/artists/art-1/hero?w=600"
  );
  assert.equal(
    toCoverThumbUrl("/api/v1/gallery/covers/cov-1?w=600", 300),
    "/api/v1/gallery/covers/cov-1?w=600"
  );
  assert.equal(
    toCoverThumbUrl("/api/v1/gallery/covers/cov-1?foo=bar", 300),
    "/api/v1/gallery/covers/cov-1?foo=bar&w=300"
  );
  assert.equal(appendCoverThumbWidth("/covers/kob.jpg", 300), "/covers/kob.jpg");
  assert.equal(appendCoverThumbWidth("data:image/png;base64,abc", 300), "data:image/png;base64,abc");
  assert.equal(appendCoverThumbWidth("https://example.com/a.jpg", 300), "https://example.com/a.jpg");
  assert.equal(toCoverThumbUrl(null, 300), null);
  assert.equal(toCoverThumbUrl("", 300), null);
  assert.equal(appendCoverThumbWidth(undefined, 300), undefined);
});

test("createPcCmdkSearchController debounces queries, aborts stale requests, and ignores out-of-order responses", async () => {
  const states = [];
  const calls = [];
  const resolvers = [];

  const mockFetch = (url, init) => {
    const entry = { url, signal: init?.signal, aborted: false };
    calls.push(entry);
    init?.signal?.addEventListener("abort", () => {
      entry.aborted = true;
    });
    return new Promise((resolve) => {
      resolvers.push({ entry, resolve });
    });
  };

  const ctrl = createPcCmdkSearchController({
    fetchFn: mockFetch,
    debounceMs: 25,
    limit: 8,
    onStateChange: (s) => states.push(s),
  });

  // Rapid typing should coalesce into one request.
  ctrl.schedule("d");
  ctrl.schedule("dv");
  ctrl.schedule("Dvorak");
  await delay(45);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, "/api/v1/search?q=Dvorak&limit=8");

  // Starting a newer search aborts the previous in-flight request.
  ctrl.schedule("BWV 988");
  await delay(45);
  assert.equal(calls.length, 2);
  assert.equal(calls[0].aborted, true);
  assert.equal(calls[1].aborted, false);

  // Resolve newer request first, then stale request -> stale must be ignored.
  resolvers[1].resolve({
    ok: true,
    json: async () => ({
      query: "BWV 988",
      mode: "fts5_trigram",
      limit: 8,
      works: [{ id: "w-1", group: "works", repertoire: "classical", title: "Goldberg", matched_field: "catalog", cover_url: null, nav: { view: "classical", work_id: "w-1" } }],
      albums: [],
      people: [],
      catalogs: [],
    }),
  });
  await delay(10);
  resolvers[0].resolve({
    ok: true,
    json: async () => ({
      query: "Dvorak",
      mode: "fts5_trigram",
      limit: 8,
      works: [],
      albums: [],
      people: [],
      catalogs: [],
    }),
  });
  await delay(10);

  const last = states[states.length - 1];
  assert.equal(last.status, "ok");
  assert.equal(last.query, "BWV 988");
  assert.equal(last.response.works[0].id, "w-1");
});

test("createPcCmdkSearchController falls back gracefully on HTTP or network error", async () => {
  const states = [];
  const ctrl = createPcCmdkSearchController({
    fetchFn: async () => ({ ok: false, status: 503 }),
    debounceMs: 10,
    onStateChange: (s) => states.push(s),
  });
  ctrl.schedule("Bach");
  await delay(30);
  assert.equal(states[states.length - 1].status, "fallback");

  const netStates = [];
  const netCtrl = createPcCmdkSearchController({
    fetchFn: async () => {
      throw new Error("offline");
    },
    debounceMs: 10,
    onStateChange: (s) => netStates.push(s),
  });
  netCtrl.schedule("Miles");
  await delay(30);
  assert.equal(netStates[netStates.length - 1].status, "fallback");
});

test("buildUnifiedFtsSections groups hits and wires cross-hall navigation accurately", () => {
  const albums = getPcSyntheticAlbums("visual-12");
  const popAlbum = albums[0];
  const popReleaseId = popAlbum.copies[0].releaseId;
  const popCopyId = popAlbum.copies[0].copyId;
  const events = [];

  const ctx = {
    albums,
    onOpenAlbum: (a) => events.push({ kind: "album", id: a.id }),
    onOpenCopy: (a, copyId) => events.push({ kind: "copy", id: a.id, copyId }),
    onOpenArtist: (name, id) => events.push({ kind: "artist", name, id }),
    onOpenClassicalWork: (workId, opts) => events.push({ kind: "cl-work", workId, opts }),
    onOpenClassicalComposer: (artistId) => events.push({ kind: "cl-composer", artistId }),
  };

  const resp = {
    query: "test",
    mode: "fts5_trigram",
    limit: 8,
    works: [
      {
        id: "w-bwv988",
        group: "works",
        repertoire: "classical",
        title: "哥德堡变奏曲",
        subtitle: "巴赫 · BWV 988",
        matched_field: "primary",
        cover_url: "/api/v1/gallery/covers/cov-bwv",
        nav: { view: "classical", work_id: "w-bwv988", artist_id: "art-bach" },
      },
    ],
    albums: [
      {
        id: popReleaseId,
        group: "albums",
        repertoire: "pop",
        title: popAlbum.title,
        subtitle: popAlbum.artist,
        matched_field: "primary",
        cover_url: "/api/v1/gallery/covers/cov-pop",
        nav: { view: "pop", release_id: popReleaseId },
      },
    ],
    people: [
      {
        id: "art-bach",
        group: "people",
        repertoire: "classical",
        title: "巴赫",
        subtitle: "composer",
        matched_field: "primary",
        cover_url: "/api/v1/gallery/artists/art-bach/hero",
        nav: { view: "classical", artist_id: "art-bach" },
      },
      {
        id: "art-gould",
        group: "people",
        repertoire: "classical",
        title: "Glenn Gould",
        subtitle: "soloist",
        matched_field: "primary",
        cover_url: null,
        nav: { view: "classical", artist_id: "art-gould", work_id: "w-bwv988", recording_id: "rec-1955" },
      },
      {
        id: "art-miles",
        group: "people",
        repertoire: "pop",
        title: popAlbum.artist,
        subtitle: "artist",
        matched_field: "primary",
        cover_url: null,
        nav: { view: "pop", artist_id: "art-miles" },
      },
    ],
    catalogs: [
      {
        id: popReleaseId,
        group: "catalogs",
        repertoire: "pop",
        title: "Columbia CL 1355",
        subtitle: popAlbum.title,
        matched_field: "catalog",
        cover_url: null,
        nav: { view: "pop", release_id: popReleaseId },
      },
      {
        id: "rel-ml5060",
        group: "catalogs",
        repertoire: "classical",
        title: "Columbia ML 5060",
        subtitle: "Goldberg",
        matched_field: "catalog",
        cover_url: null,
        nav: { view: "classical", work_id: "w-bwv988", recording_id: "rec-1955", release_id: "rel-ml5060" },
      },
    ],
  };

  const sections = buildUnifiedFtsSections(resp, ctx);
  assert.deepEqual(sections.map((s) => s.id), [
    "fts-works",
    "fts-albums",
    "fts-people",
    "fts-catalogs",
  ]);
  assert.equal(sections[0].visibleItems[0].coverUrl, "/api/v1/gallery/covers/cov-bwv?w=300");
  assert.equal(sections[2].visibleItems[0].coverUrl, "/api/v1/gallery/artists/art-bach/hero?w=300");

  for (const sec of sections) {
    for (const item of sec.visibleItems) {
      item.onSelect();
    }
  }

  assert.deepEqual(events, [
    { kind: "cl-work", workId: "w-bwv988", opts: undefined },
    { kind: "album", id: popAlbum.id },
    { kind: "cl-composer", artistId: "art-bach" },
    { kind: "cl-work", workId: "w-bwv988", opts: { expandRecordingId: "rec-1955" } },
    { kind: "artist", name: popAlbum.artist, id: "art-miles" },
    { kind: "copy", id: popAlbum.id, copyId: popCopyId },
    {
      kind: "cl-work",
      workId: "w-bwv988",
      opts: { expandRecordingId: "rec-1955", highlightReleaseId: "rel-ml5060" },
    },
  ]);

  // Unknown pop release without matching local album cleanly returns null.
  assert.equal(
    resolvePcSearchHitAction(
      {
        id: "missing-rel",
        group: "albums",
        repertoire: "pop",
        title: "Missing",
        matched_field: "primary",
        cover_url: null,
        nav: { view: "pop", release_id: "missing-rel" },
      },
      ctx
    ),
    null
  );
});
