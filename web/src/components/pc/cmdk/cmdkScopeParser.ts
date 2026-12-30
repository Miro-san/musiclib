import { matchesScopeFilters } from "../record/recordWallModel.ts";
import type {
  PcMediaFormat,
  PcRecordAlbum,
  PcScopeFilters,
} from "../types.ts";

export const FILE_OR_PATH_QUERY_RE =
  /(\.flac|\.wav|\.alac|\.mp3|\.dsf|\beac\b|\bxld\b|\/)/i;

export function isFileOrPathQuery(rawQuery: string): boolean {
  return FILE_OR_PATH_QUERY_RE.test(rawQuery);
}

export type ParsedScopeQuery = {
  media: PcMediaFormat[];
  decade: string | null;
  labelParts: string[];
  hitCount: number;
};

const DECADE_PATTERNS: ReadonlyArray<{ re: RegExp; val: string }> = [
  { re: /\b(?:19)?50s\b|50年代/i, val: "1950s" },
  { re: /\b(?:19)?60s\b|60年代/i, val: "1960s" },
  { re: /\b(?:19)?70s\b|70年代/i, val: "1970s" },
  { re: /\b(?:19)?80s\b|80年代/i, val: "1980s" },
  { re: /\b(?:19)?90s\b|90年代/i, val: "1990s" },
  { re: /\b(?:20)?00s\b|00年代/i, val: "2000s" },
  { re: /\b(?:20)?10s\b|10年代/i, val: "2010s" },
  { re: /\b(?:20)?20s\b|20年代/i, val: "2020s" },
  { re: /缺年份|年份未详/i, val: "缺年份" },
];

const MEDIA_PATTERNS: ReadonlyArray<{ re: RegExp; val: PcMediaFormat }> = [
  { re: /\b(?:vinyl|lp)\b|黑胶/i, val: "Vinyl" },
  { re: /\bcd\b/i, val: "CD" },
  { re: /\b(?:cassette|tape)\b|磁带/i, val: "Cassette" },
  { re: /\bdigital\b|数字/i, val: "Digital" },
];

export function buildScopeLabelParts(filters: PcScopeFilters): string[] {
  const parts: string[] = [];
  if (filters.decade) parts.push(filters.decade);
  for (const m of filters.media) parts.push(m);
  return parts;
}

/**
 * Pure scope filter parser for `⌘K` (e.g. `"90s CD"`, `"1990s vinyl"`, `"黑胶 60s"`, `"缺年份"`).
 * Rejects file/path queries and queries containing extra non-scope text so free-text
 * searches never falsely trigger a scope action pill.
 */
export function parseCmdkScopeQuery(
  rawQuery: string,
  albums: readonly PcRecordAlbum[]
): ParsedScopeQuery | null {
  const q = rawQuery.trim();
  if (!q || isFileOrPathQuery(q)) {
    return null;
  }

  let decade: string | null = null;
  let remainder = q;
  for (const dp of DECADE_PATTERNS) {
    if (dp.re.test(remainder)) {
      decade = dp.val;
      remainder = remainder.replace(dp.re, " ");
      break;
    }
  }

  const media: PcMediaFormat[] = [];
  for (const mp of MEDIA_PATTERNS) {
    if (mp.re.test(remainder)) {
      if (!media.includes(mp.val)) media.push(mp.val);
      remainder = remainder.replace(mp.re, " ");
    }
  }

  if (media.length === 0 && decade === null) {
    return null;
  }

  // Only treat as a pure scope query when no unmatched free-text tokens remain.
  if (remainder.replace(/[\s·,，+]+/g, "").length > 0) {
    return null;
  }

  const scopeFilters: PcScopeFilters = { media, decade };
  const hitCount = albums.reduce(
    (sum, album) => sum + (matchesScopeFilters(album, scopeFilters) ? 1 : 0),
    0
  );

  return {
    media,
    decade,
    labelParts: buildScopeLabelParts(scopeFilters),
    hitCount,
  };
}
