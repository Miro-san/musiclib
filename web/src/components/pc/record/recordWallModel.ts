import { normalizeLookupKey } from "../adapter/pcRecordAdapter.ts";
import type {
  PcMediaFormat,
  PcPreFilterSnapshot,
  PcRecordAlbum,
  PcRecordCopy,
  PcScopeFilters,
  PcSortMode,
} from "../types.ts";

export const MEDIA_OPTIONS: readonly PcMediaFormat[] = [
  "Vinyl",
  "CD",
  "Cassette",
  "Digital",
];

export const DECADE_ORDER = [
  "2020s",
  "2010s",
  "2000s",
  "1990s",
  "1980s",
  "1970s",
  "1960s",
  "1950s",
  "缺年份",
] as const;

export const ARTIST_LETTERS = [
  "A",
  "B",
  "C",
  "D",
  "E",
  "F",
  "G",
  "H",
  "I",
  "J",
  "K",
  "L",
  "M",
  "N",
  "O",
  "P",
  "Q",
  "R",
  "S",
  "T",
  "U",
  "V",
  "W",
  "X",
  "Y",
  "Z",
  "#",
] as const;

export type IndexRailArtistEntry = {
  artistKey: string;
  artistId?: string;
  name: string;
  albumCount: number;
  firstAlbumId: string;
  disambiguator?: string;
};

export type IndexRailBucket = {
  key: string;
  count: number;
  firstAlbumId: string | null;
  firstArtist: string;
  uniqueArtistCount: number;
  tooltipText: string;
  artists: IndexRailArtistEntry[];
};

export type Point2D = {
  x: number;
  y: number;
};

/**
 * Pure geometric point-in-triangle check used for IndexRail safe-aim corridor.
 * Allows diagonal pointer travel from a rail tick into its expanded artist picker
 * without accidentally switching to adjacent letter ticks along the way.
 */
export function isPointInSafeTriangle(
  p: Point2D,
  a: Point2D,
  b: Point2D,
  c: Point2D
): boolean {
  const sign = (p1: Point2D, p2: Point2D, p3: Point2D) =>
    (p1.x - p3.x) * (p2.y - p3.y) - (p2.x - p3.x) * (p1.y - p3.y);
  const d1 = sign(p, a, b);
  const d2 = sign(p, b, c);
  const d3 = sign(p, c, a);
  const hasNeg = d1 < 0 || d2 < 0 || d3 < 0;
  const hasPos = d1 > 0 || d2 > 0 || d3 > 0;
  return !(hasNeg && hasPos);
}

export type EntityCopyRecord = {
  album: PcRecordAlbum;
  copy: PcRecordCopy;
};

export type EntityRowData = {
  albums: PcRecordAlbum[];
  totalCopies: number;
  isFew: boolean;
  isSingle: boolean;
  records: EntityCopyRecord[];
};

export function hasActiveScopeFilters(filters: PcScopeFilters): boolean {
  return filters.media.length > 0 || filters.decade !== null;
}

export function resolveScopeFilterTransition(params: {
  albums: readonly PcRecordAlbum[];
  currentFilters: PcScopeFilters;
  nextFilters: PcScopeFilters;
  currentSort: PcSortMode;
  currentScrollY: number;
  currentSelectedAlbumId: string | null;
  preFilterSnapshot: PcPreFilterSnapshot | null;
}): {
  nextFilters: PcScopeFilters;
  nextSort: PcSortMode;
  nextSelectedAlbumId: string | null;
  nextPreFilterSnapshot: PcPreFilterSnapshot | null;
  restoreScrollY: number | null;
  resetScrollTop: boolean;
} {
  const {
    albums,
    currentFilters,
    nextFilters,
    currentSort,
    currentScrollY,
    currentSelectedAlbumId,
    preFilterSnapshot,
  } = params;
  const wasFiltered = hasActiveScopeFilters(currentFilters);
  const willBeFiltered = hasActiveScopeFilters(nextFilters);

  if (!wasFiltered && willBeFiltered) {
    const nextList = computeVisibleAlbums(albums, currentSort, nextFilters);
    return {
      nextFilters,
      nextSort: currentSort,
      nextSelectedAlbumId: nextList[0]?.id ?? null,
      nextPreFilterSnapshot: {
        sort: currentSort,
        scrollY: currentScrollY,
        selectedAlbumId: currentSelectedAlbumId,
      },
      restoreScrollY: null,
      resetScrollTop: true,
    };
  }

  if (wasFiltered && !willBeFiltered) {
    const candidateId = preFilterSnapshot?.selectedAlbumId ?? null;
    const restoredSelectedAlbumId =
      candidateId && albums.some((a) => a.id === candidateId)
        ? candidateId
        : currentSelectedAlbumId;
    return {
      nextFilters: { media: [], decade: null },
      nextSort: preFilterSnapshot?.sort ?? currentSort,
      nextSelectedAlbumId: restoredSelectedAlbumId,
      nextPreFilterSnapshot: null,
      restoreScrollY: preFilterSnapshot?.scrollY ?? 0,
      resetScrollTop: false,
    };
  }

  if (wasFiltered && willBeFiltered) {
    const nextList = computeVisibleAlbums(albums, currentSort, nextFilters);
    return {
      nextFilters,
      nextSort: currentSort,
      nextSelectedAlbumId: nextList[0]?.id ?? null,
      nextPreFilterSnapshot: preFilterSnapshot,
      restoreScrollY: null,
      resetScrollTop: true,
    };
  }

  return {
    nextFilters,
    nextSort: currentSort,
    nextSelectedAlbumId: currentSelectedAlbumId,
    nextPreFilterSnapshot: preFilterSnapshot,
    restoreScrollY: null,
    resetScrollTop: false,
  };
}

