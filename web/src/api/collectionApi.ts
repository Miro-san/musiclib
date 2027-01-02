import type {
  ApiAssetStatus,
  ApiCopyDetailResponse,
  ApiCopyListResponse,
  ApiCopySummary,
  ApiItem,
  ApiMeta,
  ApiRelease,
  ApiStatsResponse,
  AssetStatus,
  Copy,
  CopyDetail,
  CopyView,
  DatasetMode,
  DataSourceMode,
  DeskSnapshot,
  Release,
  TraceRecord,
  Work,
} from "../types/collection";

/**
 * P0 合成收藏数据（严格标注为合成样本，绝不冒充真实藏品）。
 * 8 份合成 Copy 覆盖 design.md §7.3 P0a 要求的全部样本维度：
 * 1. 古典同作品不同录音（巴赫 BWV 988：1955 单声道 LP vs 1981 立体声 CD）
 * 2. 古典独立数字版（贝多芬第五交响曲：小克莱伯，无物理柜位）
 * 3. 流行/爵士同专辑不同版（Kind of Blue：1959 六眼单声道 vs 2015 MoFi 45RPM 2LP）
 * 4. 完全同版复本（Kind of Blue 1959 六眼单声道：ML-0004 与 ML-0005 各有独立身份与题签）
 * 5. 流行/爵士独立数字版（Undercurrent：24/192 独立购买数字版，无物理柜位）
 * 6. 待确认版次 + 缺图占位（Live at Pit Inn 1979：无封面图、版次待确认，绝不补写未证实信息）
 */

const _works: Work[] = [
  {
    id: "w-goldberg",
    repertoire: "classical",
    title: "Goldberg Variations, BWV 988",
    artist: "Johann Sebastian Bach",
    year: 1741,
    classical: {
      compositionId: "bach-bwv-988",
      composer: "Johann Sebastian Bach",
      workTitle: "Goldberg Variations",
      catalogueNo: "BWV 988",
      performer: "Glenn Gould (Piano)",
      recordingYear: 1955,
    },
    tracks: [
      { no: 1, title: "Aria", duration: "1:52" },
      { no: 2, title: "Variatio 1 a 1 Clav.", duration: "1:08" },
      { no: 3, title: "Variatio 2 a 1 Clav.", duration: "0:51" },
      { no: 4, title: "Variatio 3 a 1 Clav. Canone all’Unisono", duration: "1:19" },
      { no: 5, title: "Aria da capo", duration: "2:04" },
    ],
  },
  {
    id: "w-goldberg-81",
    repertoire: "classical",
    title: "Goldberg Variations, BWV 988",
    artist: "Johann Sebastian Bach",
    year: 1741,
    classical: {
      compositionId: "bach-bwv-988",
      composer: "Johann Sebastian Bach",
      workTitle: "Goldberg Variations",
      catalogueNo: "BWV 988",
      performer: "Glenn Gould (Piano · 1981 Digital)",
      recordingYear: 1981,
    },
    tracks: [
      { no: 1, title: "Aria", duration: "3:05" },
      { no: 2, title: "Variatio 1 a 1 Clav.", duration: "1:10" },
      { no: 3, title: "Variatio 2 a 1 Clav.", duration: "0:48" },
      { no: 4, title: "Aria da capo", duration: "3:22" },
    ],
  },
  {
    id: "w-beethoven5",
    repertoire: "classical",
    title: "Symphony No. 5 in C minor, Op. 67",
    artist: "Ludwig van Beethoven",
    year: 1808,
    classical: {
      composer: "Ludwig van Beethoven",
      workTitle: "Symphony No. 5 in C minor",
      catalogueNo: "Op. 67",
      performer: "Carlos Kleiber · Wiener Philharmoniker",
      recordingYear: 1975,
    },
    tracks: [
      { no: 1, title: "I. Allegro con brio", duration: "7:22" },
      { no: 2, title: "II. Andante con moto", duration: "9:57" },
      { no: 3, title: "III. Allegro", duration: "5:02" },
      { no: 4, title: "IV. Allegro", duration: "10:53" },
    ],
  },
  {
    id: "w-kob",
    repertoire: "popular",
    title: "Kind of Blue",
    artist: "Miles Davis",
    year: 1959,
    tracks: [
      { no: 1, title: "So What", duration: "9:22" },
      { no: 2, title: "Freddie Freeloader", duration: "9:46" },
      { no: 3, title: "Blue in Green", duration: "5:37" },
      { no: 4, title: "All Blues", duration: "11:33" },
      { no: 5, title: "Flamenco Sketches", duration: "9:26" },
    ],
  },
  {
    id: "w-undercurrent",
    repertoire: "popular",
    title: "Undercurrent",
    artist: "Bill Evans & Jim Hall",
    year: 1962,
    tracks: [
      { no: 1, title: "My Funny Valentine", duration: "5:19" },
      { no: 2, title: "I Hear a Rhapsody", duration: "4:35" },
      { no: 3, title: "Dream Gypsy", duration: "4:30" },
      { no: 4, title: "Romain", duration: "5:18" },
      { no: 5, title: "Skating in Central Park", duration: "5:17" },
    ],
  },
  {
    id: "w-pitinn",
    repertoire: "popular",
    title: "Live at Pit Inn 1979",
    artist: "本田竹広 Trio",
    year: 1979,
    tracks: [
      { no: 1, title: "Side A: Midnight Set", duration: "22:14" },
      { no: 2, title: "Side B: Encore Ballad", duration: "19:40" },
    ],
  },
];

