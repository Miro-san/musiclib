// Node 22.6+   node --experimental-strip-types --test test/classicalHall.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import {
  EMPTY_COMPARE_STATE,
  handleCompareToggle,
  isCompactRecordingMode,
  isCompareOptionDisabled,
  resolveClassicalVisual,
  searchClassicalIndex,
  shouldHeaderToggleExpand,
  shouldShowCurationStrip,
  swapCompareRecording,
  toggleCompareSelection,
  toggleExpandedId,
} from "../src/classical/classicalModel.ts";
import {
  buildMockSearchIndex,
  getMockComposerWorks,
  getMockComposers,
  getMockWorkDetail,
} from "../src/classical/mockData.ts";
import { registerClassicalCmdkSections } from "../src/classical/classicalCmdk.ts";
import {
  createDefaultRecordCmdkRegistry,
  resolveCmdkSections,
} from "../src/components/pc/cmdk/sectionRegistry.ts";
import {
  parsePcQuery,
  serializePcQuery,
} from "../src/components/pc/hooks/galleryHistoryCore.ts";

test("P1 and P2 strictly omit release_count and item_count and use explicit null/[]", () => {
  const p1 = getMockComposers("full", 2);
  const p1Json = JSON.stringify(p1);
  assert.equal(p1Json.includes('"release_count"'), false);
  assert.equal(p1Json.includes('"item_count"'), false);
  assert.ok(Array.isArray(p1.curation_works));
  assert.ok(Array.isArray(p1.composers));

  const bach = getMockComposerWorks("art-bach", 2);
  assert.ok(bach);
  const p2Json = JSON.stringify(bach);
  assert.equal(p2Json.includes('"release_count"'), false);
  assert.equal(p2Json.includes('"item_count"'), false);

  // Composers without mock works return empty works array cleanly (no wrong jumps)
  for (const id of ["art-mozart", "art-mahler"]) {
    const empty = getMockComposerWorks(id, 2);
    assert.ok(empty);
    assert.equal(empty.composer.artist_id, id);
    assert.deepEqual(empty.works, []);
  }
});

test("curation strip hides automatically when curation_works.length < 2", () => {
  const full = getMockComposers("full", 2);
  assert.ok(full.curation_works.length >= 2);
  assert.equal(shouldShowCurationStrip(full), true);

  const sparse = getMockComposers("sparse", 2);
  assert.equal(sparse.curation_works.length, 1);
  assert.equal(shouldShowCurationStrip(sparse), false);
});

test("adaptive density switches at 5 recordings (2 expanded, 5/20 compact)", () => {
  const gb2 = getMockWorkDetail("w-bwv988", 2);
  const gb5 = getMockWorkDetail("w-bwv988", 5);
  const gb20 = getMockWorkDetail("w-bwv988", 20);
  const sym9 = getMockWorkDetail("w-op125", 2);

  assert.equal(gb2.recordings.length, 2);
  assert.equal(isCompactRecordingMode(gb2.recordings), false);

  assert.equal(sym9.recordings.length, 3);
  assert.equal(isCompactRecordingMode(sym9.recordings), false);

  assert.equal(gb5.recordings.length, 5);
  assert.equal(isCompactRecordingMode(gb5.recordings), true);

  assert.equal(gb20.recordings.length, 20);
  assert.equal(isCompactRecordingMode(gb20.recordings), true);

  // Redline: zero SVG fake covers anywhere in mockData
  for (const detail of [gb2, gb5, gb20, sym9]) {
    for (const rec of detail.recordings) {
      for (const rel of rec.releases) {
        if (rel.cover_url !== null) {
          assert.equal(rel.cover_url.startsWith("data:image/svg"), false);
          assert.ok(rel.cover_url.startsWith("/covers/"));
        }
      }
    }
  }
});

test("summary row collapse guard: only header toggles, release area never collapses", () => {
  assert.equal(shouldHeaderToggleExpand(true, true, "off"), true);
  assert.equal(shouldHeaderToggleExpand(false, true, "off"), false);
  assert.equal(shouldHeaderToggleExpand(true, false, "off"), false);
  assert.equal(shouldHeaderToggleExpand(true, true, "picking"), false);

  const opened = toggleExpandedId(new Set(), "rec-gould-1955");
  assert.equal(opened.has("rec-gould-1955"), true);
  const closed = toggleExpandedId(opened, "rec-gould-1955");
  assert.equal(closed.has("rec-gould-1955"), false);
});

