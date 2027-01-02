import type {
  ApiPopAlbum,
  ApiPopArtist,
  ApiPopArtistWork,
  ApiPopWishlistItem,
} from "../types/collection";
import type { ClassicalUncataloguedReleaseDTO } from "../classical/api-types";
import { getPopArtistOwnedCount } from "./artistFallback.ts";
import { getAlbumHeaderOwnershipStatus, isAlbumPendingRip } from "./copyStatus.ts";

export interface ArtistHeroBadgeState {
  kind: "complete" | "progress" | "count";
  label: string;
  owned: number;
  total: number;
  pct: number;
}

export interface ArtistOwnedAlbumView {
  work_id: string;
  title: string;
  first_release_year: number | null;
  release_type?: string;
  has_vinyl_copy: boolean;
  lossless_verified: boolean;
  coverUrl: string | null;
  dominantRgb: string | null;
  acquiredRaw: string;
  acquiredYM: string;
  formatSummary: string;
  primaryLabel: string;
  ownershipLabel: string;
  ownershipTone: "pending" | "playable" | "mixed";
  dotStatus: "verified" | "unverified" | "none";
  isPendingRip: boolean;
  isLosslessPlayable: boolean;
}

export interface ArtistStudioGapEntry {
  key: string;
  title: string;
  first_release_year: number | null;
  mbid: string;
  wished: boolean;
  wishlistId: string | null;
  note: string;
}

export interface ArtistDiscographySections {
  studioGapItems: ArtistStudioGapEntry[];
  otherWishlist: ApiPopWishlistItem[];
  wishedCount: number;
}

function clampPct(n: number): number {
  if (!Number.isFinite(n)) return 0;
  return Math.max(0, Math.min(100, Math.round(n)));
}

function normalizeTitleKey(raw: string | null | undefined): string {
  return (raw ?? "")
    .trim()
    .toLowerCase()
    .replace(/\s+/g, " ");
}

function formatYM(raw: string | null | undefined): string {
  if (!raw) return "";
  const m = raw.trim().match(/^(\d{4})[-/.](\d{2})/);
  return m ? `${m[1]}.${m[2]}` : "";
}

function extractAcquiredRaw(album: ApiPopAlbum | undefined): string {
  if (!album) return "";
  let latest = "";
  for (const rel of album.releases ?? []) {
    for (const c of rel.copies ?? []) {
      const acq = c.item.acquired_on || c.item.created_at || "";
      if (acq && acq > latest) latest = acq;
    }
  }
  return latest;
}

function extractFormatSummary(album: ApiPopAlbum | undefined, work: ApiPopArtistWork): string {
  if (album && (album.releases?.length ?? 0) > 0) {
    const counts = new Map<string, number>();
    for (const rel of album.releases) {
      const rawFmt = (rel.release.format || "").trim();
      const copyLen = rel.copies.length > 0 ? rel.copies.length : 1;
      if (!rawFmt) continue;
      let bucket = rawFmt;
      if (/lp|vinyl|黑胶/i.test(rawFmt)) bucket = "Vinyl";
      else if (/sacd/i.test(rawFmt)) bucket = "SACD";
      else if (/cd/i.test(rawFmt)) bucket = "CD";
      else if (/digital|flac|dsd|hi-res|数字/i.test(rawFmt)) bucket = "Digital";
      counts.set(bucket, (counts.get(bucket) ?? 0) + copyLen);
    }
    if (counts.size > 0) {
      const order = ["Vinyl", "CD", "SACD", "Digital"];
      const ordered = [
        ...order.filter((k) => counts.has(k)),
        ...[...counts.keys()].filter((k) => !order.includes(k)),
      ];
      return ordered
        .map((k) => {
          const n = counts.get(k) ?? 0;
          return n > 1 ? `${k} ×${n}` : k;
        })
        .join(" / ");
    }
  }
  return work.has_vinyl_copy ? "Vinyl" : "";
}

