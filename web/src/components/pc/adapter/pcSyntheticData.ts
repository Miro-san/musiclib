import type {
  PcMediaFormat,
  PcRecordAlbum,
  PcRecordCopy,
  PcSyntheticTier,
} from "../types.ts";

const TONES = [
  "cobalt",
  "ochre",
  "terracotta",
  "plum",
  "rose",
  "sage",
  "slate",
  "indigo",
] as const;

const GLOW_BY_TONE: Record<string, [number, number, number]> = {
  cobalt: [56, 128, 204],
  ochre: [185, 115, 67],
  terracotta: [180, 94, 67],
  plum: [125, 102, 142],
  rose: [169, 82, 122],
  sage: [76, 140, 128],
  slate: [103, 112, 135],
  indigo: [93, 89, 148],
};

const MEDIA_LABELS: Record<PcMediaFormat, string> = {
  Vinyl: "黑胶",
  CD: "CD",
  Cassette: "磁带",
  Digital: "数字",
};

export function yearToDecade(year: number | null): string {
  if (year === null || Number.isNaN(year)) return "缺年份";
  const d = Math.floor(year / 10) * 10;
  if (d < 1950) return "1950s";
  if (d > 2020) return "2020s";
  return `${d}s`;
}

function artistGroupFromSortKey(sortKey: string): string {
  const first = sortKey.trim().charAt(0).toUpperCase();
  if (first >= "A" && first <= "Z") return first;
  return "#";
}

export function formatHoldingsSummary(copies: PcRecordCopy[]): {
  booth: string;
  card: string;
} {
  const counts: Record<PcMediaFormat, number> = {
    Vinyl: 0,
    CD: 0,
    Cassette: 0,
    Digital: 0,
  };
  for (const c of copies) {
    if (c.medium) counts[c.medium] += 1;
  }
  const order: PcMediaFormat[] = ["Vinyl", "CD", "Cassette", "Digital"];
  const boothParts = order
    .filter((m) => counts[m] > 0)
    .map((m) => `${MEDIA_LABELS[m]} ${counts[m]}`);
  const cardParts = order
    .filter((m) => counts[m] > 0)
    .map((m) => `${MEDIA_LABELS[m]} ×${counts[m]}`);
  return {
    booth: `共 ${copies.length} 份藏品${boothParts.length ? ` · ${boothParts.join(" · ")}` : ""}`,
    card: cardParts.join(" · "),
  };
}

type RawSyntheticAlbum = Omit<
  PcRecordAlbum,
  "decade" | "artistGroup" | "mediaSet"
>;

function finalizeSyntheticAlbum(raw: RawSyntheticAlbum): PcRecordAlbum {
  const mediaSet = new Set<PcMediaFormat>();
  for (const c of raw.copies) {
    if (c.medium) mediaSet.add(c.medium);
  }
  return {
    ...raw,
    decade: yearToDecade(raw.year),
    artistGroup: artistGroupFromSortKey(raw.artistSortKey),
    mediaSet,
  };
}

/**
 * 12 curated visual verification albums (4 real covers from web/public/covers/
 * + 8 desaturated paper-grain placeholders). Zero AI-slop / self-referential notes.
 */
