import type {
  ApiMeta,
  ApiPopAlbum,
  ApiPopArtist,
  ApiPopMissingStudioAlbum,
  ApiPopTodayResponse,
  ApiPopTrackLyrics,
  DataSourceMode,
} from "../types/collection";
import type {
  ClassicalComposerSummary,
  ClassicalComposerWorksResponse,
  ClassicalComposersResponse,
  ClassicalPerformer,
  ClassicalRecording,
  ClassicalRecordingRelease,
  ClassicalUncataloguedReleaseDTO,
  ClassicalWorkDetailResponse,
  PerformerRole,
} from "../classical/api-types";

export type MobileTheme = "day" | "night";
export type MobileViewId = "lobby" | "pop" | "classical";
export type PopTabIndex = 0 | 1 | 2 | 3; // 0: 专辑, 1: 艺人, 2: 年代, 3: 近期
export type ClassicalTabIndex = 0 | 1 | 2 | 3; // 0: 作品, 1: 作曲家, 2: 指挥/演奏, 3: 近期

export interface MobilePalette {
  bg: string;
  shellBg: string;
  silk1: string;
  silk2: string;
  scrimBottom: string;
  accent: string;
  accentSoft: string;
  accentGlow: string;
  heroGrad: string;
}

export interface AdaptivePalettePair {
  day: MobilePalette;
  night: MobilePalette;
}

// ── Classical V5.3 Backend DTOs (P0-1 & P0-2) ───────────────────────────────

export interface ClassicalRepresentativeRecordingDTO {
  recording_id: string;
  performers: ClassicalPerformer[];
  recording_year_start: number | null;
  recording_date_text: string | null;
  label: string | null;
  is_live: boolean;
}

export interface ClassicalWorkSummaryDTO {
  work_id: string;
  composer_artist_id: string;
  composer_display_name: string;
  composer_canonical_name: string;
  era: string | null;
  title: string;
  original_title: string | null;
  nickname: string | null;
  catalogue_system: string | null;
  catalogue_number: string | null;
  work_form: string | null;
  key_signature: string | null;
  composition_year_text: string | null;
  recording_count: number;
  has_live: boolean;
  has_excerpt_only: boolean;
  cover_url: string | null;
  representative_recording: ClassicalRepresentativeRecordingDTO | null;
}

export interface ClassicalWorksResponse {
  works: ClassicalWorkSummaryDTO[];
  total: number;
}

export interface ClassicalPerformerSummaryDTO {
  performer_key: string;
  artist_id: string | null;
  name: string;
  roles: string[];
  recording_count: number;
  work_count: number;
  release_count: number;
  box_set_count: number;
  hero_image_url: string | null;
}

export interface ClassicalPerformersResponse {
  performers: ClassicalPerformerSummaryDTO[];
  total: number;
}

export interface ClassicalPerformerReleaseDTO {
  release_id: string;
  title: string;
  label: string | null;
  catalog_number: string | null;
  release_year: number | null;
  format: string | null;
  is_box_set: boolean;
  disc_count: number | null;
  cover_url: string | null;
}

export interface ClassicalPerformerRecordingDTO {
  recording_id: string;
  work_id: string;
  work_title: string;
  work_original_title: string | null;
  composer_artist_id: string;
  composer_display_name: string;
  catalogue_system: string | null;
  catalogue_number: string | null;
  performer_roles: string[];
  performers: ClassicalPerformer[];
  recording_year_start: number | null;
  recording_date_text: string | null;
  recording_venue: string | null;
  audio_channel: string;
  is_live: boolean;
  is_excerpt: boolean;
  cover_url: string | null;
  releases: ClassicalPerformerReleaseDTO[];
}

export interface ClassicalUncataloguedResponse {
  uncatalogued_releases: ClassicalUncataloguedReleaseDTO[];
  total: number;
}

export interface ClassicalPerformerDetailResponse {
  performer: ClassicalPerformerSummaryDTO;
  recordings: ClassicalPerformerRecordingDTO[];
}

// ── Unified Search DTO (/api/v1/search) ─────────────────────────────────────

export interface SearchHitDTO {
  id: string;
  group: "works" | "albums" | "people" | "catalogs" | string;
  repertoire: "classical" | "pop" | "popular" | "mixed" | string;
  title: string;
  subtitle?: string;
  matched_field: string;
  cover_url: string | null;
  nav: Record<string, string>;
}

export interface SearchResponseDTO {
  query: string;
  mode: string;
  limit: number;
  works: SearchHitDTO[];
  albums: SearchHitDTO[];
  people: SearchHitDTO[];
  catalogs: SearchHitDTO[];
}

export interface MobileTrackLyricTranslationDTO {
  id?: string;
  target_lang: string;
  source_lang?: string;
  plain_text?: string;
  synced_lrc?: string;
  provider?: string;
}