export function computeArtistHeroBadge(artist: {
  badges?: {
    studio_owned?: number;
    studio_total?: number;
    studio_complete?: boolean;
  } | null;
  works?: ReadonlyArray<{ owned?: boolean }>;
}): ArtistHeroBadgeState {
  const studioTotal = artist.badges?.studio_total ?? 0;
  const studioOwned = artist.badges?.studio_owned ?? 0;

  if (studioTotal > 0 && Boolean(artist.badges?.studio_complete)) {
    return {
      kind: "complete",
      label: `◎ 全集 ${studioOwned}/${studioTotal}`,
      owned: studioOwned,
      total: studioTotal,
      pct: 100,
    };
  }
  if (studioTotal > 0) {
    return {
      kind: "progress",
      label: `馆藏 ${studioOwned}/${studioTotal}`,
      owned: studioOwned,
      total: studioTotal,
      pct: clampPct((studioOwned / studioTotal) * 100),
    };
  }
  const ownedCount = getPopArtistOwnedCount(artist.works);
  return {
    kind: "count",
    label: `馆藏 ${ownedCount} 张`,
    owned: ownedCount,
    total: 0,
    pct: 0,
  };
}

export function buildArtistOwnedAlbumViews(
  artist: ApiPopArtist,
  popAlbums?: ReadonlyArray<ApiPopAlbum>
): ArtistOwnedAlbumView[] {
  const albumById = new Map<string, ApiPopAlbum>();
  for (const a of popAlbums ?? []) {
    if (a.id) albumById.set(a.id, a);
    if (a.work_id) albumById.set(a.work_id, a);
  }

  const ownedWorks = (artist.works ?? []).filter((w) => w.owned !== false);
  return ownedWorks.map((w) => {
    const matched = albumById.get(w.work_id);
    const acquiredRaw = extractAcquiredRaw(matched);
    const acquiredYM = formatYM(acquiredRaw);
    const formatSummary = extractFormatSummary(matched, w);
    const primaryLabel = (matched?.releases?.[0]?.release.label || "").trim();
    const headerOwnership = matched ? getAlbumHeaderOwnershipStatus(matched) : null;
    const pendingRip = matched ? isAlbumPendingRip(matched) : false;

    const isLosslessPlayable = Boolean(
      w.lossless_verified || headerOwnership?.dotStatus === "verified"
    );
    const ownershipLabel = headerOwnership
      ? headerOwnership.label
      : w.lossless_verified
      ? "实体 + 已抓轨可播"
      : "仅实体";
    const ownershipTone = headerOwnership
      ? headerOwnership.tone
      : w.lossless_verified
      ? "playable"
      : "pending";
    const dotStatus = headerOwnership
      ? headerOwnership.dotStatus
      : w.lossless_verified
      ? "verified"
      : "none";

    const coverUrl =
      (w.cover_url ?? "").trim() || (matched?.cover_url ?? "").trim() || null;
    const dominantRgb =
      (w.dominant_rgb ?? "").trim() || (matched?.dominant_rgb ?? "").trim() || null;

    return {
      work_id: w.work_id,
      title: w.title,
      first_release_year: w.first_release_year ?? matched?.first_release_year ?? null,
      release_type: w.release_type,
      has_vinyl_copy: w.has_vinyl_copy,
      lossless_verified: w.lossless_verified,
      coverUrl,
      dominantRgb,
      acquiredRaw,
      acquiredYM,
      formatSummary,
      primaryLabel,
      ownershipLabel,
      ownershipTone,
      dotStatus,
      isPendingRip: pendingRip,
      isLosslessPlayable,
    };
  });
}

export function pickLatestAcquiredWork(
  works: ReadonlyArray<ArtistOwnedAlbumView>
): ArtistOwnedAlbumView | null {
  if (works.length === 0) return null;
  return [...works].sort((a, b) => {
    if (a.acquiredRaw || b.acquiredRaw) {
      const cmp = b.acquiredRaw.localeCompare(a.acquiredRaw);
      if (cmp !== 0) return cmp;
    }
    return (b.first_release_year ?? 0) - (a.first_release_year ?? 0);
  })[0];
}

export function sortAndFilterArtistWorks(
  works: ReadonlyArray<ArtistOwnedAlbumView>,
  sortBy: "year" | "acquired",
  onlyPending: boolean
): ArtistOwnedAlbumView[] {
  const filtered = onlyPending ? works.filter((w) => w.isPendingRip) : [...works];
  filtered.sort((a, b) => {
    if (sortBy === "acquired") {
      if (a.acquiredRaw || b.acquiredRaw) {
        const cmp = b.acquiredRaw.localeCompare(a.acquiredRaw);
        if (cmp !== 0) return cmp;
      }
    }
    const yearDiff = (b.first_release_year ?? 0) - (a.first_release_year ?? 0);
    if (yearDiff !== 0) return yearDiff;
    return a.title.localeCompare(b.title);
  });
  return filtered;
}