export function matchesScopeFilters(
  album: PcRecordAlbum,
  filters: PcScopeFilters
): boolean {
  if (filters.decade && album.decade !== filters.decade) {
    return false;
  }
  for (const media of filters.media) {
    if (!album.mediaSet.has(media)) {
      return false;
    }
  }
  return true;
}

export function sortRecordAlbums(
  albums: readonly PcRecordAlbum[],
  mode: PcSortMode
): PcRecordAlbum[] {
  const copy = albums.slice();
  if (mode === "artist") {
    copy.sort((a, b) => {
      // Map "#" -> "~" and compare with ASCII operators so "#" always sorts after "Z".
      const ga = a.artistGroup === "#" ? "~" : a.artistGroup;
      const gb = b.artistGroup === "#" ? "~" : b.artistGroup;
      if (ga !== gb) return ga < gb ? -1 : 1;
      const sa = a.artistSortKey.localeCompare(b.artistSortKey);
      if (sa !== 0) return sa;
      const ya = a.year ?? 9999;
      const yb = b.year ?? 9999;
      if (ya !== yb) return ya - yb;
      return a.title.localeCompare(b.title);
    });
  } else if (mode === "decade") {
    copy.sort((a, b) => {
      const da = DECADE_ORDER.indexOf(
        a.decade as (typeof DECADE_ORDER)[number]
      );
      const db = DECADE_ORDER.indexOf(
        b.decade as (typeof DECADE_ORDER)[number]
      );
      const idxA = da === -1 ? DECADE_ORDER.length : da;
      const idxB = db === -1 ? DECADE_ORDER.length : db;
      if (idxA !== idxB) return idxA - idxB;
      const ya = a.year ?? -1;
      const yb = b.year ?? -1;
      if (ya !== yb) return yb - ya;
      return a.artistSortKey.localeCompare(b.artistSortKey);
    });
  } else {
    copy.sort((a, b) => {
      if (a.addedSortKey !== b.addedSortKey) {
        return a.addedSortKey > b.addedSortKey ? -1 : 1;
      }
      return a.title.localeCompare(b.title);
    });
  }
  return copy;
}

export function computeVisibleAlbums(
  albums: readonly PcRecordAlbum[],
  sort: PcSortMode,
  filters: PcScopeFilters
): PcRecordAlbum[] {
  const filtered = hasActiveScopeFilters(filters)
    ? albums.filter((album) => matchesScopeFilters(album, filters))
    : albums;
  return sortRecordAlbums(filtered, sort);
}

export function computeDecadeCounts(albums: readonly PcRecordAlbum[]): {
  total: number;
  byDecade: Record<string, number>;
} {
  const byDecade: Record<string, number> = {};
  for (const d of DECADE_ORDER) {
    byDecade[d] = 0;
  }
  for (const album of albums) {
    byDecade[album.decade] = (byDecade[album.decade] ?? 0) + 1;
  }
  return { total: albums.length, byDecade };
}

export function artistKey(album: PcRecordAlbum): string {
  return album.artistId ? `id:${album.artistId}` : `name:${album.artist}`;
}

