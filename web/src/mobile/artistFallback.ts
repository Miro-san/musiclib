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

const SEARCH_ROLE_LABELS: Record<string, string> = {
  main: "主艺人",
  featured: "客座艺人",
  producer: "制作人",
  composer: "作曲家",
  conductor: "指挥",
  orchestra: "管弦乐团",
  ensemble: "室内乐团",
  soloist: "独奏",
  vocalist: "声乐",
  chorus: "合唱团",
  choir: "合唱团",
  pianist: "钢琴",
  violinist: "小提琴",
  cellist: "大提琴",
  baroque: "巴洛克",
  classical: "古典时期",
  romantic: "浪漫时期",
  impressionist: "印象派",
  modern: "现当代",
  renaissance: "文艺复兴",
  early: "早期音乐",
  other: "其他",
};

const CREDIT_ROLE_LABELS: Record<string, string> = {
  ...SEARCH_ROLE_LABELS,
  arranger: "编曲",
  lyricist: "作词",
  engineer: "录音师",
  recording: "录音",
  mixing: "混音",
  mastering: "母带",
  vocals: "人声",
  guitar: "吉他",
  bass: "贝斯",
  drums: "鼓",
  piano: "钢琴",
  strings: "弦乐",
  artwork: "封面设计",
  photography: "摄影",
};

export function formatSearchRoleToken(token: string): string {
  const trimmed = token.trim();
  if (!trimmed) return "";
  return SEARCH_ROLE_LABELS[trimmed.toLowerCase()] ?? trimmed;
}

export function formatSearchHitSubtitle(hit: {
  group?: string;
  subtitle?: string | null;
}): string {
  const raw = (hit.subtitle ?? "").trim();
  if (!raw) return "";
  if (hit.group !== "people") return raw;

  const segments = raw
    .split("·")
    .map((seg) => seg.trim())
    .filter(Boolean)
    .map((seg) => {
      const seen = new Set<string>();
      const tokens = seg
        .split("/")
        .map((t) => formatSearchRoleToken(t))
        .filter((t) => {
          if (!t || seen.has(t)) return false;
          seen.add(t);
          return true;
        });
      return tokens.join(" / ");
    })
    .filter(Boolean);

  return segments.join(" · ");
}

export function formatCreditRole(role: string): string {
  const trimmed = role.trim();
  if (!trimmed) return "";
  return CREDIT_ROLE_LABELS[trimmed.toLowerCase()] ?? trimmed;
}
