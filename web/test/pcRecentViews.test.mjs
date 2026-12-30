import assert from "node:assert/strict";
import test from "node:test";
import { loadPcRecordAlbums } from "../src/components/pc/adapter/pcRecordAdapter.ts";
import { recentAlbumIds, rememberPcView } from "../src/components/pc/adapter/pcRecentViews.ts";

test("live PC recents show only visited albums and survive a tab refresh without changing Pop history", async () => {
  const tab = new Map();
  const session = {
    getItem: (key) => tab.get(key) ?? null,
    setItem: (key, value) => tab.set(key, value),
  };
  const albums = Array.from({ length: 7 }, (_, i) => ({
    id: "release:" + i, title: "Album " + i, releases: [],
  }));
  const reload = () => loadPcRecordAlbums({
    dataSource: "live", syntheticTier: "visual-12", storage: null, session,
    fetchPopAlbumsImpl: async () => ({ albums, total: albums.length }),
  });
  assert.deepEqual(recentAlbumIds(await reload()), []);
  rememberPcView("release:6", session);
  const first = await reload();
  assert.deepEqual(recentAlbumIds(first), ["release:6"]);
  assert.equal(first.find((a) => a.factLabel)?.id, "release:6");
  assert.equal(tab.has("musiclib.pop.v3.lastViewed"), false);

  for (const [n, i] of [5, 4, 3, 2, 1, 2].entries()) {
    rememberPcView("release:" + i, session, new Date(1000 + n).toISOString());
  }
  assert.deepEqual(recentAlbumIds(await reload()), [2, 1, 3, 4, 5].map((n) => "release:" + n));
  albums[0].last_viewed_at = "2026-12-29T20:00:00Z";
  assert.equal(recentAlbumIds(await reload())[0], "release:0");
  assert.doesNotThrow(() => rememberPcView("release:3", { getItem() { throw Error("blocked"); } }));
});
