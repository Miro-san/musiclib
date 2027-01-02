export interface ArtistNameLike {
  display_name?: string | null;
  canonical_name?: string | null;
}

export interface PopArtistBadgeLike {
  studio_owned?: number;
  studio_total?: number;
  studio_complete?: boolean;
}

export interface PopArtistWorkLike {
  owned?: boolean;
  cover_url?: string | null;
}

export interface PopAlbumCoverLike {
  primary_artist_id?: string | null;
  cover_url?: string | null;
}

export function resolveDisplayName(
  displayName: string | null | undefined,
  canonicalName: string | null | undefined,
  fallback = "未知艺人"
): string {
  const disp = (displayName ?? "").trim();
  if (disp) return disp;
  const canon = (canonicalName ?? "").trim();
  if (canon) return canon;
  return fallback;
}

export function getPopArtistOwnedCount(works: ReadonlyArray<PopArtistWorkLike> | undefined): number {
  if (!works || works.length === 0) return 0;
  const owned = works.filter((w) => w.owned).length;
  return owned > 0 ? owned : works.length;
}

export function formatPopArtistCardCount(artist: {
  badges?: PopArtistBadgeLike | null;
  works?: ReadonlyArray<PopArtistWorkLike>;
}): { text: string; studioComplete: boolean } {
  const studioTotal = artist.badges?.studio_total ?? 0;
  if (studioTotal > 0) {
    const studioOwned = artist.badges?.studio_owned ?? 0;
    return {
      text: `已收 ${studioOwned}/${studioTotal}`,
      studioComplete: Boolean(artist.badges?.studio_complete),
    };
  }
  const ownedCount = getPopArtistOwnedCount(artist.works);
  return {
    text: `${ownedCount} 专辑`,
    studioComplete: false,
  };
}

export function formatPopArtistDetailSubtitle(artist: {
  badges?: PopArtistBadgeLike | null;
  works?: ReadonlyArray<PopArtistWorkLike>;
}): string {
  const studioTotal = artist.badges?.studio_total ?? 0;
  if (studioTotal > 0) {
    const studioOwned = artist.badges?.studio_owned ?? 0;
    return `已收 ${studioOwned} / ${studioTotal} 张录音室专辑${
      artist.badges?.studio_complete ? " · ◎ 全集已齐" : ""
    }`;
  }
  const ownedCount = getPopArtistOwnedCount(artist.works);
  return `馆藏 ${ownedCount} 张专辑`;
}

export function resolvePopArtistCoverUrl(
  artist: {
    artist_id: string;
    hero_image_url?: string | null;
    works?: ReadonlyArray<PopArtistWorkLike>;
  },
  albums?: ReadonlyArray<PopAlbumCoverLike>
): string | null {
  const hero = (artist.hero_image_url ?? "").trim();
  if (hero) return hero;

  if (artist.works && artist.works.length > 0) {
    const ownedCover = artist.works.find((w) => w.owned && (w.cover_url ?? "").trim());
    if (ownedCover?.cover_url) return ownedCover.cover_url.trim();
    const anyCover = artist.works.find((w) => (w.cover_url ?? "").trim());
    if (anyCover?.cover_url) return anyCover.cover_url.trim();
  }

  if (albums && albums.length > 0) {
    const matched = albums.find(
      (a) => a.primary_artist_id === artist.artist_id && (a.cover_url ?? "").trim()
    );
    if (matched?.cover_url) return matched.cover_url.trim();
  }

  return null;
}