test("compare mode state machine: picking max 2 and mutual option exclusion", () => {
  const gb2 = getMockWorkDetail("w-bwv988", 2).recordings;
  const immediate = handleCompareToggle(EMPTY_COMPARE_STATE, gb2);
  assert.equal(immediate.step, "active");
  assert.deepEqual(immediate.ids, ["rec-gould-1955", "rec-gould-1981"]);

  const gb5 = getMockWorkDetail("w-bwv988", 5).recordings;
  let state = handleCompareToggle(EMPTY_COMPARE_STATE, gb5);
  assert.equal(state.step, "picking");
  assert.deepEqual(state.ids, []);

  state = toggleCompareSelection(state, gb5[0].recording_id);
  assert.equal(state.step, "picking");
  assert.equal(state.ids.length, 1);

  // Deselect toggles off
  state = toggleCompareSelection(state, gb5[0].recording_id);
  assert.equal(state.ids.length, 0);

  // Picking two distinct recordings transitions to active
  state = toggleCompareSelection(state, gb5[0].recording_id);
  state = toggleCompareSelection(state, gb5[2].recording_id);
  assert.equal(state.step, "active");

  // Mutually disabled options
  assert.equal(isCompareOptionDisabled(state, 0, gb5[2].recording_id), true);
  assert.equal(isCompareOptionDisabled(state, 0, gb5[0].recording_id), false);
  assert.equal(isCompareOptionDisabled(state, 1, gb5[0].recording_id), true);
  assert.equal(isCompareOptionDisabled(state, 1, gb5[2].recording_id), false);

  // Swapping to the other slot's ID is rejected
  const rejected = swapCompareRecording(state, 0, gb5[2].recording_id);
  assert.deepEqual(rejected.ids, state.ids);

  // Swapping to a 3rd recording succeeds
  const swapped = swapCompareRecording(state, 0, gb5[3].recording_id);
  assert.deepEqual(swapped.ids, [gb5[3].recording_id, gb5[2].recording_id]);
});

test("alias search matches required keywords without leaking aliases into displayed text", () => {
  const index = buildMockSearchIndex("full", 5);
  const registry = createDefaultRecordCmdkRegistry();
  registerClassicalCmdkSections(registry);

  const calls = [];
  const ctx = {
    albums: [],
    classical: {
      searchIndex: index,
      onOpenWork: (workId, opts) => calls.push({ type: "work", workId, opts }),
      onOpenComposer: (artistId) => calls.push({ type: "composer", artistId }),
    },
    onOpenAlbum: () => {},
    onOpenCopy: () => {},
    onOpenArtist: () => {},
  };

  for (const [alias, expectedWorkId, isPureAlias] of [
    ["贝九", "w-op125", true],
    ["Beethoven 9", "w-op125", true],
    ["Goldberg", "w-bwv988", true],
    ["BWV 988", "w-bwv988", false], // real catalogue_system + catalogue_number
  ]) {
    const sections = resolveCmdkSections(registry, "classical", alias, ctx);
    const workSec = sections.find((s) => s.id === "classical-works");
    assert.ok(workSec, `expected classical-works hit for "${alias}"`);
    assert.ok(workSec.visibleItems.some((i) => i.id === `ch-work-${expectedWorkId}`));

    // Pure aliases must NOT appear verbatim inside displayed result text
    if (isPureAlias) {
      for (const item of workSec.visibleItems) {
        const displayed = `${item.title} ${item.subtitle ?? ""}`;
        assert.equal(
          displayed.includes(alias),
          false,
          `alias "${alias}" leaked into displayed text: ${displayed}`
        );
      }
    }
  }

  // Catalog hit "ML 5060" jumps to P3 and highlights rel-ml5060
  const relSections = resolveCmdkSections(registry, "classical", "ML 5060", ctx);
  assert.equal(relSections[0].id, "classical-releases");
  relSections[0].visibleItems[0].onSelect();
  assert.deepEqual(calls[0], {
    type: "work",
    workId: "w-bwv988",
    opts: {
      expandRecordingId: "rec-gould-1955",
      highlightReleaseId: "rel-ml5060",
    },
  });

  // Search "合唱" matches Beethoven 9
  const chorus = searchClassicalIndex(index, "合唱");
  assert.ok(chorus.works.some((w) => w.work_id === "w-op125"));

  // Performer alias "古尔德" hits Glenn Gould without showing alias text
  const perfSections = resolveCmdkSections(registry, "classical", "古尔德", ctx);
  const perfSec = perfSections.find((s) => s.id === "classical-performers");
  assert.ok(perfSec);
  assert.equal(perfSec.visibleItems[0].title, "Glenn Gould");
  assert.equal(
    `${perfSec.visibleItems[0].title} ${perfSec.visibleItems[0].subtitle ?? ""}`.includes("古尔德"),
    false
  );
});

test("Visual A resolution, history roundtrip, and CSS redlines", () => {
  assert.equal(resolveClassicalVisual("auto", false), "A-day");
  assert.equal(resolveClassicalVisual("auto", true), "A-night");
  assert.equal(resolveClassicalVisual("A-day", true), "A-day");
  assert.equal(resolveClassicalVisual("A-night", false), "A-night");

  assert.equal(
    serializePcQuery("classical", { type: "classical-composer", artistId: "art-bach" }),
    "?hall=classical&view=composer&artist=art-bach"
  );
  assert.deepEqual(
    parsePcQuery("?hall=classical&view=composer&artist=art-bach"),
    { hall: "classical", route: { type: "classical-composer", artistId: "art-bach" } }
  );
  assert.equal(
    serializePcQuery("classical", { type: "classical-work", workId: "w-bwv988" }),
    "?hall=classical&view=work&work=w-bwv988"
  );
  assert.deepEqual(
    parsePcQuery("?hall=classical&view=work&work=w-bwv988"),
    { hall: "classical", route: { type: "classical-work", workId: "w-bwv988" } }
  );

  const css = readFileSync(
    new URL("../src/styles/classical-hall.css", import.meta.url),
    "utf8"
  ).replace(/\/\*[\s\S]*?\*\//g, "");
  assert.equal(/transition\s*:\s*all\b/i.test(css), false, "forbidden transition: all");
  assert.equal(/data-classical-visual="B"/i.test(css), false, "Visual B is forbidden");
  assert.equal(/data:image\/svg/i.test(css), false, "SVG fake cover is forbidden");
});