const _releases: Release[] = [
  {
    id: "r-goldberg-55-lp",
    workId: "w-goldberg",
    format: "LP",
    label: "Columbia Masterworks",
    catalogNo: "ML 5060",
    country: "美国",
    releaseYear: 1956,
    status: "confirmed",
    editionCue: "1955 录音 · 六眼单声道首版 LP",
    editionDetail: "美国六眼灰标单声道初版，厚纸板封套",
    coverUrl: "/covers/goldberg1955.jpg",
  },
  {
    id: "r-goldberg-81-cd",
    workId: "w-goldberg-81",
    format: "CD",
    label: "CBS Masterworks",
    catalogNo: "MK 37779",
    country: "日本",
    releaseYear: 1982,
    status: "confirmed",
    editionCue: "1981 重录 · 早期日压立体声 CD",
    editionDetail: "CBS/Sony 早期压片，完整折页解说册",
    coverUrl: "/covers/goldberg1955.jpg",
  },
  {
    id: "r-beethoven5-dig",
    workId: "w-beethoven5",
    format: "Digital",
    label: "Deutsche Grammophon",
    catalogNo: "DG-447-400-2-HR",
    country: "德国",
    releaseYear: 2016,
    status: "confirmed",
    editionCue: "独立数字版 · 24-bit/96kHz 母带",
    editionDetail: "官方无损数字发行，含 PDF 原始乐评内册",
    coverUrl: "/covers/beethoven5.jpg",
  },
  {
    id: "r-kob-59-mono",
    workId: "w-kob",
    format: "LP",
    label: "Columbia",
    catalogNo: "CL 1355",
    country: "美国",
    releaseYear: 1959,
    status: "confirmed",
    editionCue: "1959 六眼单声道首版 LP",
    editionDetail: "Columbia Six-Eye Mono，1A/1B 早期刻盘矩阵",
    coverUrl: "/covers/kob.jpg",
  },
  {
    id: "r-kob-mofi-2lp",
    workId: "w-kob",
    format: "2LP",
    label: "Mobile Fidelity",
    catalogNo: "MFSL 2-45011",
    country: "美国",
    releaseYear: 2015,
    status: "confirmed",
    editionCue: "MoFi 45RPM 双张限量编号版",
    editionDetail: "Gain 2 Ultra Analog 45 转双黑胶盒装",
    coverUrl: "/covers/kob.jpg",
  },
  {
    id: "r-undercurrent-dig",
    workId: "w-undercurrent",
    format: "Digital",
    label: "Blue Note / United Artists",
    catalogNo: "UAJ-14003-HR",
    country: "美国",
    releaseYear: 2019,
    status: "confirmed",
    editionCue: "独立数字版 · 24-bit/192kHz FLAC",
    editionDetail: "独立购入的高解析无损版本（非实体抓轨）",
    coverUrl: "/covers/undercurrent.jpg",
  },
  {
    id: "r-pitinn-cas",
    workId: "w-pitinn",
    format: "Cassette",
    label: "Pit Inn Archive",
    catalogNo: "待核对",
    country: "日本",
    releaseYear: 1979,
    status: "pending_confirmation",
    editionDetail: "油印内纸无明确目录号，待补证据确认版次",
  },
];

