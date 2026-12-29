import { collectionApi } from "./collectionApi.ts";
import {
  loadPopPersistence,
  makeArtistAlbumKey,
  saveCelebratedArtist,
  saveLastViewed,
  saveWishlist,
  type StorageLike,
} from "../lib/popStorage.ts";
import type {
  ApiMeta,
  ApiPopActivity,
  ApiPopAlbumsResponse,
  ApiPopArtist,
  ApiPopArtistsResponse,
  ApiPopRecordCelebrationResult,
  ApiPopTodayResponse,
  ApiPopTrackLyrics,
  ApiPopWishlistItem,
  DataSourceMode,
} from "../types/collection";

type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

export class PopApiHttpError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "PopApiHttpError";
    this.status = status;
  }
}

export type PopWishlistWriteInput = {
  id?: string;
  artist_id?: string;
  work_title: string;
  release_year?: number | null;
  release_type?: string;
  external_mbid?: string;
  note?: string;
  /** Optional local fallback key (<artist>::<title>). */
  artist_name?: string;
};

export function createPopGalleryApi(deps?: {
  fetchImpl?: FetchLike;
  getDataSource?: () => DataSourceMode;
  getBackendMeta?: () => ApiMeta | null;
  storage?: StorageLike | null;
}) {
  const getFetch = (): FetchLike | undefined => {
    if (deps?.fetchImpl) return deps.fetchImpl;
    if (typeof globalThis.fetch === "function") {
      return (input, init) => globalThis.fetch(input, init);
    }
    return undefined;
  };

  const getSource = (): DataSourceMode =>
    deps?.getDataSource ? deps.getDataSource() : collectionApi.getDataSource();

  const getMeta = (): ApiMeta | null =>
    deps?.getBackendMeta ? deps.getBackendMeta() : collectionApi.getBackendMeta();

  const storageArg = (): StorageLike | null | undefined => deps?.storage;

  function canWriteRemote(): boolean {
    return getSource() === "live" && getMeta()?.gallery_writable === true;
  }

  async function requestJSON<T>(
    url: string,
    init?: RequestInit
  ): Promise<T> {
    const f = getFetch();
    if (!f) {
      throw new PopApiHttpError(0, "fetch unavailable");
    }
    const headers: Record<string, string> = {
      Accept: "application/json",
    };
    if (init?.body !== undefined) {
      headers["Content-Type"] = "application/json";
    }
    const res = await f(url, {
      ...init,
      headers: {
        ...headers,
        ...(init?.headers as Record<string, string> | undefined),
      },
    });
    if (!res.ok) {
      throw new PopApiHttpError(res.status, `HTTP ${res.status} for ${url}`);
    }
    return (await res.json()) as T;
  }

  return {
    isRemoteWritable(): boolean {
      return canWriteRemote();
    },

    // --- Read endpoints ---

    async fetchPopAlbums(): Promise<ApiPopAlbumsResponse> {
      return requestJSON<ApiPopAlbumsResponse>("/api/v1/pop/albums", {
        method: "GET",
      });
    },

    async fetchPopToday(): Promise<ApiPopTodayResponse> {
      return requestJSON<ApiPopTodayResponse>("/api/v1/pop/today", {
        method: "GET",
      });
    },

    async fetchPopArtists(): Promise<ApiPopArtistsResponse> {
      return requestJSON<ApiPopArtistsResponse>("/api/v1/pop/artists", {
        method: "GET",
      });
    },

    async fetchPopArtist(id: string): Promise<ApiPopArtist | null> {
      try {
        return await requestJSON<ApiPopArtist>(
          `/api/v1/pop/artists/${encodeURIComponent(id)}`,
          { method: "GET" }
        );
      } catch (err) {
        if (err instanceof PopApiHttpError && err.status === 404) {
          return null;
        }
        throw err;
      }
    },

    async fetchPopLyrics(
      releaseId: string,
      disc = 1,
      track: number
    ): Promise<ApiPopTrackLyrics | null> {
      const qs = new URLSearchParams({
        release_id: releaseId,
        disc: String(disc),
        track: String(track),
      });
      try {
        return await requestJSON<ApiPopTrackLyrics>(
          `/api/v1/pop/lyrics?${qs.toString()}`,
          { method: "GET" }
        );
      } catch (err) {
        if (err instanceof PopApiHttpError && err.status === 404) {
          return null;
        }
        throw err;
      }
    },

    // --- Write endpoints (strictly gated on live && gallery_writable === true) ---

    async recordPopView(workId: string): Promise<{
      source: "remote" | "local";
      lastViewedAt: string;
      viewCount?: number;
    }> {
      const nowIso = new Date().toISOString();
      const canRemote =
        canWriteRemote() && workId.trim() !== "" && !workId.startsWith("release:");

      if (canRemote) {
        const res = await requestJSON<ApiPopActivity>("/api/v1/pop/views", {
          method: "POST",
          body: JSON.stringify({ work_id: workId }),
        });
        return {
          source: "remote",
          lastViewedAt: res.last_viewed_at,
          viewCount: res.view_count,
        };
      }

      const prev = loadPopPersistence(storageArg()).lastViewed;
      saveLastViewed({ ...prev, [workId]: nowIso }, storageArg());
      return { source: "local", lastViewedAt: nowIso };
    },

    async upsertPopWishlist(item: PopWishlistWriteInput): Promise<{
      source: "remote" | "local";
      item: ApiPopWishlistItem;
    }> {
      if (canWriteRemote()) {
        const saved = await requestJSON<ApiPopWishlistItem>(
          "/api/v1/pop/wishlist",
          {
            method: "PUT",
            body: JSON.stringify({
              id: item.id ?? "",
              artist_id: item.artist_id ?? "",
              work_title: item.work_title,
              release_year: item.release_year ?? null,
              release_type: item.release_type ?? "studio",
              external_mbid: item.external_mbid ?? "",
              note: item.note ?? "",
            }),
          }
        );
        return { source: "remote", item: saved };
      }

      const artistKey = item.artist_name || item.artist_id || "";
      const key = makeArtistAlbumKey(artistKey, item.work_title);
      const prev = loadPopPersistence(storageArg()).wishlist;
      saveWishlist({ ...prev, [key]: true }, storageArg());
      return {
        source: "local",
        item: {
          id: item.id || key,
          artist_id: item.artist_id,
          work_title: item.work_title,
          release_year: item.release_year ?? null,
          release_type: item.release_type ?? "studio",
          external_mbid: item.external_mbid,
          note: item.note,
        },
      };
    },

    async deletePopWishlist(
      id: string,
      fallbackKey?: string
    ): Promise<{ source: "remote" | "local"; deleted: boolean }> {
      if (canWriteRemote()) {
        await requestJSON<{ deleted: boolean; id: string }>(
          `/api/v1/pop/wishlist/${encodeURIComponent(id)}`,
          { method: "DELETE" }
        );
        return { source: "remote", deleted: true };
      }

      const prev = loadPopPersistence(storageArg()).wishlist;
      const next = { ...prev };
      delete next[fallbackKey ?? id];
      saveWishlist(next, storageArg());
      return { source: "local", deleted: true };
    },

    async recordPopCelebration(
      artistId: string,
      badge: "studio" | "vinyl" | "lossless",
      fallbackArtistKey?: string
    ): Promise<{
      source: "remote" | "local";
      result: ApiPopRecordCelebrationResult;
    }> {
      if (canWriteRemote()) {
        const result = await requestJSON<ApiPopRecordCelebrationResult>(
          "/api/v1/pop/celebrations",
          {
            method: "POST",
            body: JSON.stringify({ artist_id: artistId, badge }),
          }
        );
        return { source: "remote", result };
      }

      const key = fallbackArtistKey || artistId;
      const prev = loadPopPersistence(storageArg()).celebrated;
      const existing = prev[key];
      if (existing) {
        return {
          source: "local",
          result: {
            artist_id: artistId,
            badge,
            celebrated_at: existing,
            newly_recorded: false,
          },
        };
      }
      const nowIso = new Date().toISOString();
      saveCelebratedArtist({ ...prev, [key]: nowIso }, storageArg());
      return {
        source: "local",
        result: {
          artist_id: artistId,
          badge,
          celebrated_at: nowIso,
          newly_recorded: true,
        },
      };
    },
  };
}

export const popGalleryApi = createPopGalleryApi();

export const fetchPopAlbums = () => popGalleryApi.fetchPopAlbums();
export const fetchPopToday = () => popGalleryApi.fetchPopToday();
export const fetchPopArtists = () => popGalleryApi.fetchPopArtists();
export const fetchPopArtist = (id: string) => popGalleryApi.fetchPopArtist(id);
export const fetchPopLyrics = (releaseId: string, disc: number, track: number) =>
  popGalleryApi.fetchPopLyrics(releaseId, disc, track);
export const recordPopView = (workId: string) => popGalleryApi.recordPopView(workId);
export const upsertPopWishlist = (item: PopWishlistWriteInput) =>
  popGalleryApi.upsertPopWishlist(item);
export const deletePopWishlist = (id: string, fallbackKey?: string) =>
  popGalleryApi.deletePopWishlist(id, fallbackKey);
export const recordPopCelebration = (
  artistId: string,
  badge: "studio" | "vinyl" | "lossless",
  fallbackArtistKey?: string
) => popGalleryApi.recordPopCelebration(artistId, badge, fallbackArtistKey);