/**
 * Merges Track 1's `missing_studio_albums` with studio-type `wishlist` entries
 * so toggling "+ 想收" ↔ "✓ 已想收" keeps the album visible in the collapsible
 * "未收录的录音室专辑" section (Track 1 omits wishlisted albums from
 * `missing_studio_albums`). Non-studio wishlist entries stay in `otherWishlist`.
 */
export function buildArtistDiscographyEntries(artist: {
  missing_studio_albums?: ReadonlyArray<{
    title: string;
    first_release_year: number | null;
    mbid: string;
  }>;
  wishlist?: ReadonlyArray<ApiPopWishlistItem>;
}): ArtistDiscographySections {
  const studioGapItems: ArtistStudioGapEntry[] = [];
  const otherWishlist: ApiPopWishlistItem[] = [];
  const seenMBID = new Set<string>();
  const seenTitle = new Set<string>();

  for (const wl of artist.wishlist ?? []) {
    const rt = (wl.release_type ?? "").trim().toLowerCase();
    if (rt && rt !== "studio") {
      otherWishlist.push(wl);
      continue;
    }
    const mbid = (wl.external_mbid ?? "").trim();
    const mbidKey = mbid.toLowerCase();
    const titleKey = normalizeTitleKey(wl.work_title);
    if (mbidKey) seenMBID.add(mbidKey);
    if (titleKey) seenTitle.add(titleKey);
    studioGapItems.push({
      key: `wl-${wl.id}`,
      title: wl.work_title,
      first_release_year: wl.release_year ?? null,
      mbid,
      wished: true,
      wishlistId: wl.id,
      note: (wl.note ?? "").trim(),
    });
  }

  for (const album of artist.missing_studio_albums ?? []) {
    const title = (album.title ?? "").trim();
    if (!title) continue;
    const mbid = (album.mbid ?? "").trim();
    const mbidKey = mbid.toLowerCase();
    const titleKey = normalizeTitleKey(title);
    if ((mbidKey && seenMBID.has(mbidKey)) || (titleKey && seenTitle.has(titleKey))) {
      continue;
    }
    if (mbidKey) seenMBID.add(mbidKey);
    if (titleKey) seenTitle.add(titleKey);
    studioGapItems.push({
      key: mbid ? `mb-${mbid}` : `t-${titleKey}`,
      title,
      first_release_year: album.first_release_year ?? null,
      mbid,
      wished: false,
      wishlistId: null,
      note: "",
    });
  }

  studioGapItems.sort((a, b) => {
    const ya = a.first_release_year ?? 9999;
    const yb = b.first_release_year ?? 9999;
    if (ya !== yb) return yb - ya;
    return a.title.localeCompare(b.title);
  });

  const wishedCount = (artist.wishlist ?? []).length;
  return { studioGapItems, otherWishlist, wishedCount };
}

export function normalizeUncataloguedClassicalReleases(
  raw: ReadonlyArray<ClassicalUncataloguedReleaseDTO> | undefined | null
): ClassicalUncataloguedReleaseDTO[] {
  if (!Array.isArray(raw) || raw.length === 0) return [];
  return raw
    .filter((r) => Boolean(r && r.release_id && r.title))
    .map((r) => ({
      release_id: r.release_id,
      title: r.title,
      artist_display: (r.artist_display ?? "").trim(),
      label: r.label ?? null,
      catalog_number: r.catalog_number ?? null,
      format: r.format ?? null,
      release_year: r.release_year ?? null,
      cover_url: r.cover_url ?? null,
      copy_count: typeof r.copy_count === "number" && r.copy_count > 0 ? r.copy_count : 1,
      has_digital: Boolean(r.has_digital),
      added_at: r.added_at ?? "",
    }));
}

export function formatUncataloguedMeta(item: {
  label?: string | null;
  catalog_number?: string | null;
  format?: string | null;
  release_year?: number | null;
}): string {
  return [
    (item.label ?? "").trim(),
    (item.catalog_number ?? "").trim(),
    (item.format ?? "").trim(),
    item.release_year ? String(item.release_year) : "",
  ]
    .filter(Boolean)
    .join(" · ");
}