const _copies: Copy[] = [
  {
    id: "c-cl-gould-55",
    releaseId: "r-goldberg-55-lp",
    kind: "physical",
    inventoryNo: "ML-0001",
    location: { shelf: "客厅古典柜 A", slot: 1 },
    condition: { media: "VG+", sleeve: "VG+" },
    acquiredAt: "2024-11-18",
    source: "神保町 Disk Union 古典馆",
    inscription: "东京冬夜购入，单声道触键像在木质琴房正对面。",
    note: "1955 年初录的冲动与速度在早期单声道黑胶上格外直接，封套边角微泛黄但内袋完好。",
    digital: { ripped: false, backedUp: false },
  },
  {
    id: "c-cl-gould-81",
    releaseId: "r-goldberg-81-cd",
    kind: "physical",
    inventoryNo: "ML-0002",
    location: { shelf: "书房 CD 架 B", slot: 4 },
    condition: { media: "NM", sleeve: "NM" },
    acquiredAt: "2025-03-09",
    source: "京都中古音像店",
    inscription: "和 55 年黑胶对照着听，慢下来的咏叹调完全是另一种心境。",
    note: "工作时常放进书房 CD 机。已用 EAC 抓轨保存至 NAS，不另算新藏品。",
    digital: {
      ripped: true,
      codec: "FLAC 16/44.1",
      backedUp: true,
      backupTarget: "群晖 NAS",
    },
  },
  {
    id: "c-cl-beethoven5",
    releaseId: "r-beethoven5-dig",
    kind: "digital",
    inventoryNo: "ML-0003",
    acquiredAt: "2025-07-22",
    source: "Presto Music 数字商店",
    inscription: "出差夜航时耳机里听完整首，第四乐章铜管起势极稳。",
    note: "独立购买的数字版（不依赖任何实体 CD），保留完整高解析 FLAC 与原始数字小册子。",
    digital: {
      ripped: false,
      codec: "FLAC 24/96",
      backedUp: true,
      backupTarget: "群晖 NAS / 冷备盘",
    },
  },
  {
    id: "c-jz-kob-1",
    releaseId: "r-kob-59-mono",
    kind: "physical",
    inventoryNo: "ML-0004",
    location: { shelf: "客厅爵士柜 A", slot: 5 },
    condition: { media: "VG+", sleeve: "VG" },
    copyCue: "首购常用张",
    acquiredAt: "2024-03-14",
    source: "神保町 Disk Union 爵士馆",
    inscription: "第一张六眼单声道，音色厚实，始终舍不得换掉。",
    note: "B 面第一首前导槽有两声极轻爆豆，但不影响整体沉浸感，是最常抽出来放的一张。",
    digital: { ripped: false, backedUp: false },
  },
  {
    id: "c-jz-kob-2",
    releaseId: "r-kob-59-mono",
    kind: "physical",
    inventoryNo: "ML-0005",
    location: { shelf: "客厅爵士柜 A", slot: 6 },
    condition: { media: "NM", sleeve: "VG+" },
    copyCue: "封存备份张",
    acquiredAt: "2025-11-08",
    source: "Discogs 私人藏家",
    inscription: "同版静噪备份张，留作长期封存对照。",
    note: "与 ML-0004 为同一 1959 六眼单声道版，但盘面更安静，按 K2 口径独立编号入藏。",
    digital: { ripped: false, backedUp: false },
  },
  {
    id: "c-jz-kob-mofi",
    releaseId: "r-kob-mofi-2lp",
    kind: "physical",
    inventoryNo: "ML-0006",
    location: { shelf: "客厅爵士柜 A", slot: 7 },
    condition: { media: "M", sleeve: "NM" },
    acquiredAt: "2025-02-19",
    source: "上海独音唱片",
    note: "45 转双张把贝斯的松香味拉得很开，翻面勤一些，但周末下午放很过瘾。",
    digital: {
      ripped: true,
      codec: "FLAC 24/96",
      backedUp: true,
      backupTarget: "群晖 NAS",
    },
  },
  {
    id: "c-jz-undercurrent",
    releaseId: "r-undercurrent-dig",
    kind: "digital",
    inventoryNo: "ML-0007",
    acquiredAt: "2026-04-12",
    source: "HDtracks 数字商店",
    inscription: "雨夜书桌旁反复听的钢琴与吉他二重奏。",
    note: "独立购买的无损数字版，与实体藏品享有同等册页与展卡身份。",
    digital: {
      ripped: false,
      codec: "FLAC 24/192",
      backedUp: true,
      backupTarget: "群晖 NAS",
    },
  },
  {
    id: "c-jz-pitinn",
    releaseId: "r-pitinn-cas",
    kind: "physical",
    inventoryNo: "ML-0008",
    location: { shelf: "书房小架 C", slot: 2 },
    condition: { media: "VG+", sleeve: "VG" },
    acquiredAt: "2026-10-03",
    source: "新宿 Pit Inn 纪念展",
    note: "手写油印内纸现场私录卡带，尚无外部目录号证据，先按待确认版次入藏。",
    digital: { ripped: false, backedUp: false },
  },
];

