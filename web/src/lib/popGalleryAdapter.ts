import { collectionApi } from "../api/collectionApi.ts";
import { PopApiHttpError, popGalleryApi } from "../api/popGalleryApi.ts";
import type {
  ApiPopAlbum,
  ApiPopAlbumRelease,
  ApiPopArtist,
  ApiPopAlbumsResponse,
  ApiPopArtistsResponse,
  ApiPopTodayResponse,
  ApiPopTrackLyrics,
  ApiPopWishlistItem,
  CollectionKind,
  Copy,
  CopyView,
  DatasetMode,
  DataSourceMode,
  Release,
  ReleaseStatus,
  Track,
  Work,
} from "../types/collection";

export type PopFormatCategory = "Vinyl" | "CD" | "Cassette" | "Digital";
export type PopPlaybackStatus = "playable" | "unverified" | "none";
export type PopBackupStatus = "backed_up" | "single" | "none";
export type RgbTuple = [number, number, number];

export const DEFAULT_AMBIENT_RGB: RgbTuple = [92, 118, 152];

const FORMAT_ORDER: readonly PopFormatCategory[] = [
  "Vinyl",
  "CD",
  "Cassette",
  "Digital",
];

const EDITION_SUFFIX_PATTERNS = [
  /\b(super\s+)?deluxe(\s+edition)?\b/gi,
  /\blimited(\s+edition|\s+pressing|\s+numbered)?\b/gi,
  /\b(anniversary|collector'?s?|special|expanded|japanese|import|target|exclusive)\s+edition\b/gi,
  /\bremaster(ed)?\b/gi,
  /\breissue\b/gi,
  /\bmono\b/gi,
  /\bstereo\b/gi,
  /\b\d+\s*g\b/gi,
  /\b\d+\s*rpm\b/gi,
  /\bbox\s*set\b/gi,
  /\bedition\b/gi,
];

const VINYL_PATTERN =
  /\b(\d*\s*lp|vinyl|7"|10"|12"|7-inch|10-inch|12-inch)\b/i;
const CD_PATTERN = /\b(\d*\s*sacd|\d*\s*cd|shm-cd|xrcd|hqcd|cd-r)\b/i;
const CASSETTE_PATTERN = /\b(cassette|tape|mc)\b/i;
const DIGITAL_PATTERN =
  /\b(digital|flac|alac|wav|dsd|aiff|mp3|aac|hi-res|download)\b/i;

const PENDING_PLACEHOLDERS = new Set(["待核对", "待确认", "unknown", "tbd"]);

export type PopMergedFormat = {
  format: PopFormatCategory;
  count: number;
  label: string;
  firstCopyId: string;
};

export type PopPersonalNote = {
  id: string;
  copyId: string;
  inventoryNo: string;
  editionLabel?: string;
  inscription?: string;
  note?: string;
};

export type PopCreditEntry = {
  role: string;
  name: string;
};

export type PopReleaseFact = {
  key: string;
  label: string;
  value: string;
};

export type PopReleaseEntry = {
  id: string;
  format?: string;
  label?: string;
  catalogNo?: string;
  barcode?: string;
  country?: string;
  releaseYear?: number;
  status: ReleaseStatus;
  editionDetail?: string;
};

export type PopReleaseArchive = {
  tier: "editorial" | "credits" | "minimal";
  isPendingOnly: boolean;
  linerNotes?: string;
  primaryFacts: PopReleaseFact[];
  credits: PopCreditEntry[];
  releases: PopReleaseEntry[];
};

export type PopCopyItem = {
  id: string;
  releaseId: string;
  inventoryNo: string;
  kind: CollectionKind;
  formatCategory: PopFormatCategory | null;
  rawFormat?: string;
  editionLabel: string;
  copyCue?: string;
  label?: string;
  catalogNo?: string;
  barcode?: string;
  country?: string;
  releaseYear?: number;
  releaseStatus: ReleaseStatus;
  locationText: string;
  conditionText?: string;
  acquiredAt?: string;
  source?: string;
  inscription?: string;
  note?: string;
  playbackStatus: PopPlaybackStatus;
  playbackDetailText: string;
  backupStatus: PopBackupStatus;
  backupDetailText: string;
  digitalCodec?: string;
  consistencyVerified?: boolean;
  lastVerifiedAt?: string | null;
};

export type PopAlbum = {
  id: string;
  workId: string;
  title: string;
  artist: string;
  artistId?: string;
  year?: number;
  decade?: string;
  latestAddedAt?: string;
  coverUrl?: string;
  dominantRgb?: RgbTuple;
  lastViewedAt?: string;
  vinylAvailable?: boolean;
  releaseType?: string;
  mergedFormats: PopMergedFormat[];
  playbackStatus: PopPlaybackStatus;
  backupStatus: PopBackupStatus;
  tracks: Track[];
  copies: PopCopyItem[];
  personalNotes: PopPersonalNote[];
  releaseArchive: PopReleaseArchive;
};

export type PopHall = "pop" | "classical";
export type PopDimension = "today" | "artist" | "decades" | "recent";

export type PopDecadeGroup = {
  decade: string;
  firstAlbumId: string;
  firstIndex: number;
  count: number;
};

export type PopArtistBucket = {
  artist: string;
  firstAlbumId: string;
  firstIndex: number;
  count: number;
};

export type PopTodayCardType =
  | "on_this_day"
  | "set_completed"
  | "long_unplayed";

export type PopTodayCardMeta = {
  type: PopTodayCardType;
  badgeLabel: string;
  headline: string;
  unplayedDays?: number;
};

export type PopTodayEntry = {
  album: PopAlbum;
  editorial?: PopTodayCardMeta;
};

export type PopDiscogAlbumType = "studio" | "live" | "compilation" | "single";

export type PopDiscogEntry = {
  title: string;
  year?: number;
  albumType: PopDiscogAlbumType;
  owned: boolean;
  albumId?: string;
  vinylAvailable?: boolean;
};

export type PopArtistCertification = {
  artist: string;
  artistId?: string;
  heroImageUrl?: string;
  bioShort?: string;
  hasDiscographyCatalog: boolean;
  ownedStudioCount: number;
  totalStudioCount: number | null;
  studioComplete: boolean;
  vinylComplete: boolean;
  losslessVerified: boolean;
  celebratedStudioAt?: string | null;
  celebratedVinylAt?: string | null;
  celebratedLosslessAt?: string | null;
  wishlistItems?: ApiPopWishlistItem[];
  studioEntries: PopDiscogEntry[];
  otherOwnedAlbums: PopAlbum[];
};

export type PopArtistLetterGroup = {
  letter: string;
  artists: PopArtistBucket[];
};

function cleanString(value: string | undefined | null): string | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

function cleanReleaseField(
  value: string | undefined | null,
  status: ReleaseStatus
): string | undefined {
  const cleaned = cleanString(value);
  if (!cleaned) return undefined;
  if (
    status === "pending_confirmation" &&
    PENDING_PLACEHOLDERS.has(cleaned.toLowerCase())
  ) {
    return undefined;
  }
  return cleaned;
}

function stripEditionSuffixes(raw: string): string {
  let out = raw;
  for (const pattern of EDITION_SUFFIX_PATTERNS) {
    out = out.replace(pattern, " ");
  }
  return out
    .replace(/\(\s*\)/g, " ")
    .replace(/\[\s*\]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

/**
 * 将发行原始介质字符串归一化为流行馆外层胶囊的标准介质类别。
 * 严格剥离 Deluxe / Limited / Remaster / 180g / 45RPM 等版本后缀，避免外层噪音。
 * 若实体藏品无可用介质文本，返回 null（R8 诚实原则：不伪造 Vinyl）；
 * 独立数字藏品（kind === "digital"）按内核 K2 不可变事实归为 Digital。
 */
export function normalizePopFormat(
  rawFormat: string | undefined,
  kind: CollectionKind
): PopFormatCategory | null {
  const cleaned = rawFormat ? stripEditionSuffixes(rawFormat) : "";
  if (cleaned) {
    if (VINYL_PATTERN.test(cleaned) || cleaned.includes("黑胶")) {
      return "Vinyl";
    }
    if (CD_PATTERN.test(cleaned) || cleaned.includes("光盘")) {
      return "CD";
    }
    if (
      CASSETTE_PATTERN.test(cleaned) ||
      cleaned.includes("卡带") ||
      cleaned.includes("磁带")
    ) {
      return "Cassette";
    }
    if (DIGITAL_PATTERN.test(cleaned) || cleaned.includes("数字")) {
      return "Digital";
    }
  }
  return kind === "digital" ? "Digital" : null;
}

/**
 * 严格分离 playbackStatus（可播性/文件校验）与 backupStatus（备份冗余状态）。
 * 优先使用真实账本 B2 assetStatus 字段，缺失时兼容合成样本 digital 字段。
 */
export function deriveCopyDigitalStates(copy: Copy): {
  playbackStatus: PopPlaybackStatus;
  playbackDetailText: string;
  backupStatus: PopBackupStatus;
  backupDetailText: string;
  digitalCodec?: string;
  consistencyVerified?: boolean;
  lastVerifiedAt?: string | null;
} {
  if (copy.assetStatus) {
    const asset = copy.assetStatus;
    let playbackStatus: PopPlaybackStatus;
    let playbackDetailText: string;

    if (asset.playable === true) {
      playbackStatus = "playable";
      playbackDetailText = "已校验可播放";
    } else if (
      asset.fileSetCount > 0 ||
      asset.copyCount > 0 ||
      asset.digitizationStatus === "digitized" ||
      asset.digitizationStatus === "archived"
    ) {
      playbackStatus = "unverified";
      playbackDetailText = "存在未校验数字文件";
    } else {
      playbackStatus = "none";
      playbackDetailText = "无已登记数字文件";
    }

    let backupStatus: PopBackupStatus;
    let backupDetailText: string;

    switch (asset.backupStatus) {
      case "verified_backed_up":
        backupStatus = "backed_up";
        backupDetailText = "已双位置验证备份";
        break;
      case "backed_up_unverified":
        backupStatus = "single";
        backupDetailText = "有备份待验证";
        break;
      case "attention_required":
        backupStatus = "single";
        backupDetailText = "校验失败需处理";
        break;
      case "single_copy_only":
        backupStatus = "single";
        backupDetailText = "仅单份存储（未备份）";
        break;
      case "no_files":
      default:
        backupStatus = "none";
        backupDetailText = "无已登记备份";
        break;
    }

    return {
      playbackStatus,
      playbackDetailText,
      backupStatus,
      backupDetailText,
      consistencyVerified: asset.consistencyVerified,
      lastVerifiedAt: asset.lastVerifiedAt,
    };
  }

  // Synthetic sample compatibility branch
  const hasDigitalFiles =
    copy.kind === "digital" || copy.digital?.ripped === true;
  if (!hasDigitalFiles) {
    return {
      playbackStatus: "none",
      playbackDetailText: "纯实体（无数字文件）",
      backupStatus: "none",
      backupDetailText: "无数字备份",
    };
  }

  const codec = cleanString(copy.digital?.codec);
  const playbackStatus: PopPlaybackStatus = codec ? "playable" : "unverified";
  const playbackDetailText = codec ? "已校验可播放" : "数字文件待校验";

  const backedUp = copy.digital?.backedUp === true;
  const backupTarget = cleanString(copy.digital?.backupTarget);
  const backupStatus: PopBackupStatus = backedUp ? "backed_up" : "single";
  const backupDetailText = backedUp
    ? backupTarget
      ? `已备份至 ${backupTarget}`
      : "已备份"
    : "仅单份存储";

  return {
    playbackStatus,
    playbackDetailText,
    backupStatus,
    backupDetailText,
    digitalCodec: codec,
  };
}

/**
 * 合并同类介质为外层胶囊（如 Vinyl ×3、CD、Cassette、Digital）。
 * 忽略未知类别（null），保证顺序稳定。
 */
export function computeMergedFormats(copies: PopCopyItem[]): PopMergedFormat[] {
  const counts = new Map<
    PopFormatCategory,
    { count: number; firstCopyId: string }
  >();

  for (const cp of copies) {
    if (!cp.formatCategory) continue;
    const existing = counts.get(cp.formatCategory);
    if (existing) {
      existing.count += 1;
    } else {
      counts.set(cp.formatCategory, { count: 1, firstCopyId: cp.id });
    }
  }

  const result: PopMergedFormat[] = [];
  for (const format of FORMAT_ORDER) {
    const entry = counts.get(format);
    if (!entry) continue;
    result.push({
      format,
      count: entry.count,
      label: entry.count > 1 ? `${format} ×${entry.count}` : format,
      firstCopyId: entry.firstCopyId,
    });
  }
  return result;
}

function formatLocationText(copy: Copy): string {
  if (copy.location?.shelf) {
    const shelf = copy.location.shelf.trim();
    if (copy.location.slot !== undefined) {
      return `${shelf} #${copy.location.slot}`;
    }
    return shelf;
  }
  return copy.kind === "digital" ? "独立数字藏品" : "";
}

function formatConditionText(copy: Copy): string | undefined {
  if (copy.conditionText && copy.conditionText.trim()) {
    return copy.conditionText.trim();
  }
  if (copy.condition) {
    return `盘面 ${copy.condition.media} · 封套 ${copy.condition.sleeve}`;
  }
  return undefined;
}

function buildEditionLabel(release: Release): string {
  if (release.status === "pending_confirmation") {
    return cleanString(release.format) || "版次待确认";
  }
  const cue = cleanString(release.editionCue);
  if (cue) return cue;
  const parts = [
    cleanString(release.label),
    cleanString(release.catalogNo),
    release.releaseYear !== undefined ? String(release.releaseYear) : undefined,
    cleanString(release.country),
  ].filter((v): v is string => Boolean(v));
  if (parts.length > 0) return parts.join(" · ");
  return cleanString(release.format) || "未注明版次细节";
}

function toReleaseEntry(release: Release): PopReleaseEntry {
  return {
    id: release.id,
    format: cleanReleaseField(release.format, release.status),
    label: cleanReleaseField(release.label, release.status),
    catalogNo: cleanReleaseField(release.catalogNo, release.status),
    barcode: cleanReleaseField(release.barcode, release.status),
    country: cleanReleaseField(release.country, release.status),
    releaseYear: release.releaseYear,
    status: release.status,
    editionDetail: cleanReleaseField(release.editionDetail, release.status),
  };
}

/**
 * 构建「制作与发行档案（Release & Credits）」三级优雅降级结构：
 * - editorial: 存在长篇 Liner Notes 导读文本
 * - credits: 无导读但存在首版厂牌/年份/编号/地区/制作人员等事实字段
 * - minimal: 上述字段皆为空，仅静默展示已知基础信息，绝不输出「暂无」空壳
 */
export function buildReleaseArchive(
  work: Work,
  releases: Release[],
  extra?: { linerNotes?: string; credits?: PopCreditEntry[] }
): PopReleaseArchive {
  const dedupedMap = new Map<string, Release>();
  for (const rel of releases) {
    if (!dedupedMap.has(rel.id)) {
      dedupedMap.set(rel.id, rel);
    }
  }
  const deduped = [...dedupedMap.values()];
  const sorted = [...deduped].sort((a, b) => {
    const aConfirmed = a.status === "confirmed" ? 0 : 1;
    const bConfirmed = b.status === "confirmed" ? 0 : 1;
    if (aConfirmed !== bConfirmed) return aConfirmed - bConfirmed;
    const ay = a.releaseYear ?? Number.POSITIVE_INFINITY;
    const by = b.releaseYear ?? Number.POSITIVE_INFINITY;
    return ay - by;
  });

  const primary = sorted[0];
  const entries = sorted.map(toReleaseEntry);
  const isPendingOnly =
    deduped.length > 0 &&
    deduped.every((r) => r.status === "pending_confirmation");

  const primaryFacts: PopReleaseFact[] = [];
  if (primary) {
    const primaryEntry = entries[0];
    if (primaryEntry.label) {
      primaryFacts.push({
        key: "label",
        label: "首版厂牌",
        value: primaryEntry.label,
      });
    }
    const yearValue = primaryEntry.releaseYear ?? work.year;
    if (yearValue !== undefined) {
      primaryFacts.push({
        key: "year",
        label: "发行年份",
        value: String(yearValue),
      });
    }
    if (primaryEntry.catalogNo) {
      primaryFacts.push({
        key: "catalogNo",
        label: "目录编号",
        value: primaryEntry.catalogNo,
      });
    }
    if (primaryEntry.country) {
      primaryFacts.push({
        key: "country",
        label: "发行地区",
        value: primaryEntry.country,
      });
    }
    if (primaryEntry.barcode) {
      primaryFacts.push({
        key: "barcode",
        label: "条形码",
        value: primaryEntry.barcode,
      });
    }
    if (primaryEntry.editionDetail) {
      primaryFacts.push({
        key: "editionDetail",
        label: "版本说明",
        value: primaryEntry.editionDetail,
      });
    }
  } else if (work.year !== undefined) {
    primaryFacts.push({
      key: "year",
      label: "发行年份",
      value: String(work.year),
    });
  }

  const credits = (extra?.credits ?? []).filter(
    (c) => Boolean(cleanString(c.role)) && Boolean(cleanString(c.name))
  );
  const linerNotes = cleanString(extra?.linerNotes);

  const hasAnyReleaseFacts = entries.some((entry) =>
    Boolean(
      entry.label ||
        entry.catalogNo ||
        entry.barcode ||
        entry.country ||
        entry.releaseYear !== undefined ||
        entry.editionDetail
    )
  );

  const tier: PopReleaseArchive["tier"] = linerNotes
    ? "editorial"
    : credits.length > 0 || primaryFacts.length > 0 || hasAnyReleaseFacts
      ? "credits"
      : "minimal";

  return {
    tier,
    isPendingOnly,
    linerNotes,
    primaryFacts,
    credits,
    releases: entries,
  };
}

function rollupPlaybackStatus(copies: PopCopyItem[]): PopPlaybackStatus {
  if (copies.some((c) => c.playbackStatus === "playable")) return "playable";
  if (copies.some((c) => c.playbackStatus === "unverified")) return "unverified";
  return "none";
}

function rollupBackupStatus(copies: PopCopyItem[]): PopBackupStatus {
  if (copies.some((c) => c.backupStatus === "backed_up")) return "backed_up";
  if (copies.some((c) => c.backupStatus === "single")) return "single";
  return "none";
}

/**
 * 将 CopyView[] 按 Work 聚合成 PopAlbum[] 视图模型。
 *
 * 过滤规则：
 * - 显式标注 `repertoire === "classical"` 的古典馆藏品予以排除。
 * - 显式标注 `repertoire === "popular"` 的藏品纳入。
 * - live 真实账本（schema v4）暂未存储 repertoire 馆别字段；
 *   若传入的记录未标 repertoire，则默认纳入流行馆，不做虚假古典/曲目推断。
 */
export function adaptCopiesToPopAlbums(
  views: CopyView[],
  _options?: { dataSource?: DataSourceMode }
): PopAlbum[] {
  const groups = new Map<
    string,
    {
      work: Work;
      releases: Release[];
      copies: PopCopyItem[];
      personalNotes: PopPersonalNote[];
      coverUrl?: string;
    }
  >();

  for (const view of views) {
    const repertoire = (view.work as { repertoire?: string }).repertoire;
    // Live v4 ledger records lack an explicit repertoire classification column;
    // only exclude records explicitly marked as "classical", defaulting unlabeled items to popular.
    if (repertoire === "classical") continue;

    const groupKey = view.work.id || view.release.id;
    const digital = deriveCopyDigitalStates(view.copy);
    const editionLabel = buildEditionLabel(view.release);
    const formatCategory = normalizePopFormat(
      view.release.format,
      view.copy.kind
    );
    const inscription = cleanString(view.copy.inscription);
    const note = cleanString(view.copy.note);

    const copyItem: PopCopyItem = {
      id: view.copy.id,
      releaseId: view.release.id,
      inventoryNo: view.copy.inventoryNo,
      kind: view.copy.kind,
      formatCategory,
      rawFormat: cleanString(view.release.format),
      editionLabel,
      copyCue: cleanString(view.copy.copyCue),
      label: cleanReleaseField(view.release.label, view.release.status),
      catalogNo: cleanReleaseField(view.release.catalogNo, view.release.status),
      barcode: cleanReleaseField(view.release.barcode, view.release.status),
      country: cleanReleaseField(view.release.country, view.release.status),
      releaseYear: view.release.releaseYear,
      releaseStatus: view.release.status,
      locationText: formatLocationText(view.copy),
      conditionText: formatConditionText(view.copy),
      acquiredAt: cleanString(view.copy.acquiredAt),
      source: cleanString(view.copy.source),
      inscription,
      note,
      playbackStatus: digital.playbackStatus,
      playbackDetailText: digital.playbackDetailText,
      backupStatus: digital.backupStatus,
      backupDetailText: digital.backupDetailText,
      digitalCodec: digital.digitalCodec,
      consistencyVerified: digital.consistencyVerified,
      lastVerifiedAt: digital.lastVerifiedAt,
    };

    let group = groups.get(groupKey);
    if (!group) {
      group = {
        work: view.work,
        releases: [],
        copies: [],
        personalNotes: [],
        coverUrl: cleanString(view.release.coverUrl),
      };
      groups.set(groupKey, group);
    } else if (!group.coverUrl) {
      group.coverUrl = cleanString(view.release.coverUrl);
    }

    group.releases.push(view.release);
    group.copies.push(copyItem);

    if (inscription || note) {
      group.personalNotes.push({
        id: `note-${view.copy.id}`,
        copyId: view.copy.id,
        inventoryNo: view.copy.inventoryNo,
        editionLabel: editionLabel || undefined,
        inscription,
        note,
      });
    }
  }

  const albums: PopAlbum[] = [];
  for (const [groupKey, group] of groups.entries()) {
    const releaseYears = group.releases
      .map((r) => r.releaseYear)
      .filter((y): y is number => y !== undefined);
    const earliestReleaseYear =
      releaseYears.length > 0 ? Math.min(...releaseYears) : undefined;
    const year = group.work.year ?? earliestReleaseYear;
    const decade = year !== undefined ? `${Math.floor(year / 10) * 10}s` : undefined;
    let latestAddedAt: string | undefined;
    for (const cp of group.copies) {
      if (cp.acquiredAt && (!latestAddedAt || cp.acquiredAt > latestAddedAt)) {
        latestAddedAt = cp.acquiredAt;
      }
    }

    albums.push({
      id: groupKey,
      workId: group.work.id,
      title: group.work.title,
      artist: group.work.artist,
      year,
      decade,
      latestAddedAt,
      coverUrl: group.coverUrl,
      mergedFormats: computeMergedFormats(group.copies),
      playbackStatus: rollupPlaybackStatus(group.copies),
      backupStatus: rollupBackupStatus(group.copies),
      tracks: group.work.tracks ? [...group.work.tracks] : [],
      copies: group.copies,
      personalNotes: group.personalNotes,
      releaseArchive: buildReleaseArchive(group.work, group.releases),
    });
  }

  return albums;
}

// --- PR 2: 排序、年代/艺人首字母（含中文拼音）分组与快搜 ---

const ZH_COLLATOR = new Intl.Collator("zh-Hans-CN");
const PINYIN_INITIAL_BOUNDARIES: readonly (readonly [string, string])[] = [
  ["A", "阿"],
  ["B", "八"],
  ["C", "擦"],
  ["D", "搭"],
  ["E", "蛾"],
  ["F", "发"],
  ["G", "噶"],
  ["H", "哈"],
  ["J", "讥"],
  ["K", "喀"],
  ["L", "拉"],
  ["M", "妈"],
  ["N", "拿"],
  ["O", "哦"],
  ["P", "趴"],
  ["Q", "七"],
  ["R", "然"],
  ["S", "撒"],
  ["T", "他"],
  ["W", "挖"],
  ["X", "西"],
  ["Y", "丫"],
  ["Z", "匝"],
];

/**
 * 提取中英文艺人首字母（A–Z），用于两段式棘轮标尺。
 * 拉丁变音字符去音标后取大写字母；中文汉字按 zh-Hans-CN 拼音区间映射；其余归为 "#"。
 */
export function getArtistInitial(artist: string): string {
  const trimmed = (artist ?? "").trim();
  if (!trimmed) return "#";

  const first = Array.from(trimmed)[0];
  if (!first) return "#";

  const ascii = first.normalize("NFD").replace(/[\u0300-\u036f]/g, "");
  if (/^[A-Za-z]$/.test(ascii)) {
    return ascii.toUpperCase();
  }

  if (/[\u3400-\u9fff]/.test(first)) {
    let letter = "#";
    for (const [candidate, boundary] of PINYIN_INITIAL_BOUNDARIES) {
      if (ZH_COLLATOR.compare(first, boundary) >= 0) {
        letter = candidate;
      } else {
        break;
      }
    }
    return letter;
  }

  return "#";
}

function compareInitials(a: string, b: string): number {
  if (a === b) return 0;
  if (a === "#") return 1;
  if (b === "#") return -1;
  return a < b ? -1 : 1;
}

/** 按年份降序排列（无年份排后），同年按标题排序。 */
export function sortPopAlbumsByDecade(albums: PopAlbum[]): PopAlbum[] {
  return [...albums].sort((a, b) => {
    const aHas = a.year !== undefined;
    const bHas = b.year !== undefined;
    if (aHas && bHas) {
      if (b.year! !== a.year!) return b.year! - a.year!;
    } else if (aHas !== bHas) {
      return aHas ? -1 : 1;
    }
    return ZH_COLLATOR.compare(a.title, b.title);
  });
}

/** 提取年代列表及每组在当前序列中的首张唱片位置与张数。 */
export function groupPopAlbumsByDecade(albums: PopAlbum[]): PopDecadeGroup[] {
  const map = new Map<string, PopDecadeGroup>();
  for (let i = 0; i < albums.length; i += 1) {
    const alb = albums[i];
    if (!alb.decade) continue;
    const existing = map.get(alb.decade);
    if (existing) {
      existing.count += 1;
    } else {
      map.set(alb.decade, {
        decade: alb.decade,
        firstAlbumId: alb.id,
        firstIndex: i,
        count: 1,
      });
    }
  }
  return [...map.values()];
}

/** 按最近入库日期（latestAddedAt）降序排列，无日期项排后并保持原有相对顺序。 */
export function sortPopAlbumsByRecent(albums: PopAlbum[]): PopAlbum[] {
  return albums
    .map((album, idx) => ({ album, idx }))
    .sort((a, b) => {
      const aDate = a.album.latestAddedAt;
      const bDate = b.album.latestAddedAt;
      if (aDate && bDate) {
        if (aDate !== bDate) return bDate.localeCompare(aDate);
      } else if (Boolean(aDate) !== Boolean(bDate)) {
        return aDate ? -1 : 1;
      }
      return a.idx - b.idx;
    })
    .map((entry) => entry.album);
}

/** 按艺人首字母（A–Z，# 置底）→ 艺人名 → 年份降序 → 标题排列。 */
export function sortPopAlbumsByArtist(albums: PopAlbum[]): PopAlbum[] {
  return [...albums].sort((a, b) => {
    const initDiff = compareInitials(
      getArtistInitial(a.artist),
      getArtistInitial(b.artist)
    );
    if (initDiff !== 0) return initDiff;

    const artistDiff = ZH_COLLATOR.compare(a.artist, b.artist);
    if (artistDiff !== 0) return artistDiff;

    const aHas = a.year !== undefined;
    const bHas = b.year !== undefined;
    if (aHas && bHas && b.year! !== a.year!) {
      return b.year! - a.year!;
    } else if (aHas !== bHas) {
      return aHas ? -1 : 1;
    }
    return ZH_COLLATOR.compare(a.title, b.title);
  });
}

/** 将已按艺人排序的列表按首字母分组，并汇总每位艺人的首张唱片与张数。 */
export function groupPopAlbumsByArtistInitial(
  albums: PopAlbum[]
): PopArtistLetterGroup[] {
  const byLetter = new Map<string, PopArtistBucket[]>();
  for (let i = 0; i < albums.length; i += 1) {
    const alb = albums[i];
    const letter = getArtistInitial(alb.artist);
    let buckets = byLetter.get(letter);
    if (!buckets) {
      buckets = [];
      byLetter.set(letter, buckets);
    }
    const existing = buckets.find((b) => b.artist === alb.artist);
    if (existing) {
      existing.count += 1;
    } else {
      buckets.push({
        artist: alb.artist,
        firstAlbumId: alb.id,
        firstIndex: i,
        count: 1,
      });
    }
  }

  return [...byLetter.entries()]
    .sort(([a], [b]) => compareInitials(a, b))
    .map(([letter, artists]) => ({ letter, artists }));
}

/** 快搜过滤：匹配标题、艺人、年份与年代。 */
export function filterPopAlbumsByQuery(
  albums: PopAlbum[],
  query: string
): PopAlbum[] {
  const q = query.trim().toLowerCase();
  if (!q) return albums;
  return albums.filter((alb) => {
    const hay = [
      alb.title,
      alb.artist,
      alb.year !== undefined ? String(alb.year) : "",
      alb.decade ?? "",
    ]
      .join(" ")
      .toLowerCase();
    return hay.includes(q);
  });
}

/** 按当前维度排序并可选应用快搜过滤（today 保持诚实默认顺序，不伪造策展文案）。 */
export function getPopStageAlbums(
  albums: PopAlbum[],
  dimension: PopDimension,
  searchQuery = ""
): PopAlbum[] {
  let ordered: PopAlbum[];
  switch (dimension) {
    case "decades":
      ordered = sortPopAlbumsByDecade(albums);
      break;
    case "artist":
      ordered = sortPopAlbumsByArtist(albums);
      break;
    case "recent":
      ordered = sortPopAlbumsByRecent(albums);
      break;
    case "today":
    default:
      ordered = [...albums];
      break;
  }
  return filterPopAlbumsByQuery(ordered, searchQuery);
}

// --- PR 3: 合成演示补充、艺人录音室全集铭牌、防重复庆祝守卫与今日策展流 ---

const MS_PER_DAY = 24 * 60 * 60 * 1000;
const SYNTHETIC_DEFAULT_DUSTY_ALBUM_ID = "w-somethin";
const SYNTHETIC_DEFAULT_DUSTY_DAYS = 182;

function createSyntheticSomethinElseAlbum(): PopAlbum {
  return {
    id: "w-somethin",
    workId: "w-somethin",
    title: "Somethin' Else",
    artist: "Cannonball Adderley",
    year: 1958,
    decade: "1950s",
    latestAddedAt: "2026-06-30",
    coverUrl: "/covers/somethin.jpg",
    mergedFormats: [
      {
        format: "Vinyl",
        count: 1,
        label: "Vinyl",
        firstCopyId: "c-pop-somethin-demo",
      },
    ],
    playbackStatus: "playable",
    backupStatus: "backed_up",
    tracks: [
      {
        no: 1,
        disc: 1,
        title: "Autumn Leaves",
        duration: "11:01",
        hasLyrics: true,
        releaseId: "r-somethin-bn",
      },
      { no: 2, disc: 1, title: "Love for Sale", duration: "7:06" },
      { no: 3, disc: 1, title: "Somethin' Else", duration: "8:15" },
      { no: 4, disc: 1, title: "One for Daddy-O", duration: "8:26" },
      {
        no: 5,
        disc: 1,
        title: "Dancing in the Dark",
        duration: "4:07",
        hasLyrics: true,
        releaseId: "r-somethin-bn",
      },
    ],
    copies: [
      {
        id: "c-pop-somethin-demo",
        releaseId: "r-somethin-bn",
        inventoryNo: "ML-DEMO",
        kind: "physical",
        formatCategory: "Vinyl",
        rawFormat: "LP",
        editionLabel: "Blue Note Classic Vinyl Series",
        label: "Blue Note",
        catalogNo: "BLP 1595",
        country: "美国",
        releaseYear: 1958,
        releaseStatus: "confirmed",
        locationText: "客厅爵士柜 B #2",
        conditionText: "盘面 NM · 封套 NM",
        acquiredAt: "2026-06-30",
        source: "流行馆合成演示样本",
        note: "合成演示样本：点击艺人名可在殿堂中补齐最后一张录音室专辑以体验集齐庆祝。",
        playbackStatus: "playable",
        playbackDetailText: "已校验可播放",
        backupStatus: "backed_up",
        backupDetailText: "已双位置验证备份",
        digitalCodec: "FLAC 24/192",
      },
    ],
    personalNotes: [
      {
        id: "note-somethin-demo",
        copyId: "c-pop-somethin-demo",
        inventoryNo: "ML-DEMO",
        editionLabel: "Blue Note Classic Vinyl Series",
        note: "《Autumn Leaves》开场号角在深夜里格外克制。",
      },
    ],
    releaseArchive: {
      tier: "credits",
      isPendingOnly: false,
      primaryFacts: [
        { key: "label", label: "首版厂牌", value: "Blue Note" },
        { key: "year", label: "发行年份", value: "1958" },
        { key: "catalogNo", label: "目录编号", value: "BLP 1595" },
        { key: "country", label: "发行地区", value: "美国" },
      ],
      credits: [],
      releases: [
        {
          id: "r-somethin-bn",
          format: "LP",
          label: "Blue Note",
          catalogNo: "BLP 1595",
          country: "美国",
          releaseYear: 1958,
          status: "confirmed",
        },
      ],
    },
  };
}

const SYNTHETIC_DISCOGRAPHY: Record<string, PopDiscogEntry[]> = {
  "Bill Evans & Jim Hall": [
    {
      title: "Undercurrent",
      year: 1962,
      albumType: "studio",
      owned: true,
      albumId: "w-undercurrent",
    },
    {
      title: "Intermodulation",
      year: 1966,
      albumType: "studio",
      owned: true,
      albumId: "w-undercurrent",
    },
    {
      title: "Live in Concert (Demo Excluded)",
      year: 1964,
      albumType: "live",
      owned: false,
    },
  ],
  "Cannonball Adderley": [
    {
      title: "Somethin' Else",
      year: 1958,
      albumType: "studio",
      owned: true,
      albumId: "w-somethin",
    },
    {
      title: "Know What I Mean?",
      year: 1961,
      albumType: "studio",
      owned: false,
    },
    {
      title: "Greatest Hits (Excluded)",
      year: 1968,
      albumType: "compilation",
      owned: false,
    },
  ],
  "Miles Davis": [
    { title: "Milestones", year: 1958, albumType: "studio", owned: false },
    {
      title: "Kind of Blue",
      year: 1959,
      albumType: "studio",
      owned: true,
      albumId: "w-kob",
    },
    { title: "In a Silent Way", year: 1969, albumType: "studio", owned: false },
  ],
  "本田竹広 Trio": [
    { title: "This Is Honda", year: 1972, albumType: "studio", owned: false },
    {
      title: "Live at Pit Inn 1979",
      year: 1979,
      albumType: "live",
      owned: true,
      albumId: "w-pitinn",
    },
  ],
};

export function getSyntheticArtistDiscography(
  artist: string
): PopDiscogEntry[] | undefined {
  const entries = SYNTHETIC_DISCOGRAPHY[artist];
  return entries ? entries.map((e) => ({ ...e })) : undefined;
}

/**
 * 评估艺人收藏认证铭牌（仅统计录音室专辑，剔除精选集/单曲/现场）：
 * - studioComplete: 仅在存在录音室总目且全部集齐时为 true
 * - vinylComplete: 仅在录音室全集达成且该艺人名下每张在藏专辑均含 Vinyl 介质时为 true
 * - losslessVerified: 该艺人名下全部在藏专辑的 playbackStatus 均为 playable 时为 true
 * live 模式下若无外部总目（catalogOverride），不伪造 totalStudioCount / studioComplete / vinylComplete。
 */
export function evaluateArtistCertification(
  artist: string,
  albums: PopAlbum[],
  options: {
    dataSource: DataSourceMode;
    catalogOverride?: PopDiscogEntry[];
    syntheticCompleted?: Record<string, boolean>;
  }
): PopArtistCertification {
  const artistAlbums = albums.filter((a) => a.artist === artist);

  const isLosslessBacked = (a: PopAlbum): boolean =>
    a.playbackStatus === "playable" && a.backupStatus === "backed_up";

  const rawCatalog =
    options.catalogOverride ??
    (options.dataSource === "synthetic"
      ? getSyntheticArtistDiscography(artist)
      : undefined);

  if (!rawCatalog) {
    const losslessVerified =
      artistAlbums.length > 0 && artistAlbums.every(isLosslessBacked);
    return {
      artist,
      hasDiscographyCatalog: false,
      ownedStudioCount: artistAlbums.length,
      totalStudioCount: null,
      studioComplete: false,
      vinylComplete: false,
      losslessVerified,
      studioEntries: [],
      otherOwnedAlbums: artistAlbums,
    };
  }

  const completedMap = options.syntheticCompleted ?? {};
  const ownedTitleSet = new Set(
    artistAlbums.map((a) => a.title.trim().toLowerCase())
  );

  const studioEntries: PopDiscogEntry[] = rawCatalog
    .filter((entry) => entry.albumType === "studio")
    .map((entry) => {
      const matchedAlbum = artistAlbums.find(
        (a) => a.title.trim().toLowerCase() === entry.title.trim().toLowerCase()
      );
      const isCompletedManually = Boolean(
        completedMap[`${artist}::${entry.title}`]
      );
      const owned =
        entry.owned ||
        isCompletedManually ||
        ownedTitleSet.has(entry.title.trim().toLowerCase());
      return {
        ...entry,
        owned,
        albumId: entry.albumId ?? matchedAlbum?.id,
      };
    });

  const studioTitleSet = new Set(
    studioEntries.map((e) => e.title.trim().toLowerCase())
  );
  const ownedStudioAlbums = artistAlbums.filter((a) =>
    studioTitleSet.has(a.title.trim().toLowerCase())
  );
  const otherOwnedAlbums = artistAlbums.filter(
    (a) => !studioTitleSet.has(a.title.trim().toLowerCase())
  );

  const totalStudioCount = studioEntries.length;
  const ownedStudioCount = studioEntries.filter((e) => e.owned).length;
  const studioComplete =
    totalStudioCount > 0 && ownedStudioCount >= totalStudioCount;

  // Strict rule: vinylComplete only counts studio entries with vinylAvailable !== false.
  const vinylEligible = studioEntries.filter((e) => e.vinylAvailable !== false);
  const allArtistOwnedVinyl =
    artistAlbums.length > 0 &&
    artistAlbums.every((a) =>
      a.mergedFormats.some((f) => f.format === "Vinyl")
    );
  const vinylComplete =
    vinylEligible.length > 0 &&
    vinylEligible.every((e) => {
      if (!e.owned) return false;
      const matched = artistAlbums.find(
        (a) =>
          (e.albumId && a.id === e.albumId) ||
          a.title.trim().toLowerCase() === e.title.trim().toLowerCase()
      );
      if (matched) {
        return matched.mergedFormats.some((f) => f.format === "Vinyl");
      }
      // Synthetic completed catalog entry with no backing copy row: inherit artist's vinyl status.
      return allArtistOwnedVinyl;
    });

  // Strict rule: losslessVerified requires owned studio albums non-empty AND every one
  // satisfies playbackStatus === "playable" && backupStatus === "backed_up".
  const losslessVerified =
    ownedStudioAlbums.length > 0 && ownedStudioAlbums.every(isLosslessBacked);

  return {
    artist,
    hasDiscographyCatalog: true,
    ownedStudioCount,
    totalStudioCount,
    studioComplete,
    vinylComplete,
    losslessVerified,
    studioEntries,
    otherOwnedAlbums,
  };
}

/**
 * 集齐庆祝防重复触发幂等守卫：
 * 仅在首次从未集齐 -> 已集齐，且 celebratedAt 为空时返回 true。
 */
export function shouldTriggerArtistCelebration(params: {
  wasStudioComplete: boolean;
  isStudioComplete: boolean;
  celebratedAt?: string | null;
}): boolean {
  if (params.wasStudioComplete || !params.isStudioComplete) return false;
  return !params.celebratedAt || params.celebratedAt.trim().length === 0;
}

/**
 * 构建「今日策展流（Today）」：
 * 1) 历史上的今天 / 本月（On This Day / This Month）
 * 2) 刚补齐的艺人全集（Set Completed）
 * 3) 尘封许久的老唱片（Long Unplayed）
 * 若 live 模式下暂无可策展条目，优雅降级为全部流行馆唱片（无空壳）。
 */
export function buildTodayFeed(
  albums: PopAlbum[],
  options: {
    dataSource: DataSourceMode;
    now?: Date;
    lastViewedMap?: Record<string, string>;
    artistCerts: Record<string, PopArtistCertification>;
    clearedDustIds?: Record<string, boolean>;
  }
): PopTodayEntry[] {
  if (albums.length === 0) return [];

  const now = options.now ?? new Date();
  const nowMs = now.getTime();
  const nowYear = now.getFullYear();
  const lastViewedMap = options.lastViewedMap ?? {};
  const clearedDustIds = options.clearedDustIds ?? {};

  const entries: PopTodayEntry[] = [];
  const usedIds = new Set<string>();

  // 1) 历史上的今天 / 周年纪念
  if (options.dataSource === "synthetic") {
    const kob = albums.find((a) => a.id === "w-kob");
    if (kob) {
      usedIds.add(kob.id);
      entries.push({
        album: kob,
        editorial: {
          type: "on_this_day",
          badgeLabel: "历史上的今天",
          headline: "1959 年哥伦比亚 30 街教堂录音棚，调式爵士的呼吸坐标",
        },
      });
    }
  } else {
    const milestone = albums.find((a) => {
      if (a.year === undefined) return false;
      const age = nowYear - a.year;
      return age > 0 && age % 5 === 0;
    });
    if (milestone && milestone.year !== undefined) {
      const age = nowYear - milestone.year;
      usedIds.add(milestone.id);
      entries.push({
        album: milestone,
        editorial: {
          type: "on_this_day",
          badgeLabel: "发行周年",
          headline: `${milestone.year} 年发行 · 距今 ${age} 周年`,
        },
      });
    }
  }

  // 2) 刚补齐的艺人全集
  const completedAlbum = albums.find((a) => {
    if (usedIds.has(a.id)) return false;
    return Boolean(options.artistCerts[a.artist]?.studioComplete);
  });
  if (completedAlbum) {
    usedIds.add(completedAlbum.id);
    entries.push({
      album: completedAlbum,
      editorial: {
        type: "set_completed",
        badgeLabel: "艺人全集已达成",
        headline: `${completedAlbum.artist} 录音室全集已集齐`,
      },
    });
  }

  // 3) 尘封许久的老唱片（>= 30 天未翻牌；synthetic 模式默认预置 1 张 182 天）
  let dustyCandidate: { album: PopAlbum; days: number } | null = null;
  for (const alb of albums) {
    if (usedIds.has(alb.id) || clearedDustIds[alb.id]) continue;
    const rawDate = lastViewedMap[alb.id];
    let days: number | null = null;
    if (rawDate) {
      const parsed = Date.parse(rawDate);
      if (Number.isFinite(parsed)) {
        days = Math.floor((nowMs - parsed) / MS_PER_DAY);
      }
    } else if (
      options.dataSource === "synthetic" &&
      alb.id === SYNTHETIC_DEFAULT_DUSTY_ALBUM_ID
    ) {
      days = SYNTHETIC_DEFAULT_DUSTY_DAYS;
    }

    if (days !== null && days >= 30) {
      if (!dustyCandidate || days > dustyCandidate.days) {
        dustyCandidate = { album: alb, days };
      }
    }
  }

  if (dustyCandidate) {
    usedIds.add(dustyCandidate.album.id);
    entries.push({
      album: dustyCandidate.album,
      editorial: {
        type: "long_unplayed",
        badgeLabel: "尘封许久",
        headline: `${dustyCandidate.days} 天未翻牌`,
        unplayedDays: dustyCandidate.days,
      },
    });
  }

  // 优雅降级：若没有任何策展条目命中，返回全部流行馆唱片（无空壳）
  if (entries.length === 0) {
    return albums.map((album) => ({ album }));
  }

  return entries;
}

export async function loadPopAlbums(
  mode: DatasetMode = "standard",
  dataSource?: DataSourceMode
): Promise<PopAlbum[]> {
  const effectiveSource = dataSource ?? collectionApi.getDataSource();
  if (effectiveSource === "live") {
    const bundle = await loadPopGalleryBundle(mode, effectiveSource);
    return bundle.albums;
  }
  const views = await collectionApi.listCopies(mode);
  const albums = annotateSyntheticLyrics(
    adaptCopiesToPopAlbums(views, { dataSource: effectiveSource })
  );
  if (!albums.some((a) => a.id === "w-somethin")) {
    albums.push(createSyntheticSomethinElseAlbum());
  }
  return albums;
}

// --- Live /api/v1/pop/* adapters, dominant RGB parser, LRC stripper & demo lyrics ---

export function parseDominantRgb(raw?: string | null): RgbTuple | undefined {
  if (!raw) return undefined;
  const parts = raw.split(",").map((s) => s.trim());
  if (parts.length !== 3) return undefined;
  const nums = parts.map((p) => Number(p));
  if (nums.some((n) => !Number.isFinite(n) || n < 0 || n > 255)) {
    return undefined;
  }
  return [Math.round(nums[0]), Math.round(nums[1]), Math.round(nums[2])];
}

const LRC_TIMESTAMP_RE = /\[\d{1,2}:\d{2}(?::\d{2})?(?:[.,]\d{1,3})?\]/g;
const LRC_META_RE = /^\[(ti|ar|al|by|offset|re|ve|length):[^\]]*\]$/i;

/**
 * 剥离 LRC 时间标签（如 [01:23.45]）与常见元数据标签，保留纯文本换行排版。
 */
export function stripLrcTimestamps(raw: string): string {
  if (!raw) return "";
  const lines = raw.replace(/\r\n/g, "\n").split("\n");
  const out: string[] = [];
  for (const line of lines) {
    const trimmed = line.trim();
    if (LRC_META_RE.test(trimmed)) continue;
    const stripped = trimmed.replace(LRC_TIMESTAMP_RE, "").trim();
    if (stripped === "") {
      if (out.length > 0 && out[out.length - 1] !== "") {
        out.push("");
      }
      continue;
    }
    out.push(stripped);
  }
  while (out.length > 0 && out[out.length - 1] === "") {
    out.pop();
  }
  return out.join("\n");
}

function mapApiReleaseToDomain(
  dto: ApiPopAlbumRelease["release"],
  workId: string,
  coverUrl?: string
): Release {
  return {
    id: dto.id,
    workId,
    format: dto.format || "",
    label: dto.label || "",
    catalogNo: dto.catalog_number || "",
    barcode: dto.barcode || undefined,
    country: dto.country || "",
    releaseYear: dto.release_year ?? undefined,
    status: dto.status,
    editionDetail: dto.notes || undefined,
    coverUrl,
  };
}

export function adaptApiPopAlbumToPopAlbum(dto: ApiPopAlbum): PopAlbum {
  const workId = dto.work_id || dto.id;
  const copies: PopCopyItem[] = [];
  const personalNotes: PopPersonalNote[] = [];
  const releaseEntries: PopReleaseEntry[] = [];
  let tracks: Track[] = [];
  let latestAddedAt: string | undefined;

  for (const relGroup of dto.releases ?? []) {
    const rel = mapApiReleaseToDomain(relGroup.release, workId, relGroup.cover_url);
    releaseEntries.push(toReleaseEntry(rel));

    if (tracks.length === 0 && (relGroup.tracks ?? []).length > 0) {
      tracks = relGroup.tracks.map((t) => ({
        no: t.track_number,
        disc: t.disc_number || 1,
        title: t.title,
        duration: t.duration || "",
        hasLyrics: Boolean(t.has_lyrics),
        releaseId: relGroup.release.id,
      }));
    }

    for (const cs of relGroup.copies ?? []) {
      const apiItem = cs.item;
      const mappedCopy: Copy = {
        id: apiItem.id,
        releaseId: apiItem.release_id,
        kind: apiItem.kind,
        inventoryNo: apiItem.id.slice(0, 8).toUpperCase(),
        location:
          apiItem.kind === "physical" && apiItem.shelf_location
            ? { shelf: apiItem.shelf_location }
            : undefined,
        conditionText: apiItem.condition || undefined,
        acquiredAt: apiItem.acquired_on || undefined,
        source: apiItem.acquisition_channel || undefined,
        note: apiItem.notes || undefined,
        assetStatus: {
          digitizationStatus: cs.asset_status.digitization_status,
          backupStatus: cs.asset_status.backup_status,
          consistencyVerified: Boolean(cs.asset_status.consistency_verified),
          storageIndependence: cs.asset_status.storage_independence,
          lastVerifiedAt: cs.asset_status.last_verified_at ?? null,
          playable: Boolean(cs.asset_status.playable),
          copyCount: cs.asset_status.copy_count,
          fileSetCount: cs.asset_status.file_set_count,
          distinctLocations: cs.asset_status.distinct_locations,
          verifiedLocations: cs.asset_status.verified_locations,
          fileSets: [],
        },
      };

      const digital = deriveCopyDigitalStates(mappedCopy);
      const editionLabel = buildEditionLabel(rel);
      const note = cleanString(apiItem.notes);
      if (apiItem.acquired_on && (!latestAddedAt || apiItem.acquired_on > latestAddedAt)) {
        latestAddedAt = apiItem.acquired_on;
      }

      copies.push({
        id: mappedCopy.id,
        releaseId: mappedCopy.releaseId,
        inventoryNo: mappedCopy.inventoryNo,
        kind: mappedCopy.kind,
        formatCategory: normalizePopFormat(rel.format, mappedCopy.kind),
        rawFormat: cleanString(rel.format),
        editionLabel,
        label: cleanReleaseField(rel.label, rel.status),
        catalogNo: cleanReleaseField(rel.catalogNo, rel.status),
        barcode: cleanReleaseField(rel.barcode, rel.status),
        country: cleanReleaseField(rel.country, rel.status),
        releaseYear: rel.releaseYear,
        releaseStatus: rel.status,
        locationText: formatLocationText(mappedCopy),
        conditionText: formatConditionText(mappedCopy),
        acquiredAt: cleanString(apiItem.acquired_on),
        source: cleanString(apiItem.acquisition_channel),
        note,
        playbackStatus: digital.playbackStatus,
        playbackDetailText: digital.playbackDetailText,
        backupStatus: digital.backupStatus,
        backupDetailText: digital.backupDetailText,
        digitalCodec: digital.digitalCodec,
        consistencyVerified: digital.consistencyVerified,
        lastVerifiedAt: digital.lastVerifiedAt,
      });

      if (note) {
        personalNotes.push({
          id: `note-${mappedCopy.id}`,
          copyId: mappedCopy.id,
          inventoryNo: mappedCopy.inventoryNo,
          editionLabel: editionLabel || undefined,
          note,
        });
      }
    }
  }

  const year = dto.first_release_year ?? undefined;
  const decade = year !== undefined ? `${Math.floor(year / 10) * 10}s` : undefined;
  const primaryRel = releaseEntries[0];
  const primaryFacts: PopReleaseFact[] = [];
  if (primaryRel) {
    if (primaryRel.label) primaryFacts.push({ key: "label", label: "首版厂牌", value: primaryRel.label });
    if (year !== undefined) primaryFacts.push({ key: "year", label: "发行年份", value: String(year) });
    if (primaryRel.catalogNo) primaryFacts.push({ key: "catalogNo", label: "目录编号", value: primaryRel.catalogNo });
    if (primaryRel.country) primaryFacts.push({ key: "country", label: "发行地区", value: primaryRel.country });
    if (primaryRel.barcode) primaryFacts.push({ key: "barcode", label: "条形码", value: primaryRel.barcode });
    if (primaryRel.editionDetail) primaryFacts.push({ key: "editionDetail", label: "版本说明", value: primaryRel.editionDetail });
  }

  const isPendingOnly =
    releaseEntries.length > 0 &&
    releaseEntries.every((r) => r.status === "pending_confirmation");

  return {
    id: dto.id,
    workId,
    title: dto.title,
    artist: dto.artist_display || "",
    artistId: dto.primary_artist_id || undefined,
    year,
    decade,
    latestAddedAt,
    coverUrl: dto.cover_url || undefined,
    dominantRgb: parseDominantRgb(dto.dominant_rgb),
    lastViewedAt: dto.last_viewed_at || undefined,
    vinylAvailable: dto.vinyl_available,
    releaseType: dto.release_type || undefined,
    mergedFormats: computeMergedFormats(copies),
    playbackStatus: rollupPlaybackStatus(copies),
    backupStatus: rollupBackupStatus(copies),
    tracks,
    copies,
    personalNotes,
    releaseArchive: {
      tier: dto.archive?.tier ?? "minimal",
      isPendingOnly,
      linerNotes: cleanString(dto.archive?.liner_notes),
      primaryFacts: dto.archive?.tier === "minimal" ? [] : primaryFacts,
      credits: (dto.archive?.credits ?? []).map((c) => ({
        role: c.role,
        name: c.value,
      })),
      releases: releaseEntries,
    },
  };
}

export function adaptApiPopArtistToCertification(
  dto: ApiPopArtist,
  albums: PopAlbum[]
): PopArtistCertification {
  const displayName = dto.display_name || dto.canonical_name;
  const studioEntries: PopDiscogEntry[] = [];
  const otherOwnedAlbums: PopAlbum[] = [];

  for (const w of dto.works ?? []) {
    const matched = albums.find(
      (a) => a.workId === w.work_id || a.id === w.work_id
    );
    if (w.release_type === "studio") {
      studioEntries.push({
        title: w.title,
        year: w.first_release_year ?? undefined,
        albumType: "studio",
        owned: w.owned,
        albumId: matched?.id ?? (w.owned ? w.work_id : undefined),
        vinylAvailable: w.vinyl_available,
      });
    } else if (matched) {
      otherOwnedAlbums.push(matched);
    }
  }

  // Also include wishlist items as unowned studio entries if not already present.
  const existingTitles = new Set(
    studioEntries.map((e) => e.title.trim().toLowerCase())
  );
  for (const wl of dto.wishlist ?? []) {
    if (wl.release_type !== "studio") continue;
    const key = wl.work_title.trim().toLowerCase();
    if (existingTitles.has(key)) continue;
    existingTitles.add(key);
    studioEntries.push({
      title: wl.work_title,
      year: wl.release_year ?? undefined,
      albumType: "studio",
      owned: false,
      vinylAvailable: true,
    });
  }

  const hasCatalog =
    dto.badges.studio_total > 0 || dto.studio_total_override !== null;

  return {
    artist: displayName,
    artistId: dto.artist_id,
    heroImageUrl: dto.hero_image_url || undefined,
    bioShort: dto.bio_short || undefined,
    hasDiscographyCatalog: hasCatalog,
    ownedStudioCount: dto.badges.studio_owned,
    totalStudioCount: hasCatalog ? dto.badges.studio_total : null,
    studioComplete: dto.badges.studio_complete,
    vinylComplete: dto.badges.vinyl_complete,
    losslessVerified: dto.badges.lossless_verified,
    celebratedStudioAt: dto.celebrated_studio_at,
    celebratedVinylAt: dto.celebrated_vinyl_at,
    celebratedLosslessAt: dto.celebrated_lossless_at,
    wishlistItems: dto.wishlist ?? [],
    studioEntries,
    otherOwnedAlbums,
  };
}

export function buildTodayFeedFromApi(
  today: ApiPopTodayResponse,
  albums: PopAlbum[],
  clearedDustIds: Record<string, boolean> = {}
): PopTodayEntry[] {
  if (albums.length === 0) return [];
  const byWork = new Map<string, PopAlbum>();
  for (const a of albums) {
    byWork.set(a.id, a);
    byWork.set(a.workId, a);
  }
  const entries: PopTodayEntry[] = [];
  const used = new Set<string>();

  for (const item of today.on_this_day ?? []) {
    const alb = byWork.get(item.work_id);
    if (!alb || used.has(alb.id)) continue;
    used.add(alb.id);
    entries.push({
      album: alb,
      editorial: {
        type: "on_this_day",
        badgeLabel: item.match_precision === "day" ? "历史上的今天" : "本月发行纪念",
        headline: `${item.release_year} 年发行 · ${item.first_release_date}`,
      },
    });
  }

  for (const item of today.set_completed ?? []) {
    const alb = albums.find(
      (a) =>
        !used.has(a.id) &&
        (a.artistId === item.artist_id || a.artist === item.artist_name)
    );
    if (!alb) continue;
    used.add(alb.id);
    const badgeLabel =
      item.badge === "vinyl"
        ? "黑胶全集达成"
        : item.badge === "lossless"
          ? "数字无损全校验"
          : "艺人全集已达成";
    entries.push({
      album: alb,
      editorial: {
        type: "set_completed",
        badgeLabel,
        headline: `${item.artist_name} · ${badgeLabel}`,
      },
    });
  }

  for (const item of today.long_unplayed ?? []) {
    const alb = byWork.get(item.work_id);
    if (!alb || used.has(alb.id) || clearedDustIds[alb.id]) continue;
    used.add(alb.id);
    entries.push({
      album: alb,
      editorial: {
        type: "long_unplayed",
        badgeLabel: "尘封许久",
        headline: `${item.days_unviewed} 天未翻牌`,
        unplayedDays: item.days_unviewed,
      },
    });
  }

  if (entries.length === 0) {
    return albums.map((album) => ({ album }));
  }
  return entries;
}

export type PopGalleryBundle = {
  albums: PopAlbum[];
  today: ApiPopTodayResponse | null;
  artists: Record<string, PopArtistCertification> | null;
  usedLivePopApi: boolean;
};

export async function loadPopGalleryBundle(
  mode: DatasetMode = "standard",
  dataSource?: DataSourceMode,
  api?: {
    fetchPopAlbums: () => Promise<ApiPopAlbumsResponse>;
    fetchPopToday: () => Promise<ApiPopTodayResponse>;
    fetchPopArtists: () => Promise<ApiPopArtistsResponse>;
  }
): Promise<PopGalleryBundle> {
  const effectiveSource = dataSource ?? collectionApi.getDataSource();
  if (effectiveSource !== "live") {
    const albums = await loadPopAlbums(mode, effectiveSource);
    return { albums, today: null, artists: null, usedLivePopApi: false };
  }

  const client = api ?? popGalleryApi;
  try {
    const albumsRes = await client.fetchPopAlbums();
    const albums = (albumsRes.albums ?? []).map(adaptApiPopAlbumToPopAlbum);

    const [todayRes, artistsRes] = await Promise.allSettled([
      client.fetchPopToday(),
      client.fetchPopArtists(),
    ]);

    const today = todayRes.status === "fulfilled" ? todayRes.value : null;
    let artists: Record<string, PopArtistCertification> | null = null;
    if (artistsRes.status === "fulfilled") {
      artists = {};
      for (const dto of artistsRes.value.artists ?? []) {
        const cert = adaptApiPopArtistToCertification(dto, albums);
        artists[cert.artist] = cert;
        artists[dto.canonical_name] = cert;
      }
    }

    return { albums, today, artists, usedLivePopApi: true };
  } catch (err) {
    // Only fall back to legacy /api/v1/copies aggregation when the server lacks /api/v1/pop/albums (404).
    if (err instanceof PopApiHttpError && err.status === 404) {
      const views = await collectionApi.listCopies(mode);
      return {
        albums: adaptCopiesToPopAlbums(views, { dataSource: effectiveSource }),
        today: null,
        artists: null,
        usedLivePopApi: false,
      };
    }
    throw err;
  }
}

const SYNTHETIC_DEMO_LYRICS: Record<string, ApiPopTrackLyrics> = {
  "r-somethin-bn:1:1": {
    id: "demo-lyr-1",
    release_id: "r-somethin-bn",
    disc_number: 1,
    track_number: 1,
    track_title: "Autumn Leaves",
    plain_text: [
      "（合成演示歌词）",
      "The falling leaves drift by the window",
      "The autumn leaves of red and gold",
      "",
      "I see your lips, the summer kisses",
      "The sunburned hands I used to hold",
      "",
      "Since you went away the days grow long",
      "And soon I'll hear old winter's song",
    ].join("\n"),
    source: "manual",
    updated_at: "2026-12-29T00:00:00Z",
  },
  "r-somethin-bn:1:5": {
    id: "demo-lyr-2",
    release_id: "r-somethin-bn",
    disc_number: 1,
    track_number: 5,
    track_title: "Dancing in the Dark",
    synced_lrc: [
      "[ti:Dancing in the Dark]",
      "[ar:Cannonball Adderley]",
      "[00:00.00]（合成演示 LRC · 自动剥离时间标签）",
      "[00:12.40]Dancing in the dark till the tune ends",
      "[00:24.80]We're dancing in the dark and it soon ends",
      "[00:38.10]We're waltzing in the wonder of why we're here",
      "[00:52.00]Time hurries by, we're here and we're gone",
    ].join("\n"),
    source: "lrclib",
    updated_at: "2026-12-29T00:00:00Z",
  },
  "r-undercurrent-dig:1:1": {
    id: "demo-lyr-3",
    release_id: "r-undercurrent-dig",
    disc_number: 1,
    track_number: 1,
    track_title: "My Funny Valentine",
    plain_text: [
      "（合成演示歌词）",
      "My funny valentine, sweet comic valentine",
      "You make me smile with my heart",
      "",
      "Stay, little valentine, stay",
      "Each day is Valentine's day",
    ].join("\n"),
    source: "manual",
    updated_at: "2026-12-29T00:00:00Z",
  },
  "r-undercurrent-dig:1:2": {
    id: "demo-lyr-4",
    release_id: "r-undercurrent-dig",
    disc_number: 1,
    track_number: 2,
    track_title: "I Hear a Rhapsody",
    synced_lrc: [
      "[00:00.00]（合成演示 LRC · 自动剥离时间标签）",
      "[00:15.20]And when I hear you call",
      "[00:28.50]Softly, my sweet, I hear a rhapsody",
    ].join("\n"),
    source: "lrclib",
    updated_at: "2026-12-29T00:00:00Z",
  },
};

function annotateSyntheticLyrics(albums: PopAlbum[]): PopAlbum[] {
  return albums.map((alb) => {
    const primaryReleaseId = alb.copies[0]?.releaseId;
    if (!primaryReleaseId) return alb;
    const tracks = alb.tracks.map((t) => {
      const disc = t.disc ?? 1;
      const key = `${primaryReleaseId}:${disc}:${t.no}`;
      if (SYNTHETIC_DEMO_LYRICS[key]) {
        return { ...t, disc, releaseId: primaryReleaseId, hasLyrics: true };
      }
      return t;
    });
    return { ...alb, tracks };
  });
}

export function getSyntheticTrackLyrics(
  releaseId: string,
  disc: number,
  track: number
): ApiPopTrackLyrics | null {
  return SYNTHETIC_DEMO_LYRICS[`${releaseId}:${disc}:${track}`] ?? null;
}

// --- 封面主色提取与内存缓存（低饱和暗色氛围光，零重复像素计算） ---

const coverGlowCache = new Map<string, RgbTuple>();
const coverGlowInFlight = new Map<string, Promise<RgbTuple>>();

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  const rn = r / 255;
  const gn = g / 255;
  const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const min = Math.min(rn, gn, bn);
  const l = (max + min) / 2;

  if (max === min) {
    return [0, 0, l];
  }

  const d = max - min;
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
  let h = 0;
  if (max === rn) {
    h = (gn - bn) / d + (gn < bn ? 6 : 0);
  } else if (max === gn) {
    h = (bn - rn) / d + 2;
  } else {
    h = (rn - gn) / d + 4;
  }
  return [h / 6, s, l];
}

function hueToRgb(p: number, q: number, t: number): number {
  let tn = t;
  if (tn < 0) tn += 1;
  if (tn > 1) tn -= 1;
  if (tn < 1 / 6) return p + (q - p) * 6 * tn;
  if (tn < 1 / 2) return q;
  if (tn < 2 / 3) return p + (q - p) * (2 / 3 - tn) * 6;
  return p;
}

function hslToRgb(h: number, s: number, l: number): RgbTuple {
  if (s === 0) {
    const v = Math.round(l * 255);
    return [v, v, v];
  }
  const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
  const p = 2 * l - q;
  return [
    Math.round(hueToRgb(p, q, h + 1 / 3) * 255),
    Math.round(hueToRgb(p, q, h) * 255),
    Math.round(hueToRgb(p, q, h - 1 / 3) * 255),
  ];
}

/**
 * 将原始 RGB 裁剪到适合暗色画廊氛围光的低饱和、柔和亮度区间，避免霓虹感。
 */
export function clampAmbientRgb(r: number, g: number, b: number): RgbTuple {
  const [h, s, l] = rgbToHsl(
    clamp(r, 0, 255),
    clamp(g, 0, 255),
    clamp(b, 0, 255)
  );
  const clampedS = s < 0.08 ? Math.min(s, 0.12) : clamp(s, 0.18, 0.42);
  const clampedL = clamp(l, 0.32, 0.5);
  return hslToRgb(h, clampedS, clampedL);
}

/**
 * 从 RGBA 像素数组加权采样主色（跳过透明、近黑、近白像素）。
 */
export function samplePixelsDominantRgb(
  rgba: Uint8ClampedArray | number[]
): RgbTuple {
  let weightSum = 0;
  let rSum = 0;
  let gSum = 0;
  let bSum = 0;

  for (let i = 0; i + 3 < rgba.length; i += 4) {
    const r = rgba[i];
    const g = rgba[i + 1];
    const b = rgba[i + 2];
    const a = rgba[i + 3];

    if (a < 128) continue;
    const max = Math.max(r, g, b);
    const min = Math.min(r, g, b);
    if (max < 24 || min > 235) continue;

    const chroma = (max - min) / 255;
    const weight = 0.25 + chroma * 1.4;
    rSum += r * weight;
    gSum += g * weight;
    bSum += b * weight;
    weightSum += weight;
  }

  if (weightSum === 0) {
    return [...DEFAULT_AMBIENT_RGB] as RgbTuple;
  }

  return clampAmbientRgb(
    rSum / weightSum,
    gSum / weightSum,
    bSum / weightSum
  );
}

export function getCachedCoverGlow(coverUrl?: string): RgbTuple | undefined {
  if (!coverUrl) return DEFAULT_AMBIENT_RGB;
  return coverGlowCache.get(coverUrl);
}

export function clearCoverGlowCache(): void {
  coverGlowCache.clear();
  coverGlowInFlight.clear();
}

/**
 * 提取并缓存封面主色（每张封面仅计算一次，滑动时直接命中内存缓存）。
 * 在无 DOM/Canvas 环境或图片加载/CORS 失败时安全回退为 DEFAULT_AMBIENT_RGB。
 */
export async function extractCoverGlowColor(
  coverUrl?: string
): Promise<RgbTuple> {
  if (!coverUrl) {
    return DEFAULT_AMBIENT_RGB;
  }
  const cached = coverGlowCache.get(coverUrl);
  if (cached) {
    return cached;
  }
  const pending = coverGlowInFlight.get(coverUrl);
  if (pending) {
    return pending;
  }

  if (typeof Image === "undefined" || typeof document === "undefined") {
    coverGlowCache.set(coverUrl, DEFAULT_AMBIENT_RGB);
    return DEFAULT_AMBIENT_RGB;
  }

  const task = new Promise<RgbTuple>((resolve) => {
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.decoding = "async";

    const finish = (rgb: RgbTuple) => {
      coverGlowCache.set(coverUrl, rgb);
      coverGlowInFlight.delete(coverUrl);
      resolve(rgb);
    };

    img.onload = () => {
      try {
        const size = 24;
        const canvas = document.createElement("canvas");
        canvas.width = size;
        canvas.height = size;
        const ctx = canvas.getContext("2d", { willReadFrequently: true });
        if (!ctx) {
          finish(DEFAULT_AMBIENT_RGB);
          return;
        }
        ctx.drawImage(img, 0, 0, size, size);
        const { data } = ctx.getImageData(0, 0, size, size);
        finish(samplePixelsDominantRgb(data));
      } catch {
        finish(DEFAULT_AMBIENT_RGB);
      }
    };

    img.onerror = () => {
      finish(DEFAULT_AMBIENT_RGB);
    };

    img.src = coverUrl;
  });

  coverGlowInFlight.set(coverUrl, task);
  return task;
}
