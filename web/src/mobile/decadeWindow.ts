import type { ApiPopAlbum } from "./types.ts";

export const DEFAULT_DECADE_INITIAL_LIMIT = 12;
export const DECADE_LOAD_MORE_STEP = 24;

export type DecadeBucketMeta = {
  decade: string;
  startYear: number;
  endYear: number;
};

export type GroupedDecadeAlbums = {
  map: Map<string, ApiPopAlbum[]>;
  older: ApiPopAlbum[];
};

export function groupAlbumsByDecade(
  albums: readonly ApiPopAlbum[],
  decades: readonly DecadeBucketMeta[]
): GroupedDecadeAlbums {
  const map = new Map<string, ApiPopAlbum[]>();
  for (const d of decades) {
    map.set(d.decade, []);
  }
  const older: ApiPopAlbum[] = [];
  for (const album of albums) {
    const y = album.first_release_year;
    if (y === null) {
      older.push(album);
      continue;
    }
    const match = decades.find((d) => y >= d.startYear && y <= d.endYear);
    if (match) {
      map.get(match.decade)!.push(album);
    } else {
      older.push(album);
    }
  }
  return { map, older };
}

export function getDecadeVisibleCount(
  decade: string,
  total: number,
  limits: Readonly<Record<string, number>>
): number {
  const cap = limits[decade] ?? DEFAULT_DECADE_INITIAL_LIMIT;
  return Math.max(0, Math.min(total, cap));
}

export function expandDecadeLimit(
  limits: Readonly<Record<string, number>>,
  decade: string,
  step = DECADE_LOAD_MORE_STEP
): Record<string, number> {
  const current = limits[decade] ?? DEFAULT_DECADE_INITIAL_LIMIT;
  return {
    ...limits,
    [decade]: current + Math.max(1, step),
  };
}

export type IntersectionLike = {
  isIntersecting: boolean;
  top: number;
  decade: string | null;
};

/**
 * Picks the topmost visible decade section from IntersectionObserver entries
 * while honoring programmatic jump locks (e.g. 450ms after tapping a capsule).
 */
export function resolveActiveDecadeFromIntersections(
  entries: readonly IntersectionLike[],
  nowMs: number,
  lockUntilMs: number,
  currentDecade: string
): string {
  if (nowMs < lockUntilMs) return currentDecade;
  const visible = entries
    .filter((e) => e.isIntersecting && e.decade)
    .sort((a, b) => a.top - b.top);
  return visible.length > 0 && visible[0].decade
    ? visible[0].decade
    : currentDecade;
}

/**
 * Generates deterministic synthetic Mobile V5.3 albums across decades for
 * 1,000+ item stress and windowing regression tests.
 */
export function generateSyntheticMobileAlbums(count: number): ApiPopAlbum[] {
  const years = [1965, 1974, 1983, 1994, 2003, 2012, 2021, 2025];
  const out: ApiPopAlbum[] = [];
  for (let i = 0; i < count; i += 1) {
    const year = i % 29 === 0 ? null : years[i % years.length];
    const id = `syn-stress-${i}`;
    out.push({
      id,
      work_id: id,
      title: `Stress Album ${i + 1}`,
      primary_artist_id: `syn-art-${i % 120}`,
      artist_display: `Artist ${(i % 120) + 1}`,
      release_type: "album",
      first_release_year: year,
      vinyl_available: i % 2 === 0,
      studio_catalog_order: i + 1,
      cover_url: i % 3 === 0 ? `/api/v1/gallery/covers/cov-${i}` : undefined,
      archive: {
        tier: "minimal",
        credits: [],
        liner_notes: "",
        release_status: "confirmed",
      },
      last_viewed_at: i < 20 ? `2027-01-01T00:${String(i).padStart(2, "0")}:00Z` : null,
      view_count: i % 7,
      copy_count: 1,
      release_count: 1,
      releases: [],
    });
  }
  return out;
}