const _traces: TraceRecord[] = [
  {
    id: "tr-1",
    copyId: "c-jz-kob-1",
    date: "2026-12-20",
    summary: "补记了六眼首版与 MoFi 45RPM 的低频对比手记",
    source: "user_note",
  },
  {
    id: "tr-2",
    copyId: "c-cl-gould-81",
    date: "2026-12-11",
    summary: "已归档抓轨副本 FLAC 16/44.1 至群晖 NAS",
    source: "system_fact",
  },
  {
    id: "tr-3",
    copyId: "c-jz-pitinn",
    date: "2026-10-03",
    summary: "按待确认版次登记入藏，待补充目录号证据",
    source: "pending_import",
  },
];

// --- Pure live API -> domain mapping (strictly obeys R8: no fabrication) ---

export function mapApiAssetStatus(dto: ApiAssetStatus): AssetStatus {
  return {
    digitizationStatus: dto.digitization_status,
    backupStatus: dto.backup_status,
    consistencyVerified: Boolean(dto.consistency_verified),
    storageIndependence: dto.storage_independence,
    lastVerifiedAt: dto.last_verified_at ?? null,
    playable: Boolean(dto.playable),
    copyCount: dto.copy_count,
    fileSetCount: dto.file_set_count,
    distinctLocations: dto.distinct_locations,
    verifiedLocations: dto.verified_locations,
    fileSets: (dto.file_sets ?? []).map((fs) => ({
      fileSetId: fs.file_set_id,
      copyId: fs.digital_copy_id,
      rootId: fs.root_id,
      locationName: fs.location_name,
      locationKind: fs.location_kind,
      role: fs.role,
      relDir: fs.rel_dir,
      verifyStatus: fs.verify_status,
      lastVerifiedAt: fs.last_verified_at || undefined,
      audioFiles: fs.audio_files,
      totalFiles: fs.total_files,
      totalBytes: fs.total_bytes,
    })),
  };
}

function shortInventoryNo(id: string): string {
  return id.slice(0, 8).toUpperCase();
}

function mapApiWork(release: ApiRelease): Work {
  const artist =
    release.artist_display ||
    release.artists
      .map((a) => a.display_name || a.credited_name || a.canonical_name || "")
      .filter(Boolean)
      .join(" / ");
  return {
    id: release.id,
    // R8: never guess classical repertoire, BWV/Op., recordingYear, or tracks from title.
    repertoire: "popular",
    title: release.title,
    artist,
    year: release.release_year ?? undefined,
  };
}

function mapApiRelease(release: ApiRelease): Release {
  const cueParts = [
    release.format,
    release.label,
    release.catalog_number,
    release.release_year !== null ? String(release.release_year) : "",
    release.country,
  ].filter(Boolean);
  return {
    id: release.id,
    workId: release.id,
    format: release.format || "",
    label: release.label || "",
    catalogNo: release.catalog_number || "",
    barcode: release.barcode || undefined,
    country: release.country || "",
    releaseYear: release.release_year ?? undefined,
    status: release.status,
    editionCue:
      release.status === "confirmed" && cueParts.length > 0
        ? cueParts.join(" · ")
        : undefined,
    editionDetail: release.notes || undefined,
    // R8: v4 ledger has no cover URL; keep undefined for plain placeholder.
    coverUrl: undefined,
  };
}

