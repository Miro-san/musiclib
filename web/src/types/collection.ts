export type Format =
  | "LP"
  | "2LP"
  | "CD"
  | "SACD"
  | "Cassette"
  | "Digital"
  | (string & {});
export type CollectionKind = "physical" | "digital";
export type ReleaseStatus = "confirmed" | "pending_confirmation";
export type RepertoireMode = "classical" | "popular";
export type TraceSource = "user_note" | "system_fact" | "pending_import";
export type DataSourceMode = "live" | "synthetic";

export type DigitizationStatus = "not_recorded" | "digitized" | "archived";
export type BackupStatus =
  | "no_files"
  | "single_copy_only"
  | "backed_up_unverified"
  | "verified_backed_up"
  | "attention_required";
export type StorageIndependence =
  | "unknown"
  | "same_physical_alias"
  | "same_filesystem_device"
  | "distinct_device_unconfirmed";

export type AssetFileSetSummary = {
  fileSetId: string;
  copyId: string;
  rootId: string;
  locationName: string;
  locationKind: string;
  role: string;
  relDir: string;
  verifyStatus: string;
  lastVerifiedAt?: string;
  audioFiles: number;
  totalFiles: number;
  totalBytes: number;
};

export type AssetStatus = {
  digitizationStatus: DigitizationStatus;
  backupStatus: BackupStatus;
  consistencyVerified: boolean;
  storageIndependence: StorageIndependence;
  lastVerifiedAt: string | null;
  playable: boolean;
  copyCount: number;
  fileSetCount: number;
  distinctLocations: number;
  verifiedLocations: number;
  fileSets: AssetFileSetSummary[];
};

export type Track = {
  no: number;
  title: string;
  duration: string;
  disc?: number;
  hasLyrics?: boolean;
  releaseId?: string;
};

export type ClassicalMeta = {
  /** Explicit grouping across recordings, never inferred from titles. */
  compositionId?: string;
  composer: string;
  workTitle: string;
  catalogueNo?: string; // 如 BWV 988 / Op. 67
  performer: string; // 独奏、指挥或乐团
  recordingYear?: number;
};

export type Work = {
  id: string;
  repertoire: RepertoireMode;
  title: string;
  artist: string;
  year?: number;
  classical?: ClassicalMeta;
  tracks?: Track[];
};

export type Release = {
  id: string;
  workId: string;
  format: Format;
  label: string;
  catalogNo: string;
  barcode?: string;
  country: string;
  releaseYear?: number;
  status: ReleaseStatus;
  /** 单条已确认的辨版线索（用于 63:88 收藏卡骨架；pending_confirmation 时不伪造） */
  editionCue?: string;
  editionDetail?: string;
  coverUrl?: string;
};

export type Grade = "M" | "NM" | "VG+" | "VG" | "G";

export type Copy = {
  id: string;
  releaseId: string;
  kind: CollectionKind;
  inventoryNo: string;
  /** 仅实体藏品有物理柜位；独立数字版绝不造假柜位或虚拟书脊 */
  location?: { shelf: string; slot?: number };
  /** 实体藏品品相（合成样本拆盘面/封套；真实账本单字符串保留在 conditionText） */
  condition?: { media: Grade; sleeve: Grade };
  conditionText?: string;
  /** 同版复本的简短区分线索（如「首购常用张」「封存备份张」） */
  copyCue?: string;
  acquiredAt?: string;
  source?: string;
  /** 可选本人题签（收藏卡署名；未写则留白） */
  inscription?: string;
  note?: string;
  /** 实体抓轨衍生状态或独立数字规格（合成样本使用） */
  digital?: {
    ripped: boolean;
    codec?: string;
    backedUp: boolean;
    backupTarget?: string;
  };
  /** B2 真实资产与备份状态（来自 Go 只读 API，原样诚实透出） */
  assetStatus?: AssetStatus;
};

export type TraceRecord = {
  id: string;
  copyId: string;
  date: string;
  summary: string;
  source: TraceSource;
};

export type CopyView = {
  copy: Copy;
  release: Release;
  work: Work;
  duplicateCount: number;
  duplicateIndex: number;
};

