export type CoverThumbWidth = 300 | 600;

const COVER_ROUTE_RE = /^\/api\/v1\/gallery\/covers\/[^/?#]+(?:$|\?)/;
const ARTIST_HERO_ROUTE_RE = /^\/api\/v1\/gallery\/artists\/[^/?#]+\/hero(?:$|\?)/;

function appendWidth(url: string, width: CoverThumbWidth): string {
  const trimmed = url.trim();
  if (!trimmed) return trimmed;
  if (!COVER_ROUTE_RE.test(trimmed) && !ARTIST_HERO_ROUTE_RE.test(trimmed)) {
    return trimmed;
  }
  const qIdx = trimmed.indexOf("?");
  if (qIdx === -1) {
    return `${trimmed}?w=${width}`;
  }
  const params = new URLSearchParams(trimmed.slice(qIdx + 1));
  if (params.has("w")) {
    return trimmed;
  }
  params.set("w", String(width));
  return `${trimmed.slice(0, qIdx)}?${params.toString()}`;
}

/**
 * Appends `?w=300|600` strictly to backend gallery cover and artist hero URLs.
 * Leaves `/covers/*.jpg` synthetic assets, `data:` URIs, external URLs, and
 * null/empty strings untouched.
 */
export function toCoverThumbUrl(
  url: string | null | undefined,
  width: CoverThumbWidth = 300
): string | null {
  if (!url) return null;
  const out = appendWidth(url, width);
  return out || null;
}

export function appendCoverThumbWidth(
  url: string | undefined,
  width: CoverThumbWidth = 300
): string | undefined {
  if (!url) return undefined;
  const out = appendWidth(url, width);
  return out || undefined;
}