function mapApiCopy(item: ApiItem, assetStatus?: AssetStatus): Copy {
  const isPhysical = item.kind === "physical";
  return {
    id: item.id,
    releaseId: item.release_id,
    kind: item.kind,
    inventoryNo: shortInventoryNo(item.id),
    // R8: never fabricate shelf slot or give digital copies a physical shelf.
    location:
      isPhysical && item.shelf_location
        ? { shelf: item.shelf_location }
        : undefined,
    // R8: keep single-string condition verbatim without splitting into fake media/sleeve grades.
    conditionText: item.condition || undefined,
    acquiredAt: item.acquired_on || undefined,
    source: item.acquisition_channel || undefined,
    note: item.notes || undefined,
    assetStatus,
  };
}

export function mapApiCopyToView(dto: ApiCopySummary): CopyView {
  const assetStatus = mapApiAssetStatus(dto.asset_status);
  return {
    copy: mapApiCopy(dto.item, assetStatus),
    release: mapApiRelease(dto.release),
    work: mapApiWork(dto.release),
    duplicateCount: dto.duplicate_count,
    duplicateIndex: dto.duplicate_index,
  };
}

export function mapApiCopyDetail(dto: ApiCopyDetailResponse): CopyDetail {
  const assetStatus = mapApiAssetStatus(dto.asset_status);
  return {
    copy: mapApiCopy(dto.item, assetStatus),
    release: mapApiRelease(dto.release),
    work: mapApiWork(dto.release),
    siblingCopies: (dto.sibling_copies ?? []).map((it) => mapApiCopy(it)),
    otherReleases: (dto.related_releases ?? []).map((rel) => ({
      release: mapApiRelease(rel.release),
      ownedCopies: (rel.owned_copies ?? []).map((it) => mapApiCopy(it)),
    })),
    // R8: v4 ledger has no private trace events table; never fabricate traces.
    traces: [],
  };
}

/**
 * Break-UI 压测覆盖（仅在合成样本模式下且用户主动打开开关时注入）。
 * 真实账本模式下绝不触发。
 */
function applyStressOverrides(view: CopyView): CopyView {
  if (view.copy.id === "c-cl-gould-55") {
    return {
      ...view,
      work: {
        ...view.work,
        classical: {
          compositionId: "bach-bwv-988",
          composer: "Johann Sebastian Bach (1685–1750)",
          workTitle:
            "Clavier-Übung IV: Goldberg Variations for Harpsichord with Two Manuals",
          catalogueNo: "BWV 988 / BC L9 / NBA V/2",
          performer:
            "Glenn Herbert Gould · Columbia 30th Street Studio New York Archival Mono Session",
          recordingYear: 1955,
        },
      },
      release: {
        ...view.release,
        catalogNo: "COLUMBIA-MASTERWORKS-ML-5060-1A1B-MONO-ARCHIVE",
        editionCue:
          "1955 纽约 30 街录音室单声道六眼初版 · 超长版本识别线索边界压测文本",
      },
      copy: {
        ...view.copy,
        inscription:
          "在神保町冷雨夜翻遍三箱古董黑胶才找到的六眼首版，封套右上角虽有细小磨损但盘面近乎无痕，用于检验两行以上超长个人题签是否会撑破 63:88 卡片底部或造成邻列错位。",
      },
    };
  }
  if (view.copy.id === "c-jz-kob-1") {
    return {
      ...view,
      work: {
        ...view.work,
        title: "Kind of Blue (Complete 1959 Columbia Studio Sessions & Alternate Takes)",
        artist: "M",
      },
    };
  }
  return view;
}

function _buildSyntheticView(copy: Copy, mode: DatasetMode): CopyView {
  const release = _releases.find((r) => r.id === copy.releaseId)!;
  const work = _works.find((w) => w.id === release.workId)!;
  const sameRelease = _copies
    .filter((c) => c.releaseId === copy.releaseId)
    .sort((a, b) => a.inventoryNo.localeCompare(b.inventoryNo));
  const base: CopyView = {
    copy: {
      ...copy,
      location: copy.location ? { ...copy.location } : undefined,
      digital: copy.digital ? { ...copy.digital } : undefined,
    },
    release: { ...release },
    work: {
      ...work,
      classical: work.classical ? { ...work.classical } : undefined,
      tracks: work.tracks ? [...work.tracks] : undefined,
    },
    duplicateCount: sameRelease.length,
    duplicateIndex: sameRelease.findIndex((c) => c.id === copy.id) + 1,
  };
  return mode === "stress" ? applyStressOverrides(base) : base;
}