export type CopyDetail = {
  copy: Copy;
  release: Release;
  work: Work;
  siblingCopies: Copy[];
  otherReleases: Array<{
    release: Release;
    ownedCopies: Copy[];
  }>;
  traces: TraceRecord[];
};

export type DeskSnapshot = {
  isSynthetic: boolean;
  featured: CopyView | null;
  rediscover: CopyView | null;
  rediscoverDismissed: boolean;
  recentTraces: Array<TraceRecord & { copyView: CopyView }>;
  totalCopies: number;
  physicalCount: number;
  digitalCount: number;
  pendingReleasesCount?: number;
};

export type DatasetMode = "standard" | "stress";

// --- Go read-only HTTP API DTOs (/api/v1/*) ---

export type ApiMeta = {
  mode: "live";
  readonly: boolean;
  gallery_writable?: boolean;
  intake_enabled?: boolean;
  intake_queue_configured?: boolean;
  app: string;
  version: string;
  schema_version: number;
};

export type ApiItem = {
  id: string;
  release_id: string;
  kind: CollectionKind;
  status: "active" | "revoked";
  revoked_at?: string;
  acquisition_channel?: string;
  acquired_on?: string;
  price_cents?: number | null;
  currency?: string;
  condition?: string;
  shelf_location?: string;
  notes?: string;
  version: number;
  created_at: string;
  updated_at: string;
};

export type ApiReleaseArtist = {
  artist_id: string;
  position: number;
  role: string;
  credited_name: string;
  canonical_name?: string;
  display_name?: string;
};

export type ApiRelease = {
  id: string;
  title: string;
  label: string;
  catalog_number: string;
  barcode: string;
  release_year: number | null;
  year_precision: string;
  release_date_text: string;
  country: string;
  format: string;
  status: ReleaseStatus;
  notes: string;
  artist_display: string;
  artists: ApiReleaseArtist[];
  version: number;
  created_at: string;
  updated_at: string;
};

export type ApiAssetFileSetSummary = {
  file_set_id: string;
  digital_copy_id: string;
  root_id: string;
  location_name: string;
  location_kind: string;
  role: string;
  rel_dir: string;
  verify_status: string;
  last_verified_at?: string;
  audio_files: number;
  total_files: number;
  total_bytes: number;
};

export type ApiAssetStatus = {
  digitization_status: DigitizationStatus;
  backup_status: BackupStatus;
  consistency_verified: boolean;
  storage_independence: StorageIndependence;
  last_verified_at: string | null;
  playable: boolean;
  copy_count: number;
  file_set_count: number;
  distinct_locations: number;
  verified_locations: number;
  file_sets: ApiAssetFileSetSummary[];
};

export type ApiCopySummary = {
  item: ApiItem;
  release: ApiRelease;
  duplicate_count: number;
  duplicate_index: number;
  asset_status: ApiAssetStatus;
};

export type ApiCopyListResponse = {
  copies: ApiCopySummary[];
  total: number;
};

export type ApiCopyDetailResponse = {
  item: ApiItem;
  release: ApiRelease;
  duplicate_count: number;
  duplicate_index: number;
  sibling_copies: ApiItem[];
  related_releases: Array<{
    release: ApiRelease;
    owned_copies: ApiItem[];
  }>;
  asset_status: ApiAssetStatus;
};

export type ApiStatsResponse = {
  total_items: number;
  physical_items: number;
  digital_items: number;
  total_distinct_releases: number;
  confirmed_releases: number;
  pending_confirmation_releases: number;
};

// --- Go Pop Gallery HTTP API DTOs (/api/v1/pop/*) ---

export type ApiPopTrack = {
  disc_number: number;
  track_number: number;
  title: string;
  duration?: string;
  has_lyrics: boolean;
};

export type ApiPopCreditEntry = {
  role: string;
  value: string;
};

export type ApiPopArchive = {
  tier: "editorial" | "credits" | "minimal";
  credits: ApiPopCreditEntry[];
  liner_notes: string;
  release_status: string;
};

