export type Format = "LP" | "2LP" | "CD" | "SACD" | "Cassette" | "Digital";
export type CollectionKind = "physical" | "digital";
export type ReleaseStatus = "confirmed" | "pending_confirmation";
export type RepertoireMode = "classical" | "popular";
export type TraceSource = "user_note" | "system_fact" | "pending_import";

export type Track = {
  no: number;
  title: string;
  duration: string;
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
  year: number;
  classical?: ClassicalMeta;
  tracks?: Track[];
};

export type Release = {
  id: string;
  workId: string;
  format: Format;
  label: string;
  catalogNo: string;
  country: string;
  releaseYear: number;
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
  location?: { shelf: string; slot: number };
  /** 实体藏品品相（仅在册页档案区展示，绝不放上收藏卡正面主角） */
  condition?: { media: Grade; sleeve: Grade };
  /** 同版复本的简短区分线索（如「首购常用张」「封存备份张」） */
  copyCue?: string;
  acquiredAt: string;
  source: string;
  /** 可选本人题签（收藏卡署名；未写则留白） */
  inscription?: string;
  note?: string;
  /** 实体抓轨衍生状态或独立数字规格（不新增藏品） */
  digital?: {
    ripped: boolean;
    codec?: string;
    backedUp: boolean;
    backupTarget?: string;
  };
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
  isSynthetic: true;
  featured: CopyView | null;
  rediscover: CopyView | null;
  rediscoverDismissed: boolean;
  recentTraces: Array<TraceRecord & { copyView: CopyView }>;
  totalCopies: number;
  physicalCount: number;
  digitalCount: number;
};

export type DatasetMode = "standard" | "stress";
