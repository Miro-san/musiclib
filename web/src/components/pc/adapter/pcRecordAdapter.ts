import type {
  ApiAssetStatus,
  ApiPopAlbum,
  ApiPopCreditEntry,
  DataSourceMode,
} from "../../../types/collection.ts";
import {
  getArtistInitial,
  normalizePopFormat,
  parseDominantRgb,
} from "../../../lib/popGalleryAdapter.ts";
import { loadPopPersistence, type StorageLike } from "../../../lib/popStorage.ts";
import { readPcViews } from "./pcRecentViews.ts";
import { fetchPopAlbums } from "../../../api/popGalleryApi.ts";
import type {
  PcCreditEntry,
  PcMediaFormat,
  PcRecordAlbum,
  PcRecordCopy,
  PcRecordTrack,
  PcReleaseArchive,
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

function deriveScanFactText(status: ApiAssetStatus): string | undefined {
  // Only B2 knows whether every copy has an independent, matching backup.
  if (status.backup_status === "attention_required") {
    return status.playable ? "可播放 · 备份需检查" : "备份需检查";
  }
  if (!status.playable) return undefined;
  switch (status.backup_status) {
    case "verified_backed_up":
      return "可播放 · 已校验备份";
    case "backed_up_unverified":
      return "可播放 · 备份未验证";
    case "single_copy_only":
      return "可播放 · 单份";
    default:
      return "可播放";
  }
}

function cleanCredits(
  entries: readonly ApiPopCreditEntry[] | undefined | null
): PcCreditEntry[] {
  if (!entries || entries.length === 0) return [];
  const out: PcCreditEntry[] = [];
  const seen = new Set<string>();
  for (const entry of entries) {
    const role = cleanString(entry?.role);
    const value = cleanString(entry?.value);
    if (!role || !value) continue;
    const key = `${role}\0${value}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ role, value });
  }
  return out;
}

function mergeCredits(
  lists: readonly (readonly PcCreditEntry[])[]
): PcCreditEntry[] {
  const out: PcCreditEntry[] = [];
  const seen = new Set<string>();
  for (const list of lists) {
    for (const entry of list) {
      const key = `${entry.role}\0${entry.value}`;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(entry);
    }
  }
  return out;
}

/**
 * Pure adapter from live Go `/api/v1/pop/albums` DTO to PC Gallery V4.1 domain model.
 *
 * Key guarantees:
 *   - Retains `asset_status.file_sets[].rel_dir` (unlike legacy popGalleryAdapter).
 *   - Maps `releases[].tracks`, `album.archive`/`releases[].archive` (`credits`, `liner_notes`),
 *     `release.barcode`/`release_date_text`/`country`/`notes`, and `item.acquisition_channel`.
 *   - Uses `acquired_on || created_at` fallback for reliable入藏时间 sorting.
 *   - Merges server `last_viewed_at` with localStorage `lastViewed` for unlinked `release:<uuid>` rows.
 *   - Strictly obeys R8 honesty: never fabricates `role`, personal notes, credits, or codec bitrates.
 *   - Strictly obeys K2: physical rips attach to physical copies and never create Digital counts.
 */
export function adaptApiPopAlbumToPcAlbum(
  dto: ApiPopAlbum,
  localLastViewed?: Record<string, string>
): PcRecordAlbum {
  const copies: PcRecordCopy[] = [];
  const releases: PcReleaseArchive[] = [];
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
    const relBarcode = cleanReleaseField(rel.barcode, rel.status);
    const relDateText = cleanReleaseField(rel.release_date_text, rel.status);
    const relCountry = cleanReleaseField(rel.country, rel.status);
    const relFormat = cleanString(rel.format);
    const relNotes = cleanReleaseField(rel.notes, rel.status);
    const relYear = rel.release_year ?? undefined;
    const edition = buildEditionText({
      year: relYear,
      format: relFormat,
      country: relCountry,
      notes: relNotes,
    });
    const catalogParts = [
      relLabel,
      relCatalog,
      relYear ? String(relYear) : "",
      relCountry,
    ].filter(Boolean);

    const relTracks: PcRecordTrack[] = (relGroup.tracks ?? [])
      .filter((t) => cleanString(t.title) !== undefined)
      .map((t) => ({
        releaseId: rel.id,
        discNumber: t.disc_number && t.disc_number > 0 ? t.disc_number : 1,
        trackNumber: t.track_number,
        title: t.title.trim(),
        duration: cleanString(t.duration),
        hasLyrics: Boolean(t.has_lyrics),
      }))
      .sort((a, b) =>
        a.discNumber !== b.discNumber
          ? a.discNumber - b.discNumber
          : a.trackNumber - b.trackNumber
      );

    const isPending = rel.status === "pending_confirmation";
    const relCredits = isPending
      ? []
      : cleanCredits(relGroup.archive?.credits);
    const relLinerNotes = isPending
      ? undefined
      : cleanString(relGroup.archive?.liner_notes);

    releases.push({
      releaseId: rel.id,
      edition: isPending ? `版次待确认 · ${edition}` : edition,
      label: relLabel,
      catalogCode: relCatalog,
      barcode: relBarcode,
      releaseDateText: relDateText,
      releaseYear: relYear,
      country: relCountry,
      format: relFormat,
      notes: relNotes,
      releaseStatus: rel.status,
      credits: relCredits,
      linerNotes: relLinerNotes,
      archiveSource: cleanString(relGroup.archive_source),
      tracks: relTracks,
    });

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
      const acquisitionChannel = cleanString(apiItem.acquisition_channel);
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
          : relFormat,
        indexLabel: `#${copyIdx++}`,
        // R8: collection_items has no `role` column; never invent "主听盘" in live mode.
        role: undefined,
        edition: isPending ? `版次待确认 · ${edition}` : edition,
        label: relLabel,
        catalogCode: relCatalog,
        catalogDisplay: catalogParts.join(" · "),
        barcode: relBarcode,
        releaseDateText: relDateText,
        country: relCountry,
        releaseNotes: relNotes,
        releaseYear: relYear,
        releaseStatus: rel.status,
        conditionText,
        shelfLocation,
        acquiredAt,
        acquisitionChannel,
        createdAt,
        note: cleanString(apiItem.notes),
        attachedRipLabel:
          apiItem.kind === "physical" && cs.asset_status.digitization_status === "digitized"
            ? "已关联数字抓轨"
            : undefined,
        ripPaths,
        playable,
        scanStatusText: deriveScanFactText(cs.asset_status),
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

  const mergedLastViewed = [
    dto.last_viewed_at,
    localLastViewed?.[dto.id],
    dto.work_id ? localLastViewed?.[dto.work_id] : undefined,
  ]
    .filter((v): v is string => typeof v === "string" && Number.isFinite(Date.parse(v)))
    .sort((a, b) => Date.parse(b) - Date.parse(a))[0];

  // Go's ResolveArchiveTier downgrades `tier` to "minimal" on pending releases
  // while still carrying cleaned credits/liner_notes fields on dto.archive.
  // Never leak unconfirmed archive credits or liner notes into the UI (R8).
  const hasConfirmedRelease = releases.some(
    (r) => r.releaseStatus === "confirmed"
  );
  const allowTopArchive =
    hasConfirmedRelease &&
    dto.archive?.release_status !== "pending_confirmation";
  const topCredits = allowTopArchive ? cleanCredits(dto.archive?.credits) : [];
  const credits = mergeCredits([
    topCredits,
    ...releases.map((r) => r.credits),
  ]);

  let tracks: PcRecordTrack[] = [];
  for (const rel of releases) {
    if (rel.tracks.length > tracks.length) {
      tracks = rel.tracks;
    }
  }

  const albumNote =
    (allowTopArchive ? cleanString(dto.archive?.liner_notes) : undefined) ??
    releases.find((r) => r.linerNotes)?.linerNotes;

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
    albumNote,
    copies,
    releases,
    credits,
    tracks,
    mediaSet,
  };
}

export async function loadPcRecordAlbums(options: {
  dataSource: DataSourceMode;
  syntheticTier: PcSyntheticTier;
  fetchPopAlbumsImpl?: () => Promise<{ albums: ApiPopAlbum[]; total: number }>;
  storage?: StorageLike | null;
  session?: StorageLike | null;
}): Promise<PcRecordAlbum[]> {
  if (options.dataSource === "synthetic") {
    return getPcSyntheticAlbums(options.syntheticTier);
  }

  const localLastViewed = loadPopPersistence(options.storage).lastViewed;
  for (const [id, time] of Object.entries(readPcViews(options.session))) {
    if (!(Date.parse(localLastViewed[id]) >= Date.parse(time))) {
      localLastViewed[id] = time;
    }
  }
  const loader = options.fetchPopAlbumsImpl ?? fetchPopAlbums;
  const res = await loader();
  // ListPopAlbums returns the entire wall. A partial read is not an empty library.
  if (!Array.isArray(res?.albums) || res.albums.length !== res.total) {
    throw new Error("收藏数据不完整");
  }
  const albums = res.albums.map((dto) =>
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
      Date.parse(album.lastViewedAt) > Date.parse(newestViewed.lastViewedAt!)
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
