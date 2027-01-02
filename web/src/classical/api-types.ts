/**
 * MusicLib Classical Hall — Read-Only API TypeScript Contract (V3.2 Frozen)
 *
 * Single Source of Truth: MusicLib_Classical_Hall_Contract_V3.2.md (§3.2, §3.3)
 * Rules:
 *   - All field names strictly use snake_case matching the backend DTOs 1:1.
 *   - All nullable scalars are explicitly typed `T | null` (never optional `?`).
 *   - All array fields are typed `T[]` (never `null`).
 *   - P1 and P2 MUST NOT expose `release_count` or `item_count`.
 */

export type ClassicalEra =
  | "baroque"
  | "classical"
  | "romantic"
  | "modern"
  | "contemporary"
  | "other";

export type AudioChannel = "mono" | "stereo" | "unknown";

export type PerformerRole =
  | "conductor"
  | "orchestra"
  | "soloist"
  | "ensemble"
  | "vocalist"
  | "artist";

// ── 1) GET /api/v1/classical/composers (P1) ──────────────────────────────────

export interface ClassicalSummary {
  composer_count: number;
  work_count: number;
  recording_count: number;
}

export interface ClassicalCurationWork {
  work_id: string;
  composer_artist_id: string;
  composer_display_name: string;
  title: string;
  nickname: string | null;
  catalogue_system: string | null;
  catalogue_number: string | null;
  recording_count: number;
}

export interface ClassicalComposerSummary {
  artist_id: string;
  canonical_name: string;
  display_name: string;
  era: ClassicalEra | null;
  birth_year: number | null;
  death_year: number | null;
  work_count: number;
  recording_count: number;
  hero_image_url: string | null;
}

export interface ClassicalUncataloguedReleaseDTO {
  release_id: string;
  title: string;
  artist_display: string;
  label: string | null;
  catalog_number: string | null;
  format: string | null;
  release_year: number | null;
  cover_url: string | null;
  copy_count: number;
  has_digital: boolean;
  added_at: string;
}

export interface ClassicalComposersResponse {
  summary: ClassicalSummary;
  curation_works: ClassicalCurationWork[];
  composers: ClassicalComposerSummary[];
  uncatalogued_releases?: ClassicalUncataloguedReleaseDTO[];
}

// ── 2) GET /api/v1/classical/composers/{artist_id}/works (P2) ────────────────

export interface ClassicalComposerProfile {
  artist_id: string;
  canonical_name: string;
  display_name: string;
  era: ClassicalEra | null;
  birth_year: number | null;
  death_year: number | null;
  hero_image_url: string | null;
  bio_short?: string | null;
}

export interface ClassicalComposerWork {
  work_id: string;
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
  cover_url?: string | null;
}

export interface ClassicalComposerWorksResponse {
  composer: ClassicalComposerProfile;
  works: ClassicalComposerWork[];
}

// ── 3) GET /api/v1/classical/works/{work_id} (P3) ────────────────────────────

export interface ClassicalWorkHeader {
  work_id: string;
  composer_artist_id: string;
  composer_display_name: string;
  composer_canonical_name: string;
  title: string;
  original_title: string | null;
  nickname: string | null;
  catalogue_system: string | null;
  catalogue_number: string | null;
  work_form: string | null;
  key_signature: string | null;
  composition_year_text: string | null;
}

export interface ClassicalPerformer {
  role: PerformerRole;
  name: string;
  artist_id: string | null;
}

export interface ClassicalDigitalCopy {
  id: string;
  provenance: string;
  format_summary: string | null;
  verify_status: string;
  has_backup: boolean;
}

export interface ClassicalCollectionItem {
  id: string;
  kind: "physical" | "digital";
  status: string;
  condition: string | null;
  shelf_location: string | null;
  acquired_on: string | null;
  notes: string | null;
  digital_copies: ClassicalDigitalCopy[];
}

export interface ClassicalReleaseTrackDTO {
  disc_number: number;
  track_number: number;
  title: string;
  artist?: string;
  duration_ms?: number | null;
  has_lyrics?: boolean;
}

export interface ClassicalRecordingRelease {
  release_id: string;
  content_id: string;
  title: string;
  label: string | null;
  catalog_number: string | null;
  release_year: number | null;
  country: string | null;
  format: string | null;
  status: string;
  notes: string | null;
  is_box_set: boolean;
  disc_count: number | null;
  edition_note?: string | null;
  review_badges?: string[];
  disc_start: number | null;
  disc_end: number | null;
  track_start: number | null;
  track_end: number | null;
  cover_url: string | null;
  tracks?: ClassicalReleaseTrackDTO[];
  items: ClassicalCollectionItem[];
}

export interface ClassicalRecording {
  recording_id: string;
  performers: ClassicalPerformer[];
  recording_year_start: number | null;
  recording_year_end: number | null;
  recording_date_text: string | null;
  recording_venue: string | null;
  audio_channel: AudioChannel;
  is_live: boolean;
  is_excerpt: boolean;
  excerpt_note: string | null;
  personal_note: string | null;
  releases: ClassicalRecordingRelease[];
}

export interface ClassicalWorkDetailResponse {
  work: ClassicalWorkHeader;
  recordings: ClassicalRecording[];
}

// ── 4) GET /api/v1/classical/search-index (⌘K) ───────────────────────────────

export interface ClassicalSearchWork {
  work_id: string;
  composer_artist_id: string;
  composer_display_name: string;
  title: string;
  original_title: string | null;
  nickname: string | null;
  catalogue_system: string | null;
  catalogue_number: string | null;
  aliases: string[];
}

export interface ClassicalSearchComposer {
  artist_id: string;
  canonical_name: string;
  display_name: string;
  era: ClassicalEra | null;
  aliases: string[];
}

export interface ClassicalSearchPerformer {
  artist_id: string | null;
  name: string;
  roles: PerformerRole[];
  aliases: string[];
  recording_count: number;
  primary_work_id: string;
  primary_recording_id: string;
}

export interface ClassicalSearchRelease {
  release_id: string;
  catalog_number: string | null;
  label: string | null;
  title: string;
  release_year: number | null;
  is_box_set: boolean;
  work_id: string;
  recording_id: string;
}

export interface ClassicalSearchNote {
  scope: "recording" | "item";
  snippet: string;
  work_id: string;
  work_title: string;
  recording_id: string;
  release_id: string | null;
  item_id: string | null;
}

export interface ClassicalSearchIndexResponse {
  works: ClassicalSearchWork[];
  composers: ClassicalSearchComposer[];
  performers: ClassicalSearchPerformer[];
  releases: ClassicalSearchRelease[];
  notes: ClassicalSearchNote[];
}