export type ApiPopAlbumRelease = {
  release: ApiRelease;
  copies: ApiCopySummary[];
  tracks: ApiPopTrack[];
  archive: ApiPopArchive;
  archive_source?: string;
  repertoire: string;
  cover_id?: string;
  cover_url?: string;
  dominant_rgb?: string;
};

export type ApiPopAlbum = {
  id: string;
  work_id?: string;
  title: string;
  primary_artist_id?: string;
  artist_display: string;
  release_type?: string;
  first_release_year: number | null;
  first_release_date?: string;
  vinyl_available: boolean;
  studio_catalog_order: number | null;
  cover_id?: string;
  cover_url?: string;
  dominant_rgb?: string;
  archive: ApiPopArchive;
  last_viewed_at: string | null;
  view_count: number;
  copy_count: number;
  release_count: number;
  releases: ApiPopAlbumRelease[];
};

export type ApiPopAlbumsResponse = {
  albums: ApiPopAlbum[];
  total: number;
};

export type ApiPopOnThisDayItem = {
  work_id: string;
  title: string;
  artist_id: string;
  artist_name: string;
  release_year: number;
  first_release_date: string;
  match_precision: "day" | "month";
};

export type ApiPopSetCompletedItem = {
  artist_id: string;
  artist_name: string;
  badge: "studio" | "vinyl" | "lossless";
  celebrated_at: string;
};

export type ApiPopLongUnplayedItem = {
  work_id: string;
  title: string;
  artist_id: string;
  artist_name: string;
  last_viewed_at: string;
  days_unviewed: number;
};

export type ApiPopTodayResponse = {
  on_this_day: ApiPopOnThisDayItem[];
  set_completed: ApiPopSetCompletedItem[];
  long_unplayed: ApiPopLongUnplayedItem[];
};

export type ApiPopArtistWork = {
  work_id: string;
  title: string;
  release_type?: string;
  first_release_year: number | null;
  first_release_date?: string;
  vinyl_available: boolean;
  studio_catalog_order: number | null;
  owned: boolean;
  has_vinyl_copy: boolean;
  lossless_verified: boolean;
  cover_url?: string;
  dominant_rgb?: string;
};

export type ApiPopArtistBadges = {
  studio_owned: number;
  studio_total: number;
  studio_complete: boolean;
  vinyl_owned: number;
  vinyl_total: number;
  vinyl_complete: boolean;
  lossless_verified_count: number;
  lossless_verified: boolean;
};

export type ApiPopWishlistItem = {
  id: string;
  artist_id?: string;
  work_title: string;
  release_year?: number | null;
  release_type: string;
  external_mbid?: string;
  note?: string;
  created_at?: string;
};

export type ApiPopMissingStudioAlbum = {
  title: string;
  first_release_year: number | null;
  mbid: string;
};

export type ApiPopArtist = {
  artist_id: string;
  canonical_name: string;
  display_name: string;
  bio_short?: string;
  hero_image_url?: string;
  studio_total_override: number | null;
  studio_total_source?: "manual" | "musicbrainz" | "";
  badges: ApiPopArtistBadges;
  celebrated_studio_at: string | null;
  celebrated_vinyl_at: string | null;
  celebrated_lossless_at: string | null;
  wishlist: ApiPopWishlistItem[];
  missing_studio_albums?: ApiPopMissingStudioAlbum[];
  works: ApiPopArtistWork[];
};

export type ApiPopArtistsResponse = {
  artists: ApiPopArtist[];
  total: number;
};

export type ApiPopTrackLyrics = {
  id: string;
  release_id: string;
  disc_number: number;
  track_number: number;
  track_title?: string;
  plain_text?: string;
  synced_lrc?: string;
  source: "local_file" | "embedded_tag" | "lrclib" | "manual";
  updated_at: string;
};

export type ApiPopActivity = {
  work_id: string;
  last_viewed_at: string;
  view_count: number;
  updated_at: string;
};

export type ApiPopRecordCelebrationResult = {
  artist_id: string;
  badge: "studio" | "vinyl" | "lossless";
  celebrated_at: string;
  newly_recorded: boolean;
};