export type MobileTrackLyricsDTO = ApiPopTrackLyrics & {
  translations?: MobileTrackLyricTranslationDTO[];
};

// ── Physical Intake DTOs (/api/v1/intake/*) ─────────────────────────────────

export interface IntakeSearchCandidate {
  provider: string;
  artist: string;
  title: string;
  release_year?: number | null;
  label?: string;
  catalog_no?: string;
  barcode?: string;
  country?: string;
  format?: string;
  discogs_release_id?: number;
  discogs_master_id?: number;
  mbid?: string;
  discogs_cover_url?: string;
}

export interface IntakeSearchResponse {
  candidates?: IntakeSearchCandidate[];
  page?: number;
  pages?: number;
  warnings?: string[];
}

export interface IntakePreviewBatchItem {
  index: number;
  status: string;
  preview?: {
    status: string;
    replayed?: boolean;
    conflict_kind?: string;
    recommended_resolution?: string;
    warnings?: string[];
    matched_release_id?: string;
    matched_artist_id?: string;
  };
  error?: {
    code?: string;
    message?: string;
  };
}

export interface IntakePreviewResponse {
  status?: string;
  replayed?: boolean;
  conflict_kind?: string;
  warnings?: string[];
  reasons?: string[];
  matched_release_id?: string;
  matched_artist_id?: string;
  duplicate_copies?: number;
  items?: IntakePreviewBatchItem[];
  total?: number;
}

export interface IntakeCommitResponse {
  status?: string;
  replayed?: boolean | number;
  release_id?: string;
  item_id?: string;
  total?: number;
  committed?: number;
  blocked?: number;
  failed?: number;
}

export interface IntakePullPreviewItem {
  index: number;
  idempotency_key?: string;
  artist?: string;
  title?: string;
  format?: string;
  release_year?: number | null;
  label?: string;
  catalog_no?: string;
  status: string;
  replayed?: boolean;
  preview?: {
    status: string;
    replayed?: boolean;
    conflict_kind?: string;
    recommended_resolution?: string;
    warnings?: string[];
  };
  error?: {
    code?: string;
    message?: string;
  };
}

export interface IntakePullPreviewResponse {
  total: number;
  will_add: number;
  ready: number;
  replayed: number;
  needs_decision: number;
  blocked: number;
  failed: number;
  linked_existing_work?: number;
  items: IntakePullPreviewItem[];
}

export interface IntakePullCommitItem {
  index: number;
  idempotency_key?: string;
  artist?: string;
  title?: string;
  status: string;
  error?: {
    code?: string;
    message?: string;
  };
}

export interface IntakePullCommitResponse {
  total: number;
  committed: number;
  replayed: number;
  blocked: number;
  failed: number;
  acked: number;
  ack_warning?: string;
  results: IntakePullCommitItem[];
}

// ── Unified Navigation Stack ────────────────────────────────────────────────

export type NavEntryType =
  | "pop-album"
  | "pop-artist"
  | "classical-work"
  | "classical-composer"
  | "classical-performer";

export interface NavEntry {
  navId: number;
  type: NavEntryType;
  id: string;
  scrollY?: number;
}

export interface NavigationState {
  stack: NavEntry[];
  nextNavId: number;
}

// ── Lobby Today Curation ────────────────────────────────────────────────────

export interface TodayCurationCard {
  id: string;
  kind: "on_this_day" | "long_unplayed" | "set_completed" | "classical_pick";
  hall: "pop" | "classical";
  tag: string;
  title: string;
  subtitle: string;
  meta: string;
  year?: string;
  label?: string;
  formatSummary?: string;
  acquiredText?: string;
  digitalStatus?: "verified" | "unverified" | "none";
  blurb?: string;
  coverUrl: string | null;
  dominantRgb: string | null;
  targetType: NavEntryType;
  targetId: string;
}

export interface MobileAppProps {
  dataSource: DataSourceMode;
  backendMeta: (ApiMeta & { intake_enabled?: boolean; intake_queue_configured?: boolean }) | null;
  onDataSourceChange?: (next: DataSourceMode) => void;
  onRetryBackend?: () => Promise<boolean>;
}

export type {
  ApiMeta,
  ApiPopAlbum,
  ApiPopArtist,
  ApiPopMissingStudioAlbum,
  ApiPopTodayResponse,
  ApiPopTrackLyrics,
  ClassicalComposerSummary,
  ClassicalComposerWorksResponse,
  ClassicalComposersResponse,
  ClassicalPerformer,
  ClassicalRecording,
  ClassicalRecordingRelease,
  ClassicalUncataloguedReleaseDTO,
  ClassicalWorkDetailResponse,
  DataSourceMode,
  PerformerRole,
};
