// Node 22.6+     node --experimental-strip-types --test test/collection.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { collectionApi } from "../src/api/collectionApi.ts";

for (const mode of ["standard", "stress"]) {
  test(`Gould recordings remain distinct and mutually discoverable (${mode})`, async () => {
    const early = await collectionApi.getCopy("c-cl-gould-55", mode);
    const late = await collectionApi.getCopy("c-cl-gould-81", mode);
    assert.equal(early.work.classical.recordingYear, 1955);
    assert.equal(late.work.classical.recordingYear, 1981);
    assert.deepEqual(early.siblingCopies, []);
    assert.deepEqual(early.otherReleases.map((r) => r.release.id), [late.release.id]);
    assert.deepEqual(late.otherReleases.map((r) => r.release.id), [early.release.id]);
    assert.notEqual(early.work.tracks[0].duration, late.work.tracks[0].duration);
  });
}

test("both LP copies remain accessible from the 2LP edition", async () => {
  const reissue = await collectionApi.getCopy("c-jz-kob-mofi");
  const first = await collectionApi.getCopy("c-jz-kob-1");
  assert.deepEqual(reissue.otherReleases.flatMap((r) => r.ownedCopies.map((c) => c.inventoryNo)), ["ML-0004", "ML-0005"]);
  assert.deepEqual(first.siblingCopies.map((c) => c.inventoryNo), ["ML-0005"]);
  assert.equal((await collectionApi.listCopies()).length, 8);
});
