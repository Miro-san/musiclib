import type { ApiPopAlbum, DataSourceMode } from "../../../types/collection.ts";
import {
  getArtistInitial,
  normalizePopFormat,
  parseDominantRgb,
} from "../../../lib/popGalleryAdapter.ts";
import { loadPopPersistence, type StorageLike } from "../../../lib/popStorage.ts";
import { fetchPopAlbums } from "../../../api/popGalleryApi.ts";
import type {
  PcMediaFormat,
  PcRecordAlbum,
  PcRecordCopy,
  PcSyntheticTier,
} from "../types.ts";
import { getPcSyntheticAlbums, yearToDecade } from "./pcSyntheticData.ts";

const PENDING_PLACEHOLDERS = new Set(["待核对", "待确认", "unknown", "tbd"]);

const PLACEHOLDER_TONES = [
  "cobalt",
  "ochre",
  "terracotta",
  "plum",
  "rose",
  "sage",
  "slate",
  "indigo",
] as const;

const JAPANESE_ROMAJI_MAP: Record<string, string> = {
  坂本龍一: "sakamoto ryuichi",
  坂本龙一: "sakamoto ryuichi",
  山下達郎: "yamashita tatsuro",
  山下达郎: "yamashita tatsuro",
  宇多田光: "utada hikaru",
  椎名林檎: "shiina ringo",
  細野晴臣: "hosono haruomi",
  细野晴臣: "hosono haruomi",
  久石譲: "hisaishi joe",
  久石让: "hisaishi joe",
  大貫妙子: "ohnuki taeko",
  大贯妙子: "ohnuki taeko",
  竹内まりや: "takeuchi mariya",
};

function cleanString(value: string | undefined | null): string | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

function cleanReleaseField(
  value: string | undefined | null,
  status: "confirmed" | "pending_confirmation"
): string | undefined {
  const cleaned = cleanString(value);
  if (!cleaned) return undefined;
  if (
    status === "pending_confirmation" &&
    PENDING_PLACEHOLDERS.has(cleaned.toLowerCase())
  ) {
    return undefined;
  }
  return cleaned;
}

