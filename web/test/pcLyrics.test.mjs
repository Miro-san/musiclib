// Node 22.6+   node --experimental-strip-types --test test/pcLyrics.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import {
  formatLyricSourceLabel,
  resolvePcTrackLyrics,
  stripPcLrcTimestamps,
} from "../src/components/pc/adapter/pcLyrics.ts";

test("stripPcLrcTimestamps removes metadata headers, line timestamps, and enhanced word-level timestamps", () => {
  const raw = [
    "[ti:Sample Song]",
    "[ar:Test Artist]",
    "[al:Test Album]",
    "[00:01.00]<00:01.00>Hello <00:01.50>world <00:02.125>today",
    "[00:05.250]Second line here",
    "",
    "",
    "[00:10.00]<00:10.00>After blank",
  ].join("\n");

  const stripped = stripPcLrcTimestamps(raw);
  assert.equal(
    stripped,
    "Hello world today\nSecond line here\n\nAfter blank"
  );
  assert.equal(stripped.includes("[00:"), false);
  assert.equal(stripped.includes("<00:"), false);
});

test("formatLyricSourceLabel translates backend source enums cleanly", () => {
  assert.equal(formatLyricSourceLabel("manual"), "手工录入");
  assert.equal(formatLyricSourceLabel("local_file"), "本地歌词文件");
  assert.equal(formatLyricSourceLabel("embedded_tag"), "音频内嵌标签");
  assert.equal(formatLyricSourceLabel("lrclib"), "LRCLIB");
  assert.equal(formatLyricSourceLabel("custom"), "custom");
  assert.equal(formatLyricSourceLabel(undefined), "");
});

test("resolvePcTrackLyrics caches live hits and misses and serves synthetic sample lyrics", async () => {
  const cache = new Map();
  let calls = 0;
  const fetchImpl = async (releaseId, disc, track) => {
    calls += 1;
    if (track === 1) {
      return {
        id: "lyr-1",
        release_id: releaseId,
        disc_number: disc,
        track_number: track,
        synced_lrc: "[00:01.00]<00:01.00>Line <00:01.50>one",
        source: "lrclib",
        updated_at: "2026-12-30T00:00:00Z",
      };
    }
    return null;
  };

  const first = await resolvePcTrackLyrics({
    dataSource: "live",
    releaseId: "rel-a",
    discNumber: 1,
    trackNumber: 1,
    fetchImpl,
    cache,
  });
  assert.deepEqual(first, {
    text: "Line one",
    rawSource: "lrclib",
    sourceLabel: "LRCLIB",
  });
  assert.equal(calls, 1);

  const cached = await resolvePcTrackLyrics({
    dataSource: "live",
    releaseId: "rel-a",
    discNumber: 1,
    trackNumber: 1,
    fetchImpl,
    cache,
  });
  assert.deepEqual(cached, first);
  assert.equal(calls, 1);

  const miss = await resolvePcTrackLyrics({
    dataSource: "live",
    releaseId: "rel-a",
    discNumber: 1,
    trackNumber: 2,
    fetchImpl,
    cache,
  });
  assert.equal(miss, null);
  assert.equal(calls, 2);

  const cachedMiss = await resolvePcTrackLyrics({
    dataSource: "live",
    releaseId: "rel-a",
    discNumber: 1,
    trackNumber: 2,
    fetchImpl,
    cache,
  });
  assert.equal(cachedMiss, null);
  assert.equal(calls, 2);

  const synth = await resolvePcTrackLyrics({
    dataSource: "synthetic",
    releaseId: "rel-for-you",
    discNumber: 1,
    trackNumber: 1,
    cache,
  });
  assert.ok(synth && synth.text.includes("海风掠过午后的公路"));
  assert.equal(synth.text.includes("<00:"), false);
  assert.equal(synth.sourceLabel, "本地歌词文件");
});