const VISUAL_RAW_ALBUMS: RawSyntheticAlbum[] = [
  {
    id: "kind-of-blue",
    title: "Kind of Blue",
    artist: "Miles Davis",
    artistSortKey: "miles davis",
    aliases: ["Miles Davis", "MD", "迈尔斯戴维斯", "maiersi"],
    initials: "md",
    year: 1959,
    label: "Columbia",
    addedSortKey: "2026-12-20",
    factLabel: "上次看到这里",
    coverUrl: "/covers/kob.jpg",
    dominantRgb: [56, 128, 204],
    placeholderTone: "cobalt",
    albumNote:
      "1959 年春在哥伦比亚 30 街教堂录音棚录制。对比 CL 1355 单声道首压与 MFSL 45RPM 重刻，声场与厚度完全是两种听感，因此保留三份作长期参照。",
    copies: [
      {
        copyId: "kind-of-blue-copy-1",
        releaseId: "rel-kob-mofi",
        inventoryNo: "KOB-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "2010 MFSL 45RPM 2LP",
        label: "Mobile Fidelity Sound Lab",
        catalogCode: "MFSL 2-45011",
        catalogDisplay: "Mobile Fidelity Sound Lab · MFSL 2-45011 · 2010",
        releaseYear: 2010,
        releaseStatus: "confirmed",
        note: "限量编号版，底噪极低，动态从容。平日坐下完整听完 A/B 面时的首选。",
        ripPaths: [],
        playable: false,
      },
      {
        copyId: "kind-of-blue-copy-2",
        releaseId: "rel-kob-59",
        inventoryNo: "KOB-02",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#2",
        role: "首压留存",
        edition: "1959 Columbia Six-Eye Mono",
        label: "Columbia",
        catalogCode: "CL 1355",
        catalogDisplay: "Columbia · CL 1355 · 1959 美版单声道",
        releaseYear: 1959,
        releaseStatus: "confirmed",
        selfDeclaredText: "品相 VG+（封套边缘轻磨） · 自述 · 未验证",
        note: "早期六眼单声道压片，中频密实温润，深夜小音量播放时气氛最贴近现场。",
        ripPaths: [],
        playable: false,
      },
      {
        copyId: "kind-of-blue-copy-3",
        releaseId: "rel-kob-97",
        inventoryNo: "KOB-03",
        kind: "physical",
        medium: "CD",
        indexLabel: "#3",
        role: "标准参照",
        edition: "1997 Sony Legacy 修正音高版",
        label: "Columbia / Legacy",
        catalogCode: "CK 64935",
        catalogDisplay: "Columbia / Legacy · CK 64935 · 1997",
        releaseYear: 1997,
        releaseStatus: "confirmed",
        note: "修正了早年母带 A 面偏快的问题，用作日常对照版本与数字抓轨来源。",
        attachedRipLabel: "EAC FLAC 16/44.1",
        ripPaths: [
          "/NAS/Music/Miles Davis/1959 - Kind of Blue [CK 64935 EAC]/01 - So What.flac",
        ],
        playable: true,
        scanStatusText: "可播放 · 单份（NAS）",
      },
    ],
  },
  {
    id: "for-you",
    title: "For You",
    artist: "山下達郎",
    artistSortKey: "yamashita tatsuro",
    aliases: [
      "山下達郎",
      "山下达郎",
      "Yamashita Tatsuro",
      "Tatsuro Yamashita",
      "ysdl",
      "yt",
    ],
    initials: "yt",
    year: 1982,
    label: "Air Records",
    addedSortKey: "2026-12-19",
    factLabel: "最新入藏",
    dominantRgb: [47, 134, 196],
    placeholderTone: "cobalt",
    albumNote:
      "八十年代东京都会流行的晴空感标杆，从开场吉他切音到人声和声都保持极高密度与清爽空气感，整张没有废曲。",
    copies: [
      {
        copyId: "for-you-copy-1",
        releaseId: "rel-for-you",
        inventoryNo: "FY-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "1982 日版初压黑胶",
        label: "Air Records",
        catalogCode: "RAL-8801",
        catalogDisplay: "Air Records · RAL-8801 · 1982（附原版内页与歌词纸）",
        releaseYear: 1982,
        releaseStatus: "confirmed",
        note: "Sparkle 前奏吉他声像利落，鼓点弹性十足。入夏后的傍晚常先放这张开场。",
        attachedRipLabel: "唱机录轨 24/96 FLAC",
        ripPaths: [
          "/NAS/Music/Yamashita Tatsuro/1982 - For You [RAL-8801]/01 - Sparkle.flac",
        ],
        playable: true,
        scanStatusText: "可播放 · 已双备份",
      },
    ],
  },
  {
    id: "somethin-else",
    title: "Somethin' Else",
    artist: "Cannonball Adderley",
    artistSortKey: "cannonball adderley",
    aliases: ["Cannonball Adderley", "CA", "Miles Davis"],
    initials: "ca",
    year: 1958,
    label: "Blue Note",
    addedSortKey: "2026-12-18",
    factLabel: "最新入藏",
    coverUrl: "/covers/somethin.jpg",
    dominantRgb: [67, 144, 174],
    placeholderTone: "sage",
    albumNote:
      "虽署名 Cannonball Adderley，Miles Davis 的弱音小号同样贯穿核心。Autumn Leaves 的呼吸与停顿几乎无可替代。",
    copies: [
      {
        copyId: "somethin-else-copy-1",
        releaseId: "rel-somethin",
        inventoryNo: "SE-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "2021 Classic Vinyl 180g Reissue",
        label: "Blue Note",
        catalogCode: "BST 1595",
        catalogDisplay: "Blue Note · BST 1595 · 2021（Kevin Gray 刻片）",
        releaseYear: 2021,
        releaseStatus: "confirmed",
        note: "全模拟重刻动态开阔，铜管光泽克制不刺耳，性价比较高的一版日常盘。",
        ripPaths: [],
        playable: false,
      },
    ],
  },
  {
    id: "fu-zao",
    title: "浮躁",
    artist: "王菲",
    artistSortKey: "wang fei",
    aliases: ["王菲", "wangfei", "wang fei", "Faye Wong", "wf", "fw"],
    initials: "wf",
    year: 1996,
    label: "新艺宝",
    addedSortKey: "2026-12-17",
    factLabel: "最新入藏",
    dominantRgb: [180, 94, 67],
    placeholderTone: "terracotta",
    albumNote:
      "九十年代华语唱片里少有的高度个人化作品，张亚东与 Cocteau Twins 的织体在冷冽与温热之间保持着精妙张力。",
    copies: [
      {
        copyId: "fu-zao-copy-1",
        releaseId: "rel-fuzao",
        inventoryNo: "FZ-01",
        kind: "physical",
        medium: "CD",
        indexLabel: "#1",
        role: "主听盘",
        edition: "1996 港版首版 CD",
        label: "Cinepoly",
        catalogCode: "533 031-2",
        catalogDisplay: "Cinepoly · 533 031-2 · 1996 港版首压",
        releaseYear: 1996,
        releaseStatus: "confirmed",
        note: "保留完整折叠歌词册，声场通透干净，没有后期响度战争压缩。",
        attachedRipLabel: "EAC FLAC 16/44.1",
        ripPaths: [
          "/NAS/Music/Faye Wong/1996 - 浮躁 [533 031-2 EAC]/01 - 无常.flac",
        ],
        playable: true,
        scanStatusText: "可播放 · 已双备份",
      },
    ],
  },
  {
    id: "blue-train",
    title: "Blue Train",
    artist: "John Coltrane",
    artistSortKey: "john coltrane",
    aliases: ["John Coltrane", "JC", "Trane"],
    initials: "jc",
    year: 1957,
    label: "Blue Note",
    addedSortKey: "2026-12-16",
    factLabel: "最新入藏",
    coverUrl: "/covers/bluetrain.jpg",
    dominantRgb: [46, 111, 158],
    placeholderTone: "cobalt",
    albumNote:
      "Coltrane 在 Blue Note 留下的唯一正式领衔专辑，硬波普推进力极其饱满。",
    copies: [
      {
        copyId: "blue-train-copy-1",
        releaseId: "rel-bt-lp",
        inventoryNo: "BT-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "2022 Tone Poet Mono Edition",
        label: "Blue Note",
        catalogCode: "BLP 1577",
        catalogDisplay: "Blue Note · BLP 1577 · 2022 单声道",
        releaseYear: 2022,
        releaseStatus: "confirmed",
        note: "萨克斯线条结实，低音提琴轮指清晰。",
        ripPaths: [],
        playable: false,
      },
      {
        copyId: "blue-train-copy-2",
        releaseId: "rel-bt-cd",
        inventoryNo: "BT-02",
        kind: "physical",
        medium: "CD",
        indexLabel: "#2",
        role: "标准参照",
        edition: "2003 RVG Edition CD",
        label: "Blue Note",
        catalogCode: "7243 5 91721 2 5",
        catalogDisplay: "Blue Note · 7243 5 91721 2 5 · 2003",
        releaseYear: 2003,
        releaseStatus: "confirmed",
        note: "外出与工作间比对使用。",
        attachedRipLabel: "EAC FLAC 16/44.1",
        ripPaths: [
          "/NAS/Music/John Coltrane/1957 - Blue Train [RVG EAC]/01 - Blue Train.flac",
        ],
        playable: true,
        scanStatusText: "可播放 · 单份（NAS）",
      },
    ],
  },
  {
    id: "undercurrent",
    title: "Undercurrent",
    artist: "Bill Evans & Jim Hall",
    artistSortKey: "bill evans",
    aliases: ["Bill Evans", "Jim Hall", "BE"],
    initials: "be",
    year: 1962,
    label: "United Artists",
    addedSortKey: "2026-12-15",
    factLabel: "最新入藏",
    coverUrl: "/covers/undercurrent.jpg",
    dominantRgb: [111, 115, 124],
    placeholderTone: "slate",
    albumNote:
      "钢琴与吉他的二重奏像在水下呼吸，My Funny Valentine 的推进克制又极具张力。",
    copies: [
      {
        copyId: "undercurrent-copy-1",
        releaseId: "rel-uc",
        inventoryNo: "UC-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "2012 Analogue Productions 180g",
        label: "United Artists Jazz",
        catalogCode: "UAJS 15003",
        catalogDisplay: "United Artists Jazz · UAJS 15003 · 2012",
        releaseYear: 2012,
        releaseStatus: "confirmed",
        note: "吉他泛音与钢琴踏板余韵层次分明。",
        ripPaths: [],
        playable: false,
      },
    ],
  },
  {
    id: "aja",
    title: "Aja",
    artist: "Steely Dan",
    artistSortKey: "steely dan",
    aliases: ["Steely Dan", "SD"],
    initials: "sd",
    year: 1977,
    label: "ABC Records",
    addedSortKey: "2026-12-14",
    factLabel: "最新入藏",
    dominantRgb: [125, 102, 116],
    placeholderTone: "plum",
    albumNote:
      "录音工程与编曲精准度的常青试金石，Steve Gadd 在同名曲后半段的鼓独奏至今百听不厌。",
    copies: [
      {
        copyId: "aja-copy-1",
        releaseId: "rel-aja",
        inventoryNo: "AJ-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "1977 US AB-1006 初压",
        label: "ABC Records",
        catalogCode: "AB-1006",
        catalogDisplay: "ABC Records · AB-1006 · 1977",
        releaseYear: 1977,
        releaseStatus: "confirmed",
        note: "早期 AB 编号压片，中高频顺滑不燥。",
        ripPaths: [],
        playable: false,
      },
    ],
  },
  {
    id: "in-rainbows",
    title: "In Rainbows",
    artist: "Radiohead",
    artistSortKey: "radiohead",
    aliases: ["Radiohead", "RH"],
    initials: "rh",
    year: 2007,
    label: "XL Recordings",
    addedSortKey: "2026-12-13",
    factLabel: "最新入藏",
    dominantRgb: [193, 106, 57],
    placeholderTone: "ochre",
    albumNote:
      "冷峻电子架构里长出极有温度的吉他与人声，Weird Fishes 与 Nude 的编排堪称典范。",
    copies: [
      {
        copyId: "in-rainbows-copy-1",
        releaseId: "rel-ir",
        inventoryNo: "IR-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "2007 XL 45RPM 盒装版",
        label: "XL Recordings",
        catalogCode: "XLLP 324",
        catalogDisplay: "XL Recordings · XLLP 324 · 2007",
        releaseYear: 2007,
        releaseStatus: "confirmed",
        note: "重磅 45 转双盘版，鼓组瞬态紧实。",
        ripPaths: [],
        playable: false,
      },
    ],
  },
  {
    id: "loveless",
    title: "Loveless",
    artist: "My Bloody Valentine",
    artistSortKey: "my bloody valentine",
    aliases: ["My Bloody Valentine", "MBV"],
    initials: "mbv",
    year: 1991,
    label: "Creation",
    addedSortKey: "2026-12-12",
    factLabel: "最新入藏",
    dominantRgb: [169, 82, 122],
    placeholderTone: "rose",
    albumNote:
      "失真音墙背后藏着极其柔软的旋律线条，适合略微推高音量体会空气颤动。",
    copies: [
      {
        copyId: "loveless-copy-1",
        releaseId: "rel-loveless",
        inventoryNo: "LV-01",
        kind: "physical",
        medium: "CD",
        indexLabel: "#1",
        role: "主听盘",
        edition: "1991 Creation UK 首版 CD",
        label: "Creation",
        catalogCode: "CRECD 060",
        catalogDisplay: "Creation · CRECD 060 · 1991 英版",
        releaseYear: 1991,
        releaseStatus: "confirmed",
        note: "高频绵密而不刺耳，保留早期压盘动态。",
        attachedRipLabel: "EAC FLAC 16/44.1",
        ripPaths: [
          "/NAS/Music/My Bloody Valentine/1991 - Loveless [CRECD 060 EAC]/01 - Only Shallow.flac",
        ],
        playable: true,
        scanStatusText: "可播放 · 单份（NAS）",
      },
    ],
  },
  {
    id: "merry-christmas-mr-lawrence",
    title: "Merry Christmas Mr. Lawrence",
    artist: "坂本龍一",
    artistSortKey: "sakamoto ryuichi",
    aliases: [
      "坂本龍一",
      "坂本龙一",
      "Ryuichi Sakamoto",
      "Sakamoto",
      "sbmly",
      "rs",
      "sr",
    ],
    initials: "sr",
    year: 1983,
    label: "London Records",
    addedSortKey: "2026-12-11",
    factLabel: "最新入藏",
    dominantRgb: [93, 89, 148],
    placeholderTone: "indigo",
    albumNote:
      "五声音阶与早期合成器质感交织，主题曲每次响起都带着克制的冬日氛围。",
    copies: [
      {
        copyId: "mcml-copy-1",
        releaseId: "rel-mcml",
        inventoryNo: "MC-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "1983 日版初压",
        label: "London Records",
        catalogCode: "L28N 1008",
        catalogDisplay: "London Records · L28N 1008 · 1983",
        releaseYear: 1983,
        releaseStatus: "confirmed",
        note: "带原版侧标与解说书。",
        ripPaths: [],
        playable: false,
      },
    ],
  },
  {
    id: "dark-side-of-the-moon",
    title: "The Dark Side of the Moon",
    artist: "Pink Floyd",
    artistSortKey: "pink floyd",
    aliases: ["Pink Floyd", "PF"],
    initials: "pf",
    year: 1973,
    label: "Harvest",
    addedSortKey: "2026-12-10",
    factLabel: "最新入藏",
    dominantRgb: [94, 104, 132],
    placeholderTone: "slate",
    albumNote: "无缝衔接的概念唱片范本，空间声像设计至今依然令人着迷。",
    copies: [
      {
        copyId: "dsotm-copy-1",
        releaseId: "rel-dsotm",
        inventoryNo: "DS-01",
        kind: "physical",
        medium: "CD",
        indexLabel: "#1",
        role: "标准参照",
        edition: "1984 黑三角早期 CD",
        label: "Harvest / EMI",
        catalogCode: "CDP 7 46001 2",
        catalogDisplay: "Harvest / EMI · CDP 7 46001 2 · 1984",
        releaseYear: 1984,
        releaseStatus: "confirmed",
        note: "动态保留完整，音色宽松自然。",
        attachedRipLabel: "EAC FLAC 16/44.1",
        ripPaths: [
          "/NAS/Music/Pink Floyd/1973 - Dark Side of the Moon [CP35-3017 EAC]/02 - Breathe.flac",
        ],
        playable: true,
        scanStatusText: "可播放 · 单份（NAS）",
      },
    ],
  },
  {
    id: "heaven-or-las-vegas",
    title: "Heaven or Las Vegas",
    artist: "Cocteau Twins",
    artistSortKey: "cocteau twins",
    aliases: ["Cocteau Twins", "CT"],
    initials: "ct",
    year: 1990,
    label: "4AD",
    addedSortKey: "2026-12-09",
    factLabel: "最新入藏",
    dominantRgb: [154, 91, 124],
    placeholderTone: "rose",
    albumNote:
      "Dream Pop 的巅峰之作，人声化作最明亮的乐器悬浮在合唱效果器之上。",
    copies: [
      {
        copyId: "holv-copy-1",
        releaseId: "rel-holv",
        inventoryNo: "HL-01",
        kind: "physical",
        medium: "Vinyl",
        indexLabel: "#1",
        role: "主听盘",
        edition: "1990 UK 4AD 初压",
        label: "4AD",
        catalogCode: "CAD 0012",
        catalogDisplay: "4AD · CAD 0012 · 1990 英版",
        releaseYear: 1990,
        releaseStatus: "confirmed",
        note: "高频飘逸却不干涩，与后期重刻版相比中频更润泽。",
        ripPaths: [],
        playable: false,
      },
    ],
  },
];

