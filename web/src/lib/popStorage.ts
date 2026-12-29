/**
 * 流行馆本地持久化（localStorage 安全封装，仅保存视图层偏好与合成演示状态，绝不写入内核账本）。
 */

export type StorageLike = {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
};

const KEY_LAST_VIEWED = "musiclib.pop.v3.lastViewed";
const KEY_WISHLIST = "musiclib.pop.v3.wishlist";
const KEY_SYNTHETIC_COMPLETED = "musiclib.pop.v3.syntheticCompleted";
const KEY_CELEBRATED = "musiclib.pop.v3.celebrated";

export type PopPersistenceState = {
  lastViewed: Record<string, string>;
  wishlist: Record<string, boolean>;
  syntheticCompleted: Record<string, boolean>;
  celebrated: Record<string, string>;
};

function getDefaultStorage(): StorageLike | null {
  if (typeof window === "undefined") return null;
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

function readJsonRecord<T>(storage: StorageLike | null, key: string): Record<string, T> {
  if (!storage) return {};
  try {
    const raw = storage.getItem(key);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as Record<string, T>;
    }
    return {};
  } catch {
    return {};
  }
}

function writeJsonRecord<T>(
  storage: StorageLike | null,
  key: string,
  value: Record<string, T>
): void {
  if (!storage) return;
  try {
    storage.setItem(key, JSON.stringify(value));
  } catch {
    // ignore quota or privacy mode errors
  }
}

export function makeArtistAlbumKey(artist: string, title: string): string {
  return `${artist}::${title}`;
}

export function loadPopPersistence(
  storage: StorageLike | null = getDefaultStorage()
): PopPersistenceState {
  return {
    lastViewed: readJsonRecord<string>(storage, KEY_LAST_VIEWED),
    wishlist: readJsonRecord<boolean>(storage, KEY_WISHLIST),
    syntheticCompleted: readJsonRecord<boolean>(storage, KEY_SYNTHETIC_COMPLETED),
    celebrated: readJsonRecord<string>(storage, KEY_CELEBRATED),
  };
}

export function saveLastViewed(
  lastViewed: Record<string, string>,
  storage: StorageLike | null = getDefaultStorage()
): void {
  writeJsonRecord(storage, KEY_LAST_VIEWED, lastViewed);
}

export function saveWishlist(
  wishlist: Record<string, boolean>,
  storage: StorageLike | null = getDefaultStorage()
): void {
  writeJsonRecord(storage, KEY_WISHLIST, wishlist);
}

export function saveSyntheticCompleted(
  syntheticCompleted: Record<string, boolean>,
  storage: StorageLike | null = getDefaultStorage()
): void {
  writeJsonRecord(storage, KEY_SYNTHETIC_COMPLETED, syntheticCompleted);
}

export function saveCelebratedArtist(
  celebrated: Record<string, string>,
  storage: StorageLike | null = getDefaultStorage()
): void {
  writeJsonRecord(storage, KEY_CELEBRATED, celebrated);
}
