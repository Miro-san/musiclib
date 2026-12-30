import type { StorageLike } from "../../../lib/popStorage.ts";
import type { PcRecordAlbum } from "../types.ts";

const KEY = "musiclib.pc.v4.recent";
const LIMIT = 5;

function currentTab(): StorageLike | null {
  try {
    return typeof window === "undefined" ? null : window.sessionStorage;
  } catch {
    return null;
  }
}

export function readPcViews(storage: StorageLike | null = currentTab()): Record<string, string> {
  try {
    const value = JSON.parse(storage?.getItem(KEY) ?? "{}");
    if (!value || typeof value !== "object" || Array.isArray(value)) return {};
    return Object.fromEntries(
      Object.entries(value).filter((pair): pair is [string, string] =>
        typeof pair[1] === "string" && Number.isFinite(Date.parse(pair[1]))
      )
    );
  } catch {
    return {};
  }
}

// Tab-local live IDs and timestamps only. Never write /pop preferences or the ledger.
export function rememberPcView(
  albumId: string,
  storage: StorageLike | null = currentTab(),
  timestamp = new Date().toISOString()
): void {
  if (!storage) return;
  const previous = Object.entries(readPcViews(storage)).filter(([id]) => id !== albumId);
  const next = Object.fromEntries([[albumId, timestamp], ...previous.slice(0, LIMIT - 1)]);
  try {
    storage.setItem(KEY, JSON.stringify(next));
  } catch {
    // The in-memory list still works in private mode.
  }
}

export function recentAlbumIds(albums: readonly PcRecordAlbum[]): string[] {
  return albums
    .filter((a) => a.lastViewedAt)
    .sort((a, b) => Date.parse(b.lastViewedAt!) - Date.parse(a.lastViewedAt!))
    .slice(0, LIMIT)
    .map((a) => a.id);
}
