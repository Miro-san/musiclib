/**
 * Minimal read-only live HTTP client for PC Classical Hall.
 * Reuses the existing `/api/v1/classical/*` endpoints with AbortSignal support
 * and a lightweight session cache.
 */
import type {
  ClassicalComposerWorksResponse,
  ClassicalComposersResponse,
  ClassicalSearchIndexResponse,
  ClassicalWorkDetailResponse,
} from "./api-types.ts";

export class ClassicalHttpError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ClassicalHttpError";
    this.status = status;
  }
}

const composersCache = { value: null as ClassicalComposersResponse | null };
const composerWorksCache = new Map<string, ClassicalComposerWorksResponse>();
const workDetailCache = new Map<string, ClassicalWorkDetailResponse>();
const searchIndexCache = { value: null as ClassicalSearchIndexResponse | null };

export function clearClassicalLiveCache(): void {
  composersCache.value = null;
  composerWorksCache.clear();
  workDetailCache.clear();
  searchIndexCache.value = null;
}

async function fetchClassicalJSON<T>(
  url: string,
  signal?: AbortSignal
): Promise<T> {
  const res = await fetch(url, {
    headers: { Accept: "application/json" },
    signal,
  });
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const body = (await res.json()) as { error?: { message?: string } };
      if (body?.error?.message) msg = body.error.message;
    } catch {
      // keep status message
    }
    throw new ClassicalHttpError(res.status, msg);
  }
  return (await res.json()) as T;
}

export async function fetchClassicalComposers(
  signal?: AbortSignal
): Promise<ClassicalComposersResponse> {
  if (composersCache.value) return composersCache.value;
  const data = await fetchClassicalJSON<ClassicalComposersResponse>(
    "/api/v1/classical/composers",
    signal
  );
  composersCache.value = data;
  return data;
}

export async function fetchClassicalComposerWorks(
  artistId: string,
  signal?: AbortSignal
): Promise<ClassicalComposerWorksResponse> {
  const cached = composerWorksCache.get(artistId);
  if (cached) return cached;
  const data = await fetchClassicalJSON<ClassicalComposerWorksResponse>(
    `/api/v1/classical/composers/${encodeURIComponent(artistId)}/works`,
    signal
  );
  composerWorksCache.set(artistId, data);
  return data;
}

export async function fetchClassicalWorkDetail(
  workId: string,
  signal?: AbortSignal
): Promise<ClassicalWorkDetailResponse> {
  const cached = workDetailCache.get(workId);
  if (cached) return cached;
  const data = await fetchClassicalJSON<ClassicalWorkDetailResponse>(
    `/api/v1/classical/works/${encodeURIComponent(workId)}`,
    signal
  );
  workDetailCache.set(workId, data);
  return data;
}

export async function fetchClassicalSearchIndex(
  signal?: AbortSignal
): Promise<ClassicalSearchIndexResponse> {
  if (searchIndexCache.value) return searchIndexCache.value;
  const data = await fetchClassicalJSON<ClassicalSearchIndexResponse>(
    "/api/v1/classical/search-index",
    signal
  );
  searchIndexCache.value = data;
  return data;
}

export const EMPTY_CLASSICAL_SEARCH_INDEX: ClassicalSearchIndexResponse = {
  works: [],
  composers: [],
  performers: [],
  releases: [],
  notes: [],
};