type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

type DeskSessionState = {
  featuredCopyId: string | null;
  rediscoverIdx: number;
  rediscoverDismissed: boolean;
};

export function createCollectionApi(deps?: {
  fetchImpl?: FetchLike;
  initialSource?: DataSourceMode;
}) {
  const getFetch = (): FetchLike | undefined => {
    if (deps?.fetchImpl) return deps.fetchImpl;
    if (typeof globalThis.fetch === "function") {
      return (input, init) => globalThis.fetch(input, init);
    }
    return undefined;
  };

  let dataSource: DataSourceMode = deps?.initialSource ?? "synthetic";
  let backendMeta: ApiMeta | null = null;

  const syntheticSession: DeskSessionState = {
    featuredCopyId: "c-cl-gould-55",
    rediscoverIdx: 0,
    rediscoverDismissed: false,
  };
  const syntheticRediscoverOrder = [
    "c-jz-kob-1",
    "c-cl-beethoven5",
    "c-jz-undercurrent",
    "c-jz-pitinn",
  ];
  const liveSession: DeskSessionState = {
    featuredCopyId: null,
    rediscoverIdx: 0,
    rediscoverDismissed: false,
  };

  function currentSession(): DeskSessionState {
    return dataSource === "live" ? liveSession : syntheticSession;
  }

  async function fetchJSON<T>(url: string): Promise<{ ok: true; data: T } | { ok: false; status: number }> {
    const f = getFetch();
    if (!f) {
      return { ok: false, status: 0 };
    }
    const res = await f(url, {
      method: "GET",
      headers: { Accept: "application/json" },
    });
    if (!res.ok) {
      return { ok: false, status: res.status };
    }
    const data = (await res.json()) as T;
    return { ok: true, data };
  }

  return {
    getDataSource(): DataSourceMode {
      return dataSource;
    },

    setDataSource(source: DataSourceMode): void {
      dataSource = source;
    },

    getBackendMeta(): ApiMeta | null {
      return backendMeta;
    },

    async probeBackend(overrideFetch?: FetchLike): Promise<ApiMeta | null> {
      const f = overrideFetch ?? getFetch();
      if (!f) {
        backendMeta = null;
        return null;
      }
      try {
        const res = await f("/api/v1/meta", {
          method: "GET",
          headers: { Accept: "application/json" },
        });
        if (!res.ok) {
          backendMeta = null;
          return null;
        }
        const meta = (await res.json()) as Partial<ApiMeta>;
        if (meta && meta.mode === "live" && typeof meta.schema_version === "number") {
          backendMeta = {
            mode: "live",
            readonly: Boolean(meta.readonly),
            gallery_writable: Boolean(meta.gallery_writable),
            intake_enabled: Boolean(meta.intake_enabled),
            intake_queue_configured: Boolean(meta.intake_queue_configured),
            app: meta.app ?? "MusicLib",
            version: meta.version ?? "dev",
            schema_version: meta.schema_version,
          };
          return backendMeta;
        }
        backendMeta = null;
        return null;
      } catch {
        backendMeta = null;
        return null;
      }
    },

    async listCopies(mode: DatasetMode = "standard"): Promise<CopyView[]> {
      if (dataSource === "live") {
        const res = await fetchJSON<ApiCopyListResponse>("/api/v1/copies");
        if (!res.ok) {
          throw new Error(`无法读取在藏列表（HTTP ${res.status}）`);
        }
        // Never apply synthetic stress overrides in live mode.
        return (res.data.copies ?? []).map(mapApiCopyToView);
      }
      return _copies.map((c) => _buildSyntheticView(c, mode));
    },

    async getCopy(
      id: string,
      mode: DatasetMode = "standard"
    ): Promise<CopyDetail | null> {
      if (dataSource === "live") {
        const res = await fetchJSON<ApiCopyDetailResponse>(
          `/api/v1/copies/${encodeURIComponent(id)}`
        );
        if (!res.ok) {
          if (res.status === 404) return null;
          throw new Error(`无法读取藏品详情（HTTP ${res.status}）`);
        }
        return mapApiCopyDetail(res.data);
      }
      const copy = _copies.find((c) => c.id === id);
      if (!copy) return null;
      const view = _buildSyntheticView(copy, mode);
      const siblingCopies = _copies
        .filter((c) => c.releaseId === copy.releaseId && c.id !== copy.id)
        .map((c) => ({ ...c }));
      const composition = view.work.classical?.compositionId;
      const relatedWorks = new Set([view.work.id]);
      if (composition) {
        for (const w of _works) {
          if (w.classical?.compositionId === composition) relatedWorks.add(w.id);
        }
      }
      const otherReleases = _releases
        .filter((r) => relatedWorks.has(r.workId) && r.id !== view.release.id)
        .map((r) => ({
          release: { ...r },
          ownedCopies: _copies
            .filter((c) => c.releaseId === r.id)
            .map((c) => ({ ...c })),
        }));
      const traces = _traces.filter((t) => t.copyId === copy.id);
      return {
        copy: view.copy,
        release: view.release,
        work: view.work,
        siblingCopies,
        otherReleases,
        traces,
      };
    },

    async getDeskSnapshot(mode: DatasetMode = "standard"): Promise<DeskSnapshot> {
      if (dataSource === "live") {
        const [copiesRes, statsRes] = await Promise.all([
          fetchJSON<ApiCopyListResponse>("/api/v1/copies"),
          fetchJSON<ApiStatsResponse>("/api/v1/stats"),
        ]);
        if (!copiesRes.ok) {
          throw new Error(`无法读取在藏列表（HTTP ${copiesRes.status}）`);
        }
        if (!statsRes.ok) {
          throw new Error(`无法读取藏品统计（HTTP ${statsRes.status}）`);
        }
        const all = (copiesRes.data.copies ?? []).map(mapApiCopyToView);
        const sess = liveSession;
        let featured: CopyView | null = null;
        if (sess.featuredCopyId) {
          featured = all.find((v) => v.copy.id === sess.featuredCopyId) ?? null;
        } else if (all.length > 0) {
          featured = all[0];
        }

        let rediscover: CopyView | null = null;
        if (!sess.rediscoverDismissed && all.length > 0) {
          const candidates = all.filter((v) => v.copy.id !== featured?.copy.id);
          if (candidates.length > 0) {
            rediscover = candidates[sess.rediscoverIdx % candidates.length];
          }
        }

        return {
          isSynthetic: false,
          featured,
          rediscover,
          rediscoverDismissed: sess.rediscoverDismissed,
          recentTraces: [],
          totalCopies: statsRes.data.total_items,
          physicalCount: statsRes.data.physical_items,
          digitalCount: statsRes.data.digital_items,
          pendingReleasesCount: statsRes.data.pending_confirmation_releases,
        };
      }

      const all = _copies.map((c) => _buildSyntheticView(c, mode));
      const featured = syntheticSession.featuredCopyId
        ? all.find((v) => v.copy.id === syntheticSession.featuredCopyId) ?? null
        : null;

      let rediscover: CopyView | null = null;
      if (!syntheticSession.rediscoverDismissed) {
        const candidateId =
          syntheticRediscoverOrder[
            syntheticSession.rediscoverIdx % syntheticRediscoverOrder.length
          ];
        const found =
          all.find(
            (v) => v.copy.id === candidateId && v.copy.id !== featured?.copy.id
          ) ?? all.find((v) => v.copy.id !== featured?.copy.id) ?? null;
        rediscover = found;
      }

      const recentTraces = _traces.slice(0, 3).map((t) => ({
        ...t,
        copyView: all.find((v) => v.copy.id === t.copyId)!,
      }));

      return {
        isSynthetic: true,
        featured,
        rediscover,
        rediscoverDismissed: syntheticSession.rediscoverDismissed,
        recentTraces,
        totalCopies: all.length,
        physicalCount: all.filter((v) => v.copy.kind === "physical").length,
        digitalCount: all.filter((v) => v.copy.kind === "digital").length,
      };
    },

    async pinDeskCopy(copyId: string | null): Promise<void> {
      currentSession().featuredCopyId = copyId;
    },

    async cycleRediscover(): Promise<void> {
      const sess = currentSession();
      sess.rediscoverDismissed = false;
      sess.rediscoverIdx += 1;
    },

    async dismissRediscover(): Promise<void> {
      currentSession().rediscoverDismissed = true;
    },
  };
}

export const collectionApi = createCollectionApi();
