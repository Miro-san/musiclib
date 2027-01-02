// Node 22.6+     node --experimental-strip-types --test test/collection.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import {
  collectionApi,
  createCollectionApi,
  mapApiCopyDetail,
  mapApiCopyToView,
} from "../src/api/collectionApi.ts";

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

function makeLiveSummary(overrides = {}) {
  return {
    item: {
      id: "11111111-2222-4333-8444-555555555555",
      release_id: "rel-1",
      kind: "physical",
      status: "active",
      shelf_location: "Jazz Rack A",
      condition: "VG+",
      version: 1,
      created_at: "2026-12-28T00:00:00Z",
      updated_at: "2026-12-28T00:00:00Z",
      ...overrides.item,
    },
    release: {
      id: "rel-1",
      title: "Goldberg Variations, BWV 988",
      label: "",
      catalog_number: "",
      barcode: "",
      release_year: null,
      year_precision: "unknown",
      release_date_text: "",
      country: "",
      format: "",
      status: "pending_confirmation",
      notes: "",
      artist_display: "Glenn Gould",
      artists: [
        {
          artist_id: "art-1",
          position: 1,
          role: "main",
          credited_name: "Glenn Gould",
        },
      ],
      version: 1,
      created_at: "2026-12-28T00:00:00Z",
      updated_at: "2026-12-28T00:00:00Z",
      ...overrides.release,
    },
    duplicate_count: overrides.duplicate_count ?? 1,
    duplicate_index: overrides.duplicate_index ?? 1,
    asset_status: {
      digitization_status: "not_recorded",
      backup_status: "no_files",
      consistency_verified: false,
      storage_independence: "unknown",
      last_verified_at: null,
      playable: false,
      copy_count: 0,
      file_set_count: 0,
      distinct_locations: 0,
      verified_locations: 0,
      file_sets: [],
      ...overrides.asset_status,
    },
  };
}

test("mapApiCopyToView obeys R8 honest mapping and never fabricates missing ledger fields", () => {
  const view = mapApiCopyToView(makeLiveSummary());
  assert.equal(view.copy.inventoryNo, "11111111");
  assert.equal(view.copy.inventoryNo.startsWith("ML-"), false);
  assert.equal(view.release.coverUrl, undefined);
  assert.equal(view.release.releaseYear, undefined);
  assert.equal(view.release.editionCue, undefined);
  assert.equal(view.work.repertoire, "popular");
  assert.equal(view.work.classical, undefined);
  assert.equal(view.work.tracks, undefined);
  assert.equal(view.work.year, undefined);
  assert.equal(view.copy.inscription, undefined);
  assert.deepEqual(view.copy.location, { shelf: "Jazz Rack A" });
  assert.equal(view.copy.condition, undefined);
  assert.equal(view.copy.conditionText, "VG+");
  assert.deepEqual(view.copy.assetStatus, {
    digitizationStatus: "not_recorded",
    backupStatus: "no_files",
    consistencyVerified: false,
    storageIndependence: "unknown",
    lastVerifiedAt: null,
    playable: false,
    copyCount: 0,
    fileSetCount: 0,
    distinctLocations: 0,
    verifiedLocations: 0,
    fileSets: [],
  });
});

