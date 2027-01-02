import type { ApiCopySummary, ApiPopAlbum } from "../types/collection";

export type CopyOwnershipKind =
  | "physical_pending_rip"
  | "physical_playable"
  | "digital_playable"
  | "digital_unlinked";

export interface CopyOwnershipBadge {
  kind: CopyOwnershipKind;
  label: string;
  playable: boolean;
  dotStatus: "verified" | "unverified" | "none";
}

export interface AlbumHeaderOwnershipStatus {
  label: string;
  dotStatus: "verified" | "unverified" | "none";
  tone: "pending" | "playable" | "mixed";
}

/**
 * Computes a truthful, non-misleading status badge for a single collection copy.
 * Unripped physical discs never show a playable dot.
 */
export function getCopyOwnershipBadge(copy: ApiCopySummary): CopyOwnershipBadge {
  const st = copy.asset_status;
  const playable = Boolean(st?.playable);
  const verified = Boolean(st?.consistency_verified);

  if (copy.item.kind === "physical") {
    if (!playable) {
      return {
        kind: "physical_pending_rip",
        label: "实体已登记 · 待抓轨",
        playable: false,
        dotStatus: "none",
      };
    }
    return {
      kind: "physical_playable",
      label: "实体 + 已抓轨可播",
      playable: true,
      dotStatus: verified ? "verified" : "unverified",
    };
  }

  if (playable) {
    return {
      kind: "digital_playable",
      label: verified ? "数字可播 · 已核验" : "数字可播 · 待核验",
      playable: true,
      dotStatus: verified ? "verified" : "unverified",
    };
  }
  return {
    kind: "digital_unlinked",
    label: "数字已登记 · 待挂接文件",
    playable: false,
    dotStatus: "none",
  };
}

/**
 * Returns true when any active copy across the album's releases is a physical
 * disc that has not yet been ripped to a playable digital asset.
 */
export function isAlbumPendingRip(album: ApiPopAlbum): boolean {
  for (const rel of album.releases ?? []) {
    for (const c of rel.copies ?? []) {
      if (getCopyOwnershipBadge(c).kind === "physical_pending_rip") {
        return true;
      }
    }
  }
  return false;
}

/**
 * Aggregates ownership and playability across all releases/copies of a pop album
 * for the frozen detail header. Handles pure physical pending-rip, physical+ripped,
 * digital-only, and mixed multi-release albums accurately.
 */
export function getAlbumHeaderOwnershipStatus(
  album: ApiPopAlbum
): AlbumHeaderOwnershipStatus {
  const allCopies: ApiCopySummary[] = [];
  for (const rel of album.releases ?? []) {
    for (const c of rel.copies ?? []) {
      allCopies.push(c);
    }
  }

  // Fallback for synthetic fixtures without per-copy entries.
  if (allCopies.length === 0) {
    return {
      label: "仅实体",
      dotStatus: "none",
      tone: "pending",
    };
  }

  let hasPhysPending = false;
  let hasPhysPlayable = false;
  let hasDigPlayable = false;
  let hasDigUnlinked = false;
  let anyPlayableVerified = false;

  for (const c of allCopies) {
    const badge = getCopyOwnershipBadge(c);
    if (badge.dotStatus === "verified") {
      anyPlayableVerified = true;
    }
    switch (badge.kind) {
      case "physical_pending_rip":
        hasPhysPending = true;
        break;
      case "physical_playable":
        hasPhysPlayable = true;
        break;
      case "digital_playable":
        hasDigPlayable = true;
        break;
      case "digital_unlinked":
        hasDigUnlinked = true;
        break;
    }
  }

  const bestDot: "verified" | "unverified" = anyPlayableVerified ? "verified" : "unverified";

  if (hasPhysPlayable) {
    return {
      label: hasPhysPending ? "实体 + 已抓轨可播（另有待抓轨）" : "实体 + 已抓轨可播",
      dotStatus: bestDot,
      tone: "playable",
    };
  }

  if (hasPhysPending && hasDigPlayable) {
    return {
      label: "数字可播 · 实体待抓轨",
      dotStatus: bestDot,
      tone: "mixed",
    };
  }

  if (hasPhysPending) {
    return {
      label: "实体已登记 · 待抓轨",
      dotStatus: "none",
      tone: "pending",
    };
  }

  if (hasDigPlayable) {
    return {
      label: anyPlayableVerified ? "数字已核验" : "数字待核验",
      dotStatus: bestDot,
      tone: "playable",
    };
  }

  if (hasDigUnlinked) {
    return {
      label: "数字已登记 · 待挂接文件",
      dotStatus: "none",
      tone: "pending",
    };
  }

  return {
    label: "仅实体",
    dotStatus: "none",
    tone: "pending",
  };
}
