// Node 22.6+   node --experimental-strip-types --test test/pcGalleryHistory.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import {
  applyPopStateToken,
  createInitialHistoryState,
  EMPTY_SCOPE_FILTERS,
  formatBackButtonLabel,
  parsePcQuery,
  popHistoryBack,
  pushHistoryEntry,
  serializePcQuery,
} from "../src/components/pc/hooks/galleryHistoryCore.ts";

function makeSnap(overrides = {}) {
  return {
    label: "唱片墙",
    scrollY: 0,
    selectedAlbumId: "kind-of-blue",
    highlightedCopyId: null,
    sort: "added",
    filters: EMPTY_SCOPE_FILTERS,
    preFilterSnapshot: null,
    focusSelector: null,
    ...overrides,
  };
}

test("query param serialization safely roundtrips dotted artist and label names", () => {
  const artistRoute = {
    type: "artist",
    artistId: "art-bb",
    name: "B.B. King",
  };
  const qs = serializePcQuery("record", artistRoute);
  assert.equal(qs.includes("/"), false);
  const parsed = parsePcQuery(qs);
  assert.equal(parsed.hall, "record");
  assert.deepEqual(parsed.route, artistRoute);

  const labelRoute = { type: "label", name: "Warner Bros." };
  const labelParsed = parsePcQuery(serializePcQuery("record", labelRoute));
  assert.deepEqual(labelParsed.route, labelRoute);

  assert.equal(serializePcQuery("record", { type: "wall" }), "");
  assert.deepEqual(parsePcQuery(""), {
    hall: "record",
    route: { type: "wall" },
  });
  assert.equal(serializePcQuery("classical", { type: "wall" }), "?hall=classical");
  assert.equal(parsePcQuery("?hall=classical").hall, "classical");
});

test("history stack records hall field, preserves filter/scroll snapshot, and stays aligned with popstate back/forward", () => {
  let state = createInitialHistoryState("record", { type: "wall" }, "pc-0");

  // Push from filtered wall (y=420, CD + 1990s) -> Miles Davis artist row
  state = pushHistoryEntry(
    state,
    "record",
    { type: "artist", name: "Miles Davis" },
    "pc-1",
    makeSnap({
      label: "唱片墙",
      scrollY: 420,
      sort: "artist",
      filters: { media: ["CD"], decade: "1990s" },
      focusSelector: '.pc-stage-card[data-album-id="kind-of-blue"]',
    })
  );
  assert.equal(state.backStack.length, 1);
  assert.equal(state.backStack[0].hall, "record");
  assert.equal(formatBackButtonLabel(state.backStack[0]), "← 返回唱片墙");

  // Push from Miles Davis -> Classical Hall
  state = pushHistoryEntry(
    state,
    "classical",
    { type: "wall" },
    "pc-2",
    makeSnap({ label: "Miles Davis", scrollY: 180 })
  );
  assert.equal(
    formatBackButtonLabel(state.backStack[state.backStack.length - 1]),
    "← 返回 Miles Davis"
  );

  // Browser Back via popstate to pc-1 (Miles Davis)
  const back1 = applyPopStateToken(
    state,
    "pc-1",
    "record",
    { type: "artist", name: "Miles Davis" },
    makeSnap({ label: "古典馆" })
  );
  assert.equal(back1.state.hall, "record");
  assert.deepEqual(back1.state.route, { type: "artist", name: "Miles Davis" });
  assert.equal(back1.restored.scrollY, 180);

  // Browser Forward via popstate back to pc-2 (Classical Hall)
  const fwd = applyPopStateToken(
    back1.state,
    "pc-2",
    "classical",
    { type: "wall" },
    makeSnap({ label: "Miles Davis", scrollY: 180 })
  );
  assert.equal(fwd.state.hall, "classical");

  // Pop all the way to pc-0 -> restores filtered wall snapshot
  const back0 = popHistoryBack(back1.state, makeSnap({ label: "Miles Davis" }));
  assert.equal(back0.state.hall, "record");
  assert.equal(back0.restored.scrollY, 420);
  assert.equal(back0.restored.sort, "artist");
  assert.deepEqual(back0.restored.filters, {
    media: ["CD"],
    decade: "1990s",
  });
});

test("jumping two entries in either direction preserves each skipped page's own snapshot", () => {
  const wall = { type: "wall" };
  const artist = { type: "artist", name: "Miles Davis" };
  const detail = { type: "detail", albumId: "blue" };
  const wallSnap = makeSnap({ scrollY: 1270, label: "唱片墙" });
  const artistSnap = makeSnap({
    label: "Miles Davis", scrollY: 321, sort: "artist",
    selectedAlbumId: "blue", highlightedCopyId: "cl-1355",
    filters: { media: ["CD"], decade: "1990s" },
    preFilterSnapshot: { sort: "decade", scrollY: 1024 },
    focusSelector: ".pc-entity-card-trigger",
  });
  const detailSnap = makeSnap({ scrollY: 48, label: "详情" });
  const start = createInitialHistoryState("record", wall, "wall");
  const middle = pushHistoryEntry(start, "record", artist, "artist", wallSnap);
  const end = pushHistoryEntry(middle, "record", detail, "detail", artistSnap);

  const back = applyPopStateToken(end, "wall", "record", wall, detailSnap);
  assert.equal(back.restored.scrollY, 1270);
  assert.deepEqual(back.state.forwardStack.at(-1), end.backStack.at(-1));
  const forward = applyPopStateToken(back.state, "detail", "record", detail, wallSnap);
  assert.equal(forward.restored.scrollY, 48);
  assert.deepEqual(forward.state.backStack, end.backStack);
  const returnToArtist = applyPopStateToken(forward.state, "artist", "record", artist, detailSnap);
  assert.deepEqual(returnToArtist.restored, end.backStack.at(-1));
});