let cachedScaleAlbums: PcRecordAlbum[] | null = null;

function buildScaleAlbums(): PcRecordAlbum[] {
  const base = VISUAL_RAW_ALBUMS.map(finalizeSyntheticAlbum);

  const artistCatalog = [
    { artist: "Art Blakey", sort: "art blakey", aliases: ["Jazz Messengers"], init: "ab", label: "Blue Note", prefix: "BLP" },
    { artist: "Aphex Twin", sort: "aphex twin", aliases: ["Richard D. James", "AFX"], init: "at", label: "Warp", prefix: "WARP" },
    { artist: "B.B. King", sort: "b.b. king", aliases: ["BB King"], init: "bbk", label: "ABC-Paramount", prefix: "ABCS" },
    { artist: "Björk", sort: "bjork", aliases: ["Bjork", "比约克"], init: "bj", label: "One Little Indian", prefix: "TPLP" },
    { artist: "Boards of Canada", sort: "boards of canada", aliases: ["BoC"], init: "boc", label: "Warp", prefix: "WARPLP" },
    { artist: "Bob Dylan", sort: "bob dylan", aliases: ["鲍勃迪伦"], init: "bd", label: "Columbia", prefix: "CS" },
    { artist: "陈奕迅", sort: "chen yixun", aliases: ["chenyixun", "Eason Chan", "cyx"], init: "cyx", label: "英皇", prefix: "EEG" },
    { artist: "Charles Mingus", sort: "charles mingus", aliases: ["Mingus"], init: "cm", label: "Impulse!", prefix: "A-" },
    { artist: "Chet Baker", sort: "chet baker", aliases: ["Baker"], init: "cb", label: "Pacific Jazz", prefix: "PJ" },
    { artist: "崔健", sort: "cui jian", aliases: ["cuijian", "cj"], init: "cj", label: "中国唱片", prefix: "CCD" },
    { artist: "Daft Punk", sort: "daft punk", aliases: ["DP"], init: "dp", label: "Virgin", prefix: "V" },
    { artist: "David Bowie", sort: "david bowie", aliases: ["Bowie", "大卫鲍伊"], init: "db", label: "RCA", prefix: "CPL1" },
    { artist: "窦唯", sort: "dou wei", aliases: ["douwei", "dw"], init: "dw", label: "魔岩", prefix: "MRD" },
    { artist: "Ella Fitzgerald", sort: "ella fitzgerald", aliases: ["Ella"], init: "ef", label: "Verve", prefix: "MGV" },
    { artist: "Fleetwood Mac", sort: "fleetwood mac", aliases: ["FM"], init: "fm", label: "Warner Bros.", prefix: "BSK" },
    { artist: "Frank Ocean", sort: "frank ocean", aliases: ["FO"], init: "fo", label: "Boys Don't Cry", prefix: "BDC" },
    { artist: "Fishmans", sort: "fishmans", aliases: ["フィッシュマンズ"], init: "fi", label: "Polydor", prefix: "POCH" },
    { artist: "Herbie Hancock", sort: "herbie hancock", aliases: ["Hancock"], init: "hh", label: "Blue Note", prefix: "BST" },
    { artist: "細野晴臣", sort: "hosono haruomi", aliases: ["Hosono", "细野晴臣", "hh"], init: "hh", label: "Alfa", prefix: "ALR" },
    { artist: "久石譲", sort: "hisaishi joe", aliases: ["Joe Hisaishi", "久石让", "hj"], init: "hj", label: "Tokuma", prefix: "TKCA" },
    { artist: "Iggy Pop", sort: "iggy pop", aliases: ["Stooges"], init: "ip", label: "RCA", prefix: "AFL1" },
    { artist: "J Dilla", sort: "j dilla", aliases: ["Jay Dee", "Dilla"], init: "jd", label: "Stones Throw", prefix: "STH" },
    { artist: "Joni Mitchell", sort: "joni mitchell", aliases: ["JM"], init: "jm", label: "Reprise", prefix: "MS" },
    { artist: "Kendrick Lamar", sort: "kendrick lamar", aliases: ["KL", "KDot"], init: "kl", label: "TDE", prefix: "B00" },
    { artist: "King Crimson", sort: "king crimson", aliases: ["KC"], init: "kc", label: "Island", prefix: "ILPS" },
    { artist: "Kraftwerk", sort: "kraftwerk", aliases: ["发电站"], init: "kw", label: "Kling Klang", prefix: "KL" },
    { artist: "LCD Soundsystem", sort: "lcd soundsystem", aliases: ["LCD"], init: "lcd", label: "DFA", prefix: "DFA" },
    { artist: "林憶蓮", sort: "lin yilian", aliases: ["Sandy Lam", "linyilian", "lyl"], init: "lyl", label: "滚石", prefix: "RD" },
    { artist: "Miles Davis", sort: "miles davis", aliases: ["MD", "迈尔斯戴维斯"], init: "md", label: "Columbia", prefix: "CL" },
    { artist: "Massive Attack", sort: "massive attack", aliases: ["MA"], init: "ma", label: "Virgin", prefix: "WBRLP" },
    { artist: "Nick Drake", sort: "nick drake", aliases: ["ND"], init: "nd", label: "Island", prefix: "ILPS" },
    { artist: "Nina Simone", sort: "nina simone", aliases: ["NS"], init: "ns", label: "Philips", prefix: "PHS" },
    { artist: "Nujabes", sort: "nujabes", aliases: ["Seba Jun"], init: "nj", label: "Hydeout", prefix: "HOR" },
    { artist: "Ornette Coleman", sort: "ornette coleman", aliases: ["OC"], init: "oc", label: "Atlantic", prefix: "SD" },
    { artist: "大貫妙子", sort: "ohnuki taeko", aliases: ["Taeko Ohnuki", "大贯妙子"], init: "ot", label: "Panam", prefix: "GW" },
    { artist: "Patti Smith", sort: "patti smith", aliases: ["PS"], init: "ps", label: "Arista", prefix: "AL" },
    { artist: "Portishead", sort: "portishead", aliases: ["PH"], init: "ph", label: "Go! Beat", prefix: "828" },
    { artist: "Q-Tip", sort: "q-tip", aliases: ["ATCQ"], init: "qt", label: "Arista", prefix: "07822" },
    { artist: "Radiohead", sort: "radiohead", aliases: ["RH", "电台司令"], init: "rh", label: "Parlophone", prefix: "CDP" },
    { artist: "坂本龍一", sort: "sakamoto ryuichi", aliases: ["Sakamoto", "Ryuichi Sakamoto", "坂本龙一", "sbmly"], init: "sr", label: "Midi", prefix: "MDCL" },
    { artist: "椎名林檎", sort: "shiina ringo", aliases: ["Shiina Ringo", "Ringo Shiina"], init: "sr", label: "Toshiba EMI", prefix: "TOCT" },
    { artist: "Sonic Youth", sort: "sonic youth", aliases: ["SY"], init: "sy", label: "DGC", prefix: "DGCD" },
    { artist: "Talk Talk", sort: "talk talk", aliases: ["TT"], init: "tt", label: "EMI", prefix: "PCSD" },
    { artist: "Talking Heads", sort: "talking heads", aliases: ["TH"], init: "th", label: "Sire", prefix: "SRK" },
    { artist: "Thelonious Monk", sort: "thelonious monk", aliases: ["Monk"], init: "tm", label: "Riverside", prefix: "RLP" },
    { artist: "竹内まりや", sort: "takeuchi mariya", aliases: ["Mariya Takeuchi"], init: "tm", label: "Moon", prefix: "MOON" },
    { artist: "宇多田光", sort: "utada hikaru", aliases: ["Utada Hikaru", "Hikaru Utada", "yutian"], init: "uh", label: "EMI", prefix: "TOCT" },
    { artist: "Underworld", sort: "underworld", aliases: ["UW"], init: "uw", label: "Junior Boy's Own", prefix: "JBO" },
    { artist: "Velvet Underground", sort: "velvet underground", aliases: ["VU"], init: "vu", label: "Verve", prefix: "V6-" },
    { artist: "王菲", sort: "wang fei", aliases: ["wangfei", "Faye Wong", "wf"], init: "wf", label: "新艺宝", prefix: "CP-" },
    { artist: "万能青年旅店", sort: "wanneng qingnian lvdian", aliases: ["wqnl", "Omnipotent Youth Society", "万青"], init: "wqnl", label: "独立发行", prefix: "OYS" },
    { artist: "Wayne Shorter", sort: "wayne shorter", aliases: ["WS"], init: "ws", label: "Blue Note", prefix: "BST" },
    { artist: "XTC", sort: "xtc", aliases: ["Andy Partridge"], init: "xtc", label: "Virgin", prefix: "CDV" },
    { artist: "山下達郎", sort: "yamashita tatsuro", aliases: ["Yamashita", "Tatsuro Yamashita", "山下达郎", "yt"], init: "yt", label: "Moon", prefix: "AMCM" },
    { artist: "Yo La Tengo", sort: "yo la tengo", aliases: ["YLT"], init: "ylt", label: "Matador", prefix: "OLE" },
    { artist: "周杰伦", sort: "zhou jielun", aliases: ["Jay Chou", "zhoujielun", "zjl"], init: "zjl", label: "阿尔发", prefix: "ALF" },
    { artist: "Frank Zappa", sort: "zappa frank", aliases: ["Zappa"], init: "zf", label: "Verve", prefix: "V6" },
    { artist: "10cc", sort: "10cc", aliases: ["10cc"], init: "10", label: "Mercury", prefix: "SRM" },
    { artist: "2Pac", sort: "2pac", aliases: ["Tupac"], init: "2p", label: "Death Row", prefix: "DRR" },
    { artist: "808 State", sort: "808 state", aliases: ["808"], init: "808", label: "ZTT", prefix: "ZTT" },
  ];

  const byName = new Map(artistCatalog.map((a) => [a.artist, a]));
  const seeded: Array<{
    title: string;
    artist: string;
    labelOverride?: string;
    year: number | null;
    medium: PcMediaFormat;
    cat: string;
    note: string;
    rip?: string;
  }> = [
    { title: "First Love", artist: "宇多田光", year: 1999, medium: "CD", cat: "TOCT-24067", note: "1999 年日版首压 CD，低频干净。", rip: "/NAS/Music/Utada Hikaru/1999 - First Love [TOCT-24067 EAC]/03 - First Love.flac" },
    { title: "OK Computer", artist: "Radiohead", year: 1997, medium: "CD", cat: "CDP 7243 8 55229 2 5", note: "Paranoid Android 动态起伏利落。", rip: "/NAS/Music/Radiohead/1997 - OK Computer [EAC]/02 - Paranoid Android.flac" },
    { title: "Homogenic", artist: "Björk", year: 1997, medium: "CD", cat: "TPLP 71CD", note: "弦乐与冷硬节拍对撞鲜明。", rip: "/NAS/Music/Bjork/1997 - Homogenic [TPLP 71CD EAC]/01 - Hunter.flac" },
    { title: "Dummy", artist: "Portishead", year: 1994, medium: "CD", cat: "828 522-2", note: "黑胶底噪采样与冷冽女声。", rip: "/NAS/Music/Portishead/1994 - Dummy [EAC]/03 - Sour Times.flac" },
    { title: "黑梦", artist: "窦唯", year: 1994, medium: "CD", cat: "MRD-002", note: "低音线条扎实，夜听耐看。", rip: "/NAS/Music/Dou Wei/1994 - 黑梦 [MRD-002 EAC]/01 - 明天更漫长.flac" },
    { title: "只爱陌生人", artist: "王菲", year: 1999, medium: "CD", cat: "CP-99018", note: "人声录音细腻，留白舒适。", rip: "/NAS/Music/Faye Wong/1999 - 只爱陌生人 [EAC]/02 - 当时的月亮.flac" },
    { title: "天空", artist: "王菲", year: 1994, medium: "CD", cat: "CP-94012", note: "早期压盘气息细节清晰。", rip: "/NAS/Music/Faye Wong/1994 - 天空 [CP-94012 EAC]/01 - 天空.flac" },
    { title: "Milestones", artist: "Miles Davis", year: 1958, medium: "Vinyl", cat: "CL 1193", note: "与 CL 1355 同期的六眼单声道压片。" },
    { title: "Sketches of Spain", artist: "Miles Davis", year: 1960, medium: "Vinyl", cat: "CL 1480", note: "Gil Evans 编曲铜管层次宽阔。" },
    { title: "In a Silent Way", artist: "Miles Davis", year: 1969, medium: "CD", cat: "CK 40580", note: "融合爵士开端。", rip: "/NAS/Music/Miles Davis/1969 - In a Silent Way [EAC]/01 - Shhh.flac" },
    { title: "BTTB", artist: "坂本龍一", year: 1998, medium: "CD", cat: "MDCL-1330", note: "独奏钢琴触键温润。", rip: "/NAS/Music/Ryuichi Sakamoto/1998 - BTTB [MDCL-1330 EAC]/01 - Opus.flac" },
    { title: "1996", artist: "坂本龍一", year: 1996, medium: "CD", cat: "FLCG-3023", note: "三重奏室内乐重编。", rip: "/NAS/Music/Ryuichi Sakamoto/1996 - 1996 [EAC]/02 - Merry Christmas Mr Lawrence.flac" },
    { title: "Giant Steps", artist: "John Coltrane", labelOverride: "Atlantic", year: 1960, medium: "Vinyl", cat: "SD 1311", note: "1960 年 Atlantic 初版，高速三度转调和声。" },
    { title: "A Love Supreme", artist: "John Coltrane", labelOverride: "Impulse!", year: 1965, medium: "Vinyl", cat: "A-77", note: "四乐章组曲，晚间关灯从头听到尾，张力层层推进。", rip: "/NAS/Music/John Coltrane/1965 - A Love Supreme [A-77 EAC]/01 - Acknowledgement.flac" },
    { title: "无名现场录音", artist: "窦唯", year: null, medium: "Cassette", cat: "PRIV-001", note: "年份不详的早期磁带转录。" },
    { title: "无标试听带", artist: "細野晴臣", year: null, medium: "Cassette", cat: "TAPE-014", note: "缺乏精确发行年份信息的白标带。" },
  ];

  const titleWordsA = [
    "Midnight", "Blue", "Quiet", "Silver", "Glass", "Velvet", "Autumn", "Neon",
    "Echo", "Paper", "Distant", "Harbor", "Static", "Warm", "Amber", "Parallel",
    "Nocturne", "Night", "Rain", "Solar", "Soft", "Drift", "Marble", "Transit",
    "暮色", "回声", "静默", "微风", "海岸", "夜曲", "星光", "光影",
  ];
  const titleWordsB = [
    "Sessions", "Suite", "Letters", "Stories", "Motion", "Horizon", "Lines", "Rooms",
    "Signals", "Garden", "Waves", "Frames", "Studies", "Hours", "Sketches", "Roads",
    "Variations", "Memory", "Colors", "Mirrors", "Tapes", "Notes", "Bridges", "Fields",
    "手记", "切片", "练习", "漫游", "电台", "片段", "来信", "投影",
  ];
  const mediaPool: PcMediaFormat[] = [
    "Vinyl",
    "CD",
    "Vinyl",
    "CD",
    "Digital",
    "Cassette",
    "CD",
    "Vinyl",
  ];
  const roles = ["主听盘", "首压留存", "标准参照", "便携备份"];

  const generated: PcRecordAlbum[] = [];

  seeded.forEach((s, i) => {
    const meta = byName.get(s.artist) ?? {
      artist: s.artist,
      sort: s.artist.toLowerCase(),
      aliases: [s.artist],
      init: s.artist.slice(0, 2).toLowerCase(),
      label: s.labelOverride ?? "Blue Note",
      prefix: "CAT",
    };
    const label = s.labelOverride ?? meta.label;
    const idx = base.length + generated.length + 1;
    const tone = TONES[idx % TONES.length];
    const copies: PcRecordCopy[] = [
      {
        copyId: `scale-seed-${i + 1}-copy-1`,
        releaseId: `rel-seed-${i + 1}`,
        inventoryNo: `SD-${String(i + 1).padStart(2, "0")}`,
        kind: s.medium === "Digital" ? "digital" : "physical",
        medium: s.medium,
        indexLabel: "#1",
        role: roles[i % roles.length],
        edition: s.year ? `${s.year} ${s.medium} 版` : `年份未详 ${s.medium} 版`,
        label,
        catalogCode: s.cat,
        catalogDisplay: `${label} · ${s.cat}${s.year ? ` · ${s.year}` : ""}`,
        releaseYear: s.year ?? undefined,
        releaseStatus: "confirmed",
        note: s.note,
        ...(s.rip
          ? {
              attachedRipLabel: "EAC FLAC 16/44.1",
              ripPaths: [s.rip],
              playable: true,
              scanStatusText: "可播放 · 单份（NAS）",
            }
          : { ripPaths: [], playable: false }),
      },
    ];
    generated.push(
      finalizeSyntheticAlbum({
        id: `scale-seed-${i + 1}`,
        title: s.title,
        artist: meta.artist,
        artistSortKey: meta.sort,
        aliases: [...meta.aliases, meta.artist],
        initials: meta.init,
        year: s.year,
        label,
        addedSortKey: `2026-11-${String(Math.max(1, 28 - i)).padStart(2, "0")}`,
        factLabel: "最新入藏",
        dominantRgb: GLOW_BY_TONE[tone],
        placeholderTone: tone,
        albumNote: s.note,
        copies,
      })
    );
  });

  let seed = 42071;
  const rand = () => {
    seed = (seed * 1664525 + 1013904223) >>> 0;
    return seed / 4294967296;
  };

  while (base.length + generated.length < 320) {
    const idx = base.length + generated.length + 1;
    const a = artistCatalog[(idx * 7 + Math.floor(rand() * 11)) % artistCatalog.length];
    const wA = titleWordsA[Math.floor(rand() * titleWordsA.length)];
    const wB = titleWordsB[Math.floor(rand() * titleWordsB.length)];
    const title = `${wA} ${wB}${idx % 17 === 0 ? " II" : ""}`;
    const isMissingYear = idx % 37 === 0 && idx > 40;
    let year: number | null = null;
    if (!isMissingYear) {
      const b = rand();
      if (b < 0.22) year = 1990 + Math.floor(rand() * 10);
      else if (b < 0.36) year = 1980 + Math.floor(rand() * 10);
      else if (b < 0.5) year = 1970 + Math.floor(rand() * 10);
      else if (b < 0.64) year = 1960 + Math.floor(rand() * 10);
      else if (b < 0.72) year = 1953 + Math.floor(rand() * 7);
      else if (b < 0.86) year = 2000 + Math.floor(rand() * 10);
      else if (b < 0.95) year = 2010 + Math.floor(rand() * 10);
      else year = 2020 + Math.floor(rand() * 6);
    }

    let medium = mediaPool[Math.floor(rand() * mediaPool.length)];
    if (year !== null && year >= 1990 && year <= 1999 && rand() < 0.55) {
      medium = "CD";
    }
    const catNum = 1000 + ((idx * 31) % 8999);
    const catCode = `${a.prefix} ${catNum}`;
    const tone = TONES[(idx + Math.floor(rand() * TONES.length)) % TONES.length];
    const copyCount = idx % 6 === 0 ? 2 : 1;
    const copies: PcRecordCopy[] = [];
    for (let c = 0; c < copyCount; c++) {
      const m: PcMediaFormat =
        c === 0 ? medium : medium === "Vinyl" ? "CD" : "Vinyl";
      const code = c === 0 ? catCode : `${a.prefix} ${catNum + c * 11}`;
      const hasRip = m === "CD" && rand() < 0.65;
      const safeArtist = a.sort.replace(/[^a-z0-9 ]/gi, "").trim() || "Artist";
      const safeTitle =
        title.replace(/[^a-z0-9 ]/gi, "").trim() || `Album-${idx}`;
      copies.push({
        copyId: `scale-${idx}-copy-${c + 1}`,
        releaseId: `rel-scale-${idx}-${c + 1}`,
        inventoryNo: `S-${String(idx).padStart(3, "0")}-${c + 1}`,
        kind: m === "Digital" ? "digital" : "physical",
        medium: m,
        indexLabel: `#${c + 1}`,
        role: roles[(idx + c) % roles.length],
        edition: `${year ?? "年份待考"} ${m === "Vinyl" ? "黑胶" : m} ${c === 0 ? "初版" : "再版"}`,
        label: a.label,
        catalogCode: code,
        catalogDisplay: `${a.label} · ${code}${year ? ` · ${year}` : ""}`,
        releaseYear: year ?? undefined,
        releaseStatus: "confirmed",
        note: c === 0 ? "内页与编号保存完整。" : undefined,
        ...(hasRip
          ? {
              attachedRipLabel: "EAC FLAC 16/44.1",
              ripPaths: [
                `/NAS/Music/${safeArtist}/${year ?? "0000"} - ${safeTitle} [${code} EAC]/01 - Track 01.flac`,
              ],
              playable: true,
              scanStatusText: "可播放 · 单份（NAS）",
            }
          : { ripPaths: [], playable: m === "Digital" }),
      });
    }

    const dayOrder = String(1000 - idx).padStart(4, "0");
    generated.push(
      finalizeSyntheticAlbum({
        id: `scale-${idx}`,
        title,
        artist: a.artist,
        artistSortKey: a.sort,
        aliases: [...a.aliases, a.artist],
        initials: a.init,
        year,
        label: a.label,
        addedSortKey: `2025-${dayOrder}`,
        factLabel: "最新入藏",
        dominantRgb: GLOW_BY_TONE[tone],
        placeholderTone: tone,
        copies,
      })
    );
  }

  return base.concat(generated);
}

export function getPcSyntheticAlbums(tier: PcSyntheticTier): PcRecordAlbum[] {
  if (tier === "visual-12") {
    return VISUAL_RAW_ALBUMS.map(finalizeSyntheticAlbum);
  }
  if (!cachedScaleAlbums) {
    cachedScaleAlbums = buildScaleAlbums();
  }
  return cachedScaleAlbums;
}