export function normalizeLookupKey(str: string): string {
  return String(str || "")
    .toLowerCase()
    .replace(/[\s\-_./·•,()（）[\]'"“”‘’]/g, "");
}

function hashTone(seed: string): string {
  let h = 0;
  for (let i = 0; i < seed.length; i++) {
    h = (h * 31 + seed.charCodeAt(i)) | 0;
  }
  return PLACEHOLDER_TONES[Math.abs(h) % PLACEHOLDER_TONES.length];
}

export function getArtistGroupAndSortKey(artist: string): {
  artistGroup: string;
  artistSortKey: string;
  initials: string;
} {
  const trimmed = artist.trim();
  const romaji = JAPANESE_ROMAJI_MAP[trimmed];
  if (romaji) {
    const first = romaji.charAt(0).toUpperCase();
    return {
      artistGroup: first >= "A" && first <= "Z" ? first : "#",
      artistSortKey: romaji,
      initials: romaji
        .split(/\s+/)
        .map((w) => w.charAt(0))
        .join(""),
    };
  }

  const group = getArtistInitial(trimmed);
  const sortKey = trimmed.toLowerCase();
  const asciiWords = sortKey.match(/[a-z0-9]+/g);
  const initials = asciiWords
    ? asciiWords.map((w) => w.charAt(0)).join("")
    : group === "#"
      ? ""
      : group.toLowerCase();

  return {
    artistGroup: group,
    artistSortKey: sortKey,
    initials,
  };
}

function buildEditionText(params: {
  year?: number;
  format?: string;
  country?: string;
  notes?: string;
}): string {
  const parts = [
    params.year ? String(params.year) : "",
    params.country || "",
    params.format || "",
  ].filter(Boolean);
  if (parts.length > 0) return parts.join(" ");
  return cleanString(params.notes) || "发行版本";
}

function deriveScanFactText(params: {
  playable: boolean;
  backupStatus: string;
  distinctLocations: number;
  verifiedLocations: number;
}): string | undefined {
  if (!params.playable) return undefined;
  if (
    params.backupStatus === "verified_backed_up" ||
    params.verifiedLocations >= 2
  ) {
    return "可播放 · 已校验备份";
  }
  if (params.distinctLocations >= 2) {
    return "可播放 · 多地存放";
  }
  return "可播放 · 单份";
}

function deriveAttachedRipLabel(params: {
  kind: "physical" | "digital";
  digitizationStatus: string;
  fileSetsCount: number;
}): string | undefined {
  if (params.kind !== "physical") return undefined;
  if (
    params.digitizationStatus === "digitized" ||
    params.digitizationStatus === "archived" ||
    params.fileSetsCount > 0
  ) {
    return "已关联数字抓轨";
  }
  return undefined;
}

/**
 * Pure adapter from live Go `/api/v1/pop/albums` DTO to PC Gallery V4.0 domain model.
 *
 * Key PR 4.1 guarantees:
 *   - Retains `asset_status.file_sets[].rel_dir` (unlike legacy popGalleryAdapter).
 *   - Uses `acquired_on || created_at` fallback for reliable入藏时间 sorting.
 *   - Merges server `last_viewed_at` with localStorage `lastViewed` for unlinked `release:<uuid>` rows.
 *   - Strictly obeys R8 honesty: never fabricates `role`, personal notes, or codec bitrates.
 *   - Strictly obeys K2: physical rips attach to physical copies and never create Digital counts.
 */
export function adaptApiPopAlbumToPcAlbum(
  dto: ApiPopAlbum,
  localLastViewed?: Record<string, string>
): PcRecordAlbum {
  const copies: PcRecordCopy[] = [];
  const mediaSet = new Set<PcMediaFormat>();
  let latestAddedSortKey = "";
  let primaryLabel = "";
  let copyIdx = 1;

  for (const relGroup of dto.releases ?? []) {
    const rel = relGroup.release;
    const relLabel = cleanReleaseField(rel.label, rel.status);
    if (!primaryLabel && relLabel) {
      primaryLabel = relLabel;
    }
    const relCatalog = cleanReleaseField(rel.catalog_number, rel.status);
    const relCountry = cleanReleaseField(rel.country, rel.status);
    const relYear = rel.release_year ?? undefined;
    const catalogParts = [
      relLabel,
      relCatalog,
      relYear ? String(relYear) : "",
      relCountry,
    ].filter(Boolean);

    for (const cs of relGroup.copies ?? []) {
      const apiItem = cs.item;
      // A release can be shared by a physical item and a separate digital purchase.
      // Keep its original format in the edition, never infer ownership from it.
      const format = normalizePopFormat(rel.format, apiItem.kind);
      const medium = apiItem.kind === "digital"
        ? "Digital"
        : format === "Digital" ? null : format;
      if (medium) mediaSet.add(medium);

      const fileSets = cs.asset_status.file_sets ?? [];
      const ripPaths = fileSets
        .map((fs) => {
          const dir = cleanString(fs.rel_dir);
          if (!dir) return "";
          const loc = cleanString(fs.location_name);
          return loc ? `${loc}: ${dir}` : dir;
        })
        .filter(Boolean);

      const acquiredAt = cleanString(apiItem.acquired_on);
      const createdAt = cleanString(apiItem.created_at);
      const addedCandidate = acquiredAt || createdAt || "";
      if (addedCandidate && addedCandidate > latestAddedSortKey) {
        latestAddedSortKey = addedCandidate;
      }

      const conditionText = cleanString(apiItem.condition);
      const shelfLocation =
        apiItem.kind === "physical"
          ? cleanString(apiItem.shelf_location)
          : undefined;
      const playable = Boolean(cs.asset_status.playable);

      copies.push({
        copyId: apiItem.id,
        releaseId: rel.id,
        inventoryNo: apiItem.id.slice(0, 8).toUpperCase(),
        kind: apiItem.kind,
        medium,
        rawFormat: format === "Digital" && apiItem.kind === "physical"
          ? undefined
          : cleanString(rel.format),
        indexLabel: `#${copyIdx++}`,
        // R8: collection_items has no `role` column; never invent "主听盘" in live mode.
        role: undefined,
        edition: buildEditionText({
          year: relYear,
          format: cleanString(rel.format),
          country: relCountry,
          notes: rel.notes,
        }),
        label: relLabel,
        catalogCode: relCatalog,
        catalogDisplay: catalogParts.join(" · "),
        releaseYear: relYear,
        releaseStatus: rel.status,
        conditionText,
        shelfLocation,
        acquiredAt,
        createdAt,
        note: cleanString(apiItem.notes),
        attachedRipLabel: deriveAttachedRipLabel({
          kind: apiItem.kind,
          digitizationStatus: cs.asset_status.digitization_status,
          fileSetsCount: fileSets.length,
        }),
        ripPaths,
        playable,
        scanStatusText: deriveScanFactText({
          playable,
          backupStatus: cs.asset_status.backup_status,
          distinctLocations: cs.asset_status.distinct_locations,
          verifiedLocations: cs.asset_status.verified_locations,
        }),
      });
    }
  }

  const artist = dto.artist_display || "";
  const { artistGroup, artistSortKey, initials } =
    getArtistGroupAndSortKey(artist);
  const year = dto.first_release_year ?? null;
  const aliases = Array.from(
    new Set(
      [
        artist,
        artistSortKey,
        ...(dto.releases ?? []).flatMap((rg) =>
          (rg.release.artists ?? []).flatMap((a) => [
            a.display_name || "",
            a.canonical_name || "",
            a.credited_name || "",
          ])
        ),
      ]
        .map((s) => s.trim())
        .filter(Boolean)
    )
  );

  const serverViewed = cleanString(dto.last_viewed_at);
  const localViewed = cleanString(
    localLastViewed?.[dto.id] || (dto.work_id ? localLastViewed?.[dto.work_id] : undefined)
  );
  let mergedLastViewed: string | undefined;
  if (serverViewed && localViewed) {
    mergedLastViewed = serverViewed >= localViewed ? serverViewed : localViewed;
  } else {
    mergedLastViewed = serverViewed || localViewed;
  }

  return {
    id: dto.id,
    workId: dto.work_id || undefined,
    title: dto.title,
    artistId: dto.primary_artist_id || undefined,
    artist,
    artistSortKey,
    artistGroup,
    aliases,
    initials,
    year,
    decade: yearToDecade(year),
    label: primaryLabel,
    addedSortKey: latestAddedSortKey,
    lastViewedAt: mergedLastViewed,
    coverUrl: cleanString(dto.cover_url),
    dominantRgb: parseDominantRgb(dto.dominant_rgb),
    placeholderTone: hashTone(dto.id || dto.title),
    albumNote: cleanString(dto.archive?.liner_notes),
    copies,
    mediaSet,
  };
}

export async function loadPcRecordAlbums(options: {
  dataSource: DataSourceMode;
  syntheticTier: PcSyntheticTier;
  fetchPopAlbumsImpl?: () => Promise<{ albums: ApiPopAlbum[]; total: number }>;
  storage?: StorageLike | null;
}): Promise<PcRecordAlbum[]> {
  if (options.dataSource === "synthetic") {
    return getPcSyntheticAlbums(options.syntheticTier);
  }

  const localLastViewed = loadPopPersistence(options.storage).lastViewed;
  const loader = options.fetchPopAlbumsImpl ?? fetchPopAlbums;
  const res = await loader();
  const albums = (res.albums ?? []).map((dto) =>
    adaptApiPopAlbumToPcAlbum(dto, localLastViewed)
  );

  // Default order: newest入藏时间 first (acquired_on || created_at descending).
  albums.sort((a, b) => {
    if (a.addedSortKey !== b.addedSortKey) {
      return b.addedSortKey.localeCompare(a.addedSortKey);
    }
    return a.title.localeCompare(b.title);
  });

  // Assign factual badge ONLY to the most recently viewed or newest album.
  let newestViewed: PcRecordAlbum | null = null;
  for (const album of albums) {
    if (!album.lastViewedAt) continue;
    if (
      !newestViewed ||
      album.lastViewedAt > (newestViewed.lastViewedAt || "")
    ) {
      newestViewed = album;
    }
  }
  if (newestViewed) {
    newestViewed.factLabel = "上次看到这里";
  } else if (albums[0]) {
    albums[0].factLabel = "最新入藏";
  }

  return albums;
}