export function computeIndexRailBuckets(
  visibleAlbums: readonly PcRecordAlbum[],
  sort: PcSortMode
): IndexRailBucket[] | null {
  if (sort === "added" || visibleAlbums.length === 0) {
    return null;
  }

  const isDecade = sort === "decade";
  const keys = isDecade ? DECADE_ORDER : ARTIST_LETTERS;
  const map = new Map<string, PcRecordAlbum[]>();
  for (const key of keys) {
    map.set(key, []);
  }

  for (const album of visibleAlbums) {
    const bucketKey = isDecade ? album.decade : album.artistGroup;
    const list = map.get(bucketKey);
    if (list) {
      list.push(album);
    } else {
      map.set(bucketKey, [album]);
    }
  }

  return keys.map((key) => {
    const items = map.get(key) ?? [];
    const count = items.length;
    const firstAlbumId = items[0]?.id ?? null;
    const firstArtist = items[0]?.artist ?? "";

    const artists: IndexRailArtistEntry[] = [];
    if (!isDecade && count > 0) {
      const byKey = new Map<
        string,
        {
          artistId?: string;
          name: string;
          albumCount: number;
          firstAlbumId: string;
          firstTitle: string;
        }
      >();
      for (const album of items) {
        const ak = artistKey(album);
        const existing = byKey.get(ak);
        if (existing) {
          existing.albumCount += 1;
        } else {
          byKey.set(ak, {
            artistId: album.artistId,
            name: album.artist,
            albumCount: 1,
            firstAlbumId: album.id,
            firstTitle: album.title,
          });
        }
      }
      const nameCounts = new Map<string, number>();
      for (const info of byKey.values()) {
        nameCounts.set(info.name, (nameCounts.get(info.name) ?? 0) + 1);
      }
      for (const [ak, info] of byKey.entries()) {
        artists.push({
          artistKey: ak,
          artistId: info.artistId,
          name: info.name,
          albumCount: info.albumCount,
          firstAlbumId: info.firstAlbumId,
          disambiguator:
            (nameCounts.get(info.name) ?? 0) > 1 ? info.firstTitle : undefined,
        });
      }
    }

    const uniqueArtistCount = isDecade ? 0 : artists.length;

    let tooltipText = "";
    if (count > 0) {
      if (isDecade) {
        tooltipText = `${key} · ${count} 张`;
      } else {
        tooltipText =
          uniqueArtistCount > 1
            ? `${firstArtist} 等 ${uniqueArtistCount} 位艺人 · ${count} 张`
            : `${firstArtist} · ${count} 张`;
      }
    }

    return {
      key,
      count,
      firstAlbumId,
      firstArtist,
      uniqueArtistCount,
      tooltipText,
      artists,
    };
  });
}

export function findTypeaheadMatch(
  visibleAlbums: readonly PcRecordAlbum[],
  rawBuffer: string
): PcRecordAlbum | null {
  const q = normalizeLookupKey(rawBuffer);
  if (!q) return null;

  for (const album of visibleAlbums) {
    const candidates = [
      album.artistSortKey,
      album.initials,
      album.artist,
      ...album.aliases,
    ];
    if (candidates.some((c) => normalizeLookupKey(c).startsWith(q))) {
      return album;
    }
  }
  return null;
}

export function buildEntityRowData(
  allAlbums: readonly PcRecordAlbum[],
  route:
    | { type: "artist"; artistId?: string; name: string }
    | { type: "label"; name: string }
): EntityRowData {
  const isArtist = route.type === "artist";
  const matched = allAlbums
    .filter((a) =>
      isArtist
        ? route.artistId
          ? a.artistId === route.artistId
          : a.artist === route.name
        : a.label === route.name
    )
    .sort((a, b) => {
      const ya = a.year ?? 9999;
      const yb = b.year ?? 9999;
      if (ya !== yb) return ya - yb;
      return a.title.localeCompare(b.title);
    });

  const totalCopies = matched.reduce((sum, a) => sum + a.copies.length, 0);
  const isFew = matched.length > 0 && matched.length < 6;
  const isSingle = matched.length === 1;
  const records: EntityCopyRecord[] = [];
  if (isFew) {
    for (const album of matched) {
      for (const copy of album.copies) {
        records.push({ album, copy });
      }
    }
  }

  return {
    albums: matched,
    totalCopies,
    isFew,
    isSingle,
    records,
  };
}
