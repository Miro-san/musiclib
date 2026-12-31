export type GalleryHall = "record" | "classical";
export type PcThemePreset = "purple-ink" | "warm-gallery" | "warm-charcoal";
export type PcMediaFormat = "Vinyl" | "CD" | "Cassette" | "Digital";
export type PcSortMode = "added" | "artist" | "decade";
export type PcSyntheticTier = "visual-12" | "scale-320";

export type PcViewRoute =
  | { type: "wall" }
  | { type: "artist"; artistId?: string; name: string; activeAlbumId?: string }
  | { type: "label"; name: string; activeAlbumId?: string }
  | {
      type: "detail";
      albumId: string;
      highlightCopyId?: string;
      revealRipCopyId?: string;
    }
  | { type: "classical-composer"; artistId: string }
  | {
      type: "classical-work";
      workId: string;
      expandRecordingId?: string;
      highlightReleaseId?: string;
      highlightNonce?: number;
    };

export type PcScopeFilters = {
  media: PcMediaFormat[];
  decade: string | null; // "2020s".."1950s" | "缺年份" | null
};

export type PcPreFilterSnapshot = {
  sort: PcSortMode;
  scrollY: number;
  selectedAlbumId: string | null;
};

export type GalleryHistoryEntry = {
  token: string;
  hall: GalleryHall;
  label: string;
  route: PcViewRoute;
  scrollY: number;
  selectedAlbumId: string | null;
  highlightedCopyId: string | null;
  sort: PcSortMode;
  filters: PcScopeFilters;
  preFilterSnapshot: PcPreFilterSnapshot | null;
  focusSelector: string | null;
};

export type PcRecordTrack = {
  releaseId: string;
  discNumber: number;
  trackNumber: number;
  title: string;
  duration?: string;
  hasLyrics: boolean;
};

export type PcCreditEntry = {
  role: string;
  value: string;
};

export type PcReleaseArchive = {
  releaseId: string;
  edition: string;
  label?: string;
  catalogCode?: string;
  barcode?: string;
  releaseDateText?: string;
  releaseYear?: number;
  country?: string;
  format?: string;
  notes?: string;
  releaseStatus: "confirmed" | "pending_confirmation";
  credits: PcCreditEntry[];
  linerNotes?: string;
  archiveSource?: string;
  tracks: PcRecordTrack[];
};

export type PcDetailOverlayState = {
  albumId: string;
  highlightCopyId?: string;
  revealRipCopyId?: string;
  revealRipNonce?: number;
  openedFromDeepLink?: boolean;
};

export type PcRecordCopy = {
  copyId: string;
  releaseId: string;
  inventoryNo: string;
  kind: "physical" | "digital";
  medium: PcMediaFormat | null;
  rawFormat?: string;
  indexLabel: string;
  /** Only populated when authoritative data provides a role; never fabricated in live mode. */
  role?: string;
  edition: string;
  label?: string;
  catalogCode?: string;
  catalogDisplay: string;
  barcode?: string;
  releaseDateText?: string;
  country?: string;
  releaseNotes?: string;
  releaseYear?: number;
  releaseStatus: "confirmed" | "pending_confirmation";
  conditionText?: string;
  shelfLocation?: string;
  selfDeclaredText?: string;
  acquiredAt?: string;
  acquisitionChannel?: string;
  createdAt?: string;
  note?: string;
  attachedRipLabel?: string;
  /** Live mode populates from asset_status.file_sets[].rel_dir; synthetic may include track paths. */
  ripPaths: string[];
  playable: boolean;
  scanStatusText?: string;
};

export type PcRecordAlbum = {
  id: string;
  workId?: string;
  title: string;
  artistId?: string;
  artist: string;
  artistSortKey: string;
  artistGroup: string; // "A".."Z" | "#"
  aliases: string[];
  initials: string;
  year: number | null;
  decade: string; // "1950s".."2020s" | "缺年份"
  label: string;
  addedSortKey: string; // acquired_on || created_at
  lastViewedAt?: string;
  factLabel?: string;
  coverUrl?: string;
  dominantRgb?: [number, number, number];
  placeholderTone: string;
  albumNote?: string;
  copies: PcRecordCopy[];
  releases: PcReleaseArchive[];
  credits: PcCreditEntry[];
  tracks: PcRecordTrack[];
  mediaSet: ReadonlySet<PcMediaFormat>;
};

export type CmdkResultItem = {
  id: string;
  title: string;
  subtitle?: string;
  monoSubtitle?: boolean;
  rightMeta?: string;
  coverUrl?: string;
  placeholderTone?: string;
  actionLabel: string;
  onSelect: () => void;
};

export type CmdkSectionDefinition<TCtx = unknown> = {
  id: string;
  hall: GalleryHall | "global";
  title: string;
  priority: number;
  /** null means uncapped (e.g. exact catalog number match). */
  maxVisible: number | null;
  when?: (query: string, ctx: TCtx) => boolean;
  resolve: (query: string, ctx: TCtx) => CmdkResultItem[];
};