test("mapApiCopyDetail preserves verified B2 fields verbatim and leaves traces empty", () => {
  const summary = makeLiveSummary({
    item: {
      id: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
      kind: "digital",
      shelf_location: "should-be-ignored-for-digital",
    },
    release: {
      status: "confirmed",
      format: "Digital",
      label: "Columbia",
      catalog_number: "CL-1355-HR",
      release_year: 2015,
      country: "US",
    },
    asset_status: {
      digitization_status: "archived",
      backup_status: "verified_backed_up",
      consistency_verified: true,
      storage_independence: "distinct_device_unconfirmed",
      last_verified_at: "2026-12-15T08:00:00Z",
      playable: true,
      copy_count: 1,
      file_set_count: 2,
      distinct_locations: 2,
      verified_locations: 2,
      file_sets: [
        {
          file_set_id: "fs-1",
          digital_copy_id: "dc-1",
          root_id: "nas-primary",
          location_name: "NAS Primary",
          location_kind: "primary_library",
          role: "primary",
          rel_dir: "Miles/KoB",
          verify_status: "verified",
          last_verified_at: "2026-12-20T10:00:00Z",
          audio_files: 5,
          total_files: 6,
          total_bytes: 123456,
        },
      ],
    },
  });
  const detail = mapApiCopyDetail({
    item: summary.item,
    release: summary.release,
    duplicate_count: 1,
    duplicate_index: 1,
    sibling_copies: [],
    related_releases: [],
    asset_status: summary.asset_status,
  });
  assert.equal(detail.copy.location, undefined);
  assert.deepEqual(detail.traces, []);
  assert.equal(detail.copy.assetStatus.digitizationStatus, "archived");
  assert.equal(detail.copy.assetStatus.backupStatus, "verified_backed_up");
  assert.equal(detail.copy.assetStatus.consistencyVerified, true);
  assert.equal(detail.copy.assetStatus.storageIndependence, "distinct_device_unconfirmed");
  assert.equal(detail.copy.assetStatus.lastVerifiedAt, "2026-12-15T08:00:00Z");
  assert.equal(detail.copy.assetStatus.playable, true);
  assert.equal(detail.copy.assetStatus.fileSets.length, 1);
});

test("createCollectionApi live mode probes meta, disables synthetic flag and stress overrides, and handles 404", async () => {
  const singleCopy = makeLiveSummary({
    item: { id: "c-cl-gould-55" },
    asset_status: {
      digitization_status: "digitized",
      backup_status: "single_copy_only",
      consistency_verified: false,
      storage_independence: "unknown",
      last_verified_at: null,
      playable: true,
    },
  });
  const mockFetch = async (url) => {
    const jsonResp = (body, status = 200) => ({
      ok: status >= 200 && status < 300,
      status,
      json: async () => body,
    });
    if (url === "/api/v1/meta") {
      return jsonResp({ mode: "live", readonly: true, intake_enabled: true, app: "MusicLib", version: "dev", schema_version: 4 });
    }
    if (url === "/api/v1/copies") {
      return jsonResp({ copies: [singleCopy], total: 1 });
    }
    if (url === "/api/v1/stats") {
      return jsonResp({
        total_items: 1,
        physical_items: 1,
        digital_items: 0,
        total_distinct_releases: 1,
        confirmed_releases: 0,
        pending_confirmation_releases: 1,
      });
    }
    if (url === "/api/v1/copies/revoked-id") {
      return jsonResp({ error: { code: "NOT_FOUND", message: "copy not found" } }, 404);
    }
    return jsonResp({}, 404);
  };

  const api = createCollectionApi({ fetchImpl: mockFetch, initialSource: "synthetic" });
  const meta = await api.probeBackend();
  assert.equal(meta.mode, "live");
  assert.equal(meta.schema_version, 4);
  assert.equal(meta.intake_enabled, true);

  api.setDataSource("live");
  const copies = await api.listCopies("stress");
  assert.equal(copies.length, 1);
  // Stress override must NOT mutate live records even when id collides.
  assert.equal(copies[0].work.classical, undefined);
  assert.equal(copies[0].copy.assetStatus.backupStatus, "single_copy_only");

  const desk = await api.getDeskSnapshot("stress");
  assert.equal(desk.isSynthetic, false);
  assert.equal(desk.totalCopies, 1);
  assert.equal(desk.physicalCount, 1);
  assert.equal(desk.digitalCount, 0);
  assert.equal(desk.pendingReleasesCount, 1);
  assert.deepEqual(desk.recentTraces, []);

  assert.equal(await api.getCopy("revoked-id"), null);
});
