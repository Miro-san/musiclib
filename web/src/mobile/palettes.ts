import type { AdaptivePalettePair, MobilePalette } from "./types";

function clamp(n: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, n));
}

function parseHexRgb(input: string | null | undefined): [number, number, number] | null {
  if (!input) return null;
  const trimmed = input.trim();
  const hex = trimmed.replace(/^#/, "");
  if (/^[0-9a-fA-F]{6}$/.test(hex)) {
    return [
      parseInt(hex.slice(0, 2), 16),
      parseInt(hex.slice(2, 4), 16),
      parseInt(hex.slice(4, 6), 16),
    ];
  }
  const csv = trimmed.replace(/^rgba?\(\s*|\s*\)$/gi, "");
  const parts = csv.split(/\s*,\s*/);
  if (parts.length >= 3 && parts.slice(0, 3).every((p) => /^\d{1,3}$/.test(p))) {
    const r = Number(parts[0]);
    const g = Number(parts[1]);
    const b = Number(parts[2]);
    if (r <= 255 && g <= 255 && b <= 255) {
      return [r, g, b];
    }
  }
  return null;
}

function mixRgb(
  a: [number, number, number],
  b: [number, number, number],
  t: number
): [number, number, number] {
  return [
    Math.round(a[0] + (b[0] - a[0]) * t),
    Math.round(a[1] + (b[1] - a[1]) * t),
    Math.round(a[2] + (b[2] - a[2]) * t),
  ];
}

function rgbToHex([r, g, b]: [number, number, number]): string {
  const h = (v: number) => clamp(Math.round(v), 0, 255).toString(16).padStart(2, "0");
  return `#${h(r)}${h(g)}${h(b)}`;
}

function hexToRgba(hex: string, alpha: number): string {
  const rgb = parseHexRgb(hex);
  if (!rgb) return `rgba(227, 234, 244, ${alpha})`;
  return `rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, ${alpha})`;
}

function buildStaticPair(
  dayBase: string,
  dayShell: string,
  daySilk1Rgb: string,
  daySilk2Rgb: string,
  dayAccent: string,
  dayAccentSoftRgb: string,
  dayGlowRgb: string,
  nightBase: string,
  nightShell: string,
  nightSilk1Rgb: string,
  nightSilk2Rgb: string,
  nightAccent: string,
  nightAccentSoftRgb: string,
  nightGlowRgb: string
): AdaptivePalettePair {
  const dayHeroA = rgbToHex(mixRgb(parseHexRgb(dayBase) ?? [220, 230, 242], [255, 255, 255], 0.25));
  const dayHeroB = dayBase;
  const nightHeroA = rgbToHex(mixRgb(parseHexRgb(nightBase) ?? [7, 10, 18], [48, 62, 88], 0.32));
  const nightHeroB = nightBase;

  return {
    day: {
      bg: dayBase,
      shellBg: dayShell,
      silk1: `radial-gradient(ellipse 78% 56% at 16% 12%, rgba(${daySilk1Rgb}, 0.36) 0%, rgba(${daySilk1Rgb}, 0.10) 52%, transparent 78%)`,
      silk2: `radial-gradient(ellipse 70% 54% at 86% 74%, rgba(${daySilk2Rgb}, 0.28) 0%, rgba(${daySilk2Rgb}, 0.07) 54%, transparent 78%)`,
      scrimBottom: `linear-gradient(180deg, ${hexToRgba(dayBase, 0)} 0%, ${hexToRgba(dayBase, 0.78)} 66%, ${hexToRgba(dayBase, 0.96)} 100%)`,
      accent: dayAccent,
      accentSoft: `rgba(${dayAccentSoftRgb}, 0.13)`,
      accentGlow: `rgba(${dayGlowRgb}, 0.26)`,
      heroGrad: `linear-gradient(148deg, ${dayHeroA} 0%, ${dayHeroB} 100%)`,
    },
    night: {
      bg: nightBase,
      shellBg: nightShell,
      silk1: `radial-gradient(ellipse 76% 54% at 18% 12%, rgba(${nightSilk1Rgb}, 0.48) 0%, rgba(${nightSilk1Rgb}, 0.12) 52%, transparent 78%)`,
      silk2: `radial-gradient(ellipse 70% 56% at 86% 74%, rgba(${nightSilk2Rgb}, 0.36) 0%, rgba(${nightSilk2Rgb}, 0.09) 52%, transparent 76%)`,
      scrimBottom: `linear-gradient(180deg, ${hexToRgba(nightBase, 0)} 0%, ${hexToRgba(nightBase, 0.80)} 56%, ${hexToRgba(nightBase, 0.97)} 100%)`,
      accent: nightAccent,
      accentSoft: `rgba(${nightAccentSoftRgb}, 0.19)`,
      accentGlow: `rgba(${nightGlowRgb}, 0.42)`,
      heroGrad: `linear-gradient(148deg, ${nightHeroA} 0%, ${nightHeroB} 100%)`,
    },
  };
}

/**
 * Classical Hall signature palette (V5.3.2):
 * Day: Spruce Mist (#E3ECE7 / #1E5D4A) · Night: Emerald Obsidian (#070D0B / #7EC0A8)
 */
export const CLASSICAL_PALETTE: AdaptivePalettePair = {
  day: {
    bg: "#E3ECE7",
    shellBg: "linear-gradient(162deg, #EEF5F1 0%, #DDEAE3 50%, #EAEFE9 100%)",
    silk1:
      "radial-gradient(ellipse 84% 62% at 16% 10%, rgba(24, 122, 92, 0.44) 0%, rgba(24, 122, 92, 0.14) 48%, transparent 76%)",
    silk2:
      "radial-gradient(ellipse 76% 60% at 86% 74%, rgba(188, 148, 80, 0.34) 0%, rgba(188, 148, 80, 0.10) 50%, transparent 78%)",
    scrimBottom:
      "linear-gradient(180deg, rgba(227, 236, 231, 0) 0%, rgba(227, 236, 231, 0.78) 64%, rgba(227, 236, 231, 0.96) 100%)",
    accent: "#1E5D4A",
    accentSoft: "rgba(30, 93, 74, 0.13)",
    accentGlow: "rgba(30, 93, 74, 0.24)",
    heroGrad: "linear-gradient(148deg, #DCE7E0 0%, #D2E0D8 100%)",
  },
  night: {
    bg: "#070D0B",
    shellBg: "linear-gradient(162deg, #070D0B 0%, #0C1A15 52%, #0B1210 100%)",
    silk1:
      "radial-gradient(ellipse 76% 56% at 18% 14%, rgba(42, 168, 128, 0.48) 0%, rgba(42, 168, 128, 0.12) 52%, transparent 78%)",
    silk2:
      "radial-gradient(ellipse 70% 58% at 86% 78%, rgba(206, 164, 96, 0.32) 0%, rgba(206, 164, 96, 0.08) 52%, transparent 76%)",
    scrimBottom:
      "linear-gradient(180deg, rgba(7, 13, 11, 0) 0%, rgba(7, 13, 11, 0.78) 54%, rgba(7, 13, 11, 0.96) 100%)",
    accent: "#7EC0A8",
    accentSoft: "rgba(126, 192, 168, 0.18)",
    accentGlow: "rgba(126, 192, 168, 0.36)",
    heroGrad: "linear-gradient(148deg, #162E26 0%, #091310 100%)",
  },
};

/**
 * Neutral mist palette for Pop Artists / Recent panes (V5.3.2).
 */
export const POP_NEUTRAL_PALETTE: AdaptivePalettePair = buildStaticPair(
  "#EFF1F4",
  "linear-gradient(162deg, #F8F9FB 0%, #ECEFF3 54%, #F2F4F7 100%)",
  "118,132,148",
  "168,162,152",
  "#3A4E63",
  "58,78,99",
  "118,132,148",
  "#090D14",
  "linear-gradient(162deg, #090D14 0%, #0F1520 52%, #0A0E16 100%)",
  "124,148,176",
  "146,138,128",
  "#9DB8D6",
  "157,184,214",
  "124,148,176"
);

/**
 * Default Pop palette (Kind of Blue Mist — V5.3.2 frozen default).
 */
export const DEFAULT_POP_PALETTE: AdaptivePalettePair = {
  day: {
    bg: "#DCE6F2",
    shellBg: "linear-gradient(162deg, #E8EFF8 0%, #D7E4F3 50%, #E3EAF4 100%)",
    silk1:
      "radial-gradient(ellipse 74% 52% at 16% 12%, rgba(44, 96, 178, 0.34) 0%, rgba(44, 96, 178, 0.09) 52%, transparent 78%)",
    silk2:
      "radial-gradient(ellipse 68% 54% at 86% 74%, rgba(112, 162, 224, 0.28) 0%, rgba(112, 162, 224, 0.07) 54%, transparent 78%)",
    scrimBottom:
      "linear-gradient(180deg, rgba(227, 234, 244, 0) 0%, rgba(227, 234, 244, 0.72) 68%, rgba(227, 234, 244, 0.94) 100%)",
    accent: "#1E4D8C",
    accentSoft: "rgba(30, 77, 140, 0.13)",
    accentGlow: "rgba(42, 98, 184, 0.26)",
    heroGrad: "linear-gradient(148deg, #E4ECF6 0%, #D3E0EF 100%)",
  },
  night: {
    bg: "#050812",
    shellBg: "linear-gradient(162deg, #060A16 0%, #0C1836 50%, #060912 100%)",
    silk1:
      "radial-gradient(ellipse 76% 54% at 18% 12%, rgba(46, 112, 235, 0.52) 0%, rgba(46, 112, 235, 0.12) 52%, transparent 78%)",
    silk2:
      "radial-gradient(ellipse 68% 56% at 84% 70%, rgba(88, 66, 206, 0.40) 0%, rgba(88, 66, 206, 0.09) 52%, transparent 78%)",
    scrimBottom:
      "linear-gradient(180deg, rgba(6, 9, 18, 0) 0%, rgba(6, 9, 18, 0.78) 58%, rgba(6, 9, 18, 0.96) 100%)",
    accent: "#8EC0FF",
    accentSoft: "rgba(142, 192, 255, 0.20)",
    accentGlow: "rgba(120, 174, 255, 0.44)",
    heroGrad: "linear-gradient(148deg, #182942 0%, #0A111D 100%)",
  },
};

export interface DecadeMeta {
  decade: string;
  label: string;
  title: string;
  verdict: string;
  tagline: string;
  startYear: number;
  endYear: number;
  palette: AdaptivePalettePair;
}

export const DECADE_DATA: DecadeMeta[] = [
  {
    decade: "2020s",
    label: "2020s",
    title: "复古回潮与超现实拼贴",
    verdict:
      "复古回潮、超流行与跨语种融合同屏共生；在不确定性与算法碎片化之间，人们重新回到黑胶与整张专辑的慢节奏里。",
    tagline: "复古回潮与超现实拼贴",
    startYear: 2020,
    endYear: 2029,
    palette: buildStaticPair(
      "#EBF0EC",
      "linear-gradient(162deg, #F3F6F3 0%, #E5EDE7 52%, #EDF2EE 100%)",
      "127,166,130",
      "142,168,150",
      "#3B6B46",
      "59,107,70",
      "127,166,130",
      "#08100C",
      "linear-gradient(162deg, #08100C 0%, #0E1D15 52%, #08100C 100%)",
      "74,222,128",
      "110,180,140",
      "#86EFAC",
      "134,239,172",
      "74,222,128"
    ),
  },
  {
    decade: "2010s",
    label: "2010s",
    title: "流媒体重塑与卧室美学",
    verdict:
      "流媒体拆掉了曲风围墙，另类 R&B、独立流行与卧室电音平权生长；音乐越来越贴近个体情绪与耳机里的私人空间。",
    tagline: "流媒体重塑与卧室美学",
    startYear: 2010,
    endYear: 2019,
    palette: buildStaticPair(
      "#F3EBE7",
      "linear-gradient(162deg, #F9F4F1 0%, #EFE4DE 52%, #F4ECE8 100%)",
      "214,136,111",
      "192,136,120",
      "#A84A32",
      "168,74,50",
      "214,136,111",
      "#130A0C",
      "linear-gradient(162deg, #130A0C 0%, #241215 52%, #11090B 100%)",
      "224,108,90",
      "198,118,108",
      "#F6A495",
      "246,164,149",
      "224,108,90"
    ),
  },
  {
    decade: "2000s",
    label: "2000s",
    title: "实体黄昏与千禧冷光",
    verdict:
      "独立摇滚复兴、电子舞曲与千禧流行交错；全球化加速与数字拷贝改写听歌方式，传统唱片工业走向最后的盛夏。",
    tagline: "实体黄昏与千禧冷光",
    startYear: 2000,
    endYear: 2009,
    palette: buildStaticPair(
      "#E7EFF6",
      "linear-gradient(162deg, #F1F6FA 0%, #DFEAF4 52%, #E8F0F7 100%)",
      "107,163,214",
      "144,174,204",
      "#1F5D99",
      "31,93,153",
      "107,163,214",
      "#070E1A",
      "linear-gradient(162deg, #070E1A 0%, #0E1C34 52%, #070D18 100%)",
      "59,130,246",
      "110,160,230",
      "#7CB6FF",
      "124,182,255",
      "59,130,246"
    ),
  },
  {
    decade: "1990s",
    label: "1990s",
    title: "粗粝吉他与自赏迷雾",
    verdict:
      "垃圾摇滚、英伦吉他、Trip-Hop 与华语黄金流行并行；世纪末焦虑与青年亚文化爆发，让声音既粗粝疏离又极度私密。",
    tagline: "粗粝吉他与自赏迷雾",
    startYear: 1990,
    endYear: 1999,
    palette: buildStaticPair(
      "#E8EFEA",
      "linear-gradient(162deg, #F2F6F3 0%, #E1EBE4 52%, #E9F0EB 100%)",
      "94,139,119",
      "146,158,144",
      "#2D5E4A",
      "45,94,74",
      "94,139,119",
      "#12090D",
      "linear-gradient(162deg, #12090D 0%, #26101B 52%, #10080C 100%)",
      "200,62,99",
      "158,74,104",
      "#F28BA5",
      "242,139,165",
      "200,62,99"
    ),
  },
  {
    decade: "1980s",
    label: "1980s",
    title: "合成器霓虹与巨星工业",
    verdict:
      "合成器流行、新浪潮与硬摇滚席卷大众；经济起飞、MTV 奇观与都市霓虹催生了极具舞台野心的巨星时代。",
    tagline: "合成器霓虹与巨星工业",
    startYear: 1980,
    endYear: 1989,
    palette: buildStaticPair(
      "#EFEAF5",
      "linear-gradient(162deg, #F6F3FA 0%, #EAE2F3 52%, #F0EBF6 100%)",
      "194,101,184",
      "124,148,214",
      "#8E2E85",
      "142,46,133",
      "194,101,184",
      "#0D0816",
      "linear-gradient(162deg, #0D0816 0%, #1F1133 52%, #0C0714 100%)",
      "217,70,239",
      "56,189,248",
      "#F08AE8",
      "240,138,232",
      "217,70,239"
    ),
  },
  {
    decade: "1970s",
    label: "1970s",
    title: "模拟黄金与宽广声场",
    verdict:
      "迷幻余韵退去，摇滚、灵魂乐、迪斯科与朋克分道扬镳；社会在理想退潮中转向个人表达，唱片成为一代人的精神避难所。",
    tagline: "模拟黄金与宽广声场",
    startYear: 1970,
    endYear: 1979,
    palette: buildStaticPair(
      "#F2ECE2",
      "linear-gradient(162deg, #F8F4EC 0%, #ECE3D4 52%, #F2ECE1 100%)",
      "217,155,82",
      "184,136,88",
      "#9A5A1A",
      "154,90,26",
      "217,155,82",
      "#120E09",
      "linear-gradient(162deg, #120E09 0%, #241B10 52%, #100C08 100%)",
      "224,142,62",
      "186,126,64",
      "#F2BA6B",
      "242,186,107",
      "224,142,62"
    ),
  },
  {
    decade: "1960s",
    label: "1960s",
    title: "录音室革命与黄金摇滚",
    verdict:
      "单声道向立体声跃迁，民谣、迷幻摇滚与概念专辑把流行音乐推向艺术自觉的高峰。",
    tagline: "录音室革命与黄金摇滚",
    startYear: 1960,
    endYear: 1969,
    palette: buildStaticPair(
      "#F1ECE5",
      "linear-gradient(162deg, #F8F5F0 0%, #EBE3D9 52%, #F2EDE6 100%)",
      "192,138,78",
      "134,158,136",
      "#8A5620",
      "138,86,32",
      "192,138,78",
      "#110E0A",
      "linear-gradient(162deg, #110E0A 0%, #231C12 52%, #0F0C08 100%)",
      "212,154,82",
      "118,162,130",
      "#E8BA78",
      "232,186,120",
      "212,154,82"
    ),
  },
  {
    decade: "1950s",
    label: "1950s",
    title: "冷爵士与黑胶黄金纪元",
    verdict:
      "LP 密纹唱片定型，硬波普与调式爵士在哥伦比亚与 Blue Note 录音棚里留下最纯粹的模拟空气感。",
    tagline: "冷爵士与黑胶黄金纪元",
    startYear: 1950,
    endYear: 1959,
    palette: buildStaticPair(
      "#EAF0F6",
      "linear-gradient(162deg, #F3F6FA 0%, #E1EBF5 52%, #EBF1F7 100%)",
      "64,116,174",
      "146,162,182",
      "#24578C",
      "36,87,140",
      "64,116,174",
      "#080E18",
      "linear-gradient(162deg, #080E18 0%, #101D33 52%, #080D16 100%)",
      "72,136,214",
      "116,148,196",
      "#82B8F4",
      "130,184,244",
      "72,136,214"
    ),
  },
];

export function getDecadePalette(decade: string): AdaptivePalettePair {
  return DECADE_DATA.find((d) => d.decade === decade)?.palette ?? POP_NEUTRAL_PALETTE;
}

export const ERA_LABELS: Record<string, string> = {
  baroque: "巴洛克",
  classical: "古典主义",
  romantic: "浪漫主义",
  modern: "现代派",
  contemporary: "当代",
  other: "其他",
};

export const ROLE_LABELS: Record<string, string> = {
  conductor: "指挥",
  orchestra: "乐团",
  soloist: "独奏",
  ensemble: "室内乐团",
  vocalist: "声乐",
  artist: "演奏家",
};

/**
 * Generates a calm Day/Night Liquid Glass Silk palette from a cover's
 * dominant RGB hex ("#325892") or backend CSV ("50,88,146") / "rgb(...)"
 * string. Falls back to DEFAULT_POP_PALETTE if absent or malformed.
 */
export function buildAdaptivePalette(dominantRgb: string | null | undefined): AdaptivePalettePair {
  const rgb = parseHexRgb(dominantRgb);
  if (!rgb) return DEFAULT_POP_PALETTE;

  // Day: Warm Porcelain mist tinted subtly by the sleeve primary tone.
  const dayBgRgb = mixRgb([240, 243, 247], rgb, 0.14);
  const dayBg = rgbToHex(dayBgRgb);
  const dayTop = rgbToHex(mixRgb([252, 253, 255], rgb, 0.08));
  const dayMid = rgbToHex(mixRgb([236, 240, 246], rgb, 0.18));
  const dayEnd = rgbToHex(mixRgb([242, 244, 248], rgb, 0.12));
  const dayAccentRgb = mixRgb([16, 22, 32], rgb, 0.58);
  const dayAccent = rgbToHex(dayAccentRgb);

  // Night: Obsidian Aurora deep base with luminous Silk glow.
  const nightBgRgb = mixRgb([7, 10, 16], rgb, 0.11);
  const nightBg = rgbToHex(nightBgRgb);
  const nightTop = rgbToHex(mixRgb([6, 9, 15], rgb, 0.10));
  const nightMid = rgbToHex(mixRgb([12, 18, 30], rgb, 0.28));
  const nightEnd = rgbToHex(mixRgb([7, 10, 16], rgb, 0.12));
  const nightAccentRgb = mixRgb([238, 244, 255], rgb, 0.52);
  const nightAccent = rgbToHex(nightAccentRgb);

  const [r, g, b] = rgb;
  const s2r = clamp(r + 34, 0, 255);
  const s2g = clamp(g + 22, 0, 255);
  const s2b = clamp(b - 14, 0, 255);
  const [dr, dg, db] = dayAccentRgb;
  const [nr, ng, nb] = nightAccentRgb;

  const day: MobilePalette = {
    bg: dayBg,
    shellBg: `linear-gradient(162deg, ${dayTop} 0%, ${dayMid} 50%, ${dayEnd} 100%)`,
    silk1: `radial-gradient(ellipse 76% 54% at 16% 12%, rgba(${r}, ${g}, ${b}, 0.34) 0%, rgba(${r}, ${g}, ${b}, 0.09) 52%, transparent 78%)`,
    silk2: `radial-gradient(ellipse 70% 54% at 86% 74%, rgba(${s2r}, ${s2g}, ${s2b}, 0.26) 0%, rgba(${s2r}, ${s2g}, ${s2b}, 0.07) 54%, transparent 78%)`,
    scrimBottom: `linear-gradient(180deg, rgba(${dayBgRgb[0]}, ${dayBgRgb[1]}, ${dayBgRgb[2]}, 0) 0%, rgba(${dayBgRgb[0]}, ${dayBgRgb[1]}, ${dayBgRgb[2]}, 0.74) 66%, rgba(${dayBgRgb[0]}, ${dayBgRgb[1]}, ${dayBgRgb[2]}, 0.95) 100%)`,
    accent: dayAccent,
    accentSoft: `rgba(${dr}, ${dg}, ${db}, 0.13)`,
    accentGlow: `rgba(${r}, ${g}, ${b}, 0.28)`,
    heroGrad: `linear-gradient(148deg, ${dayTop} 0%, ${dayMid} 100%)`,
  };

  const night: MobilePalette = {
    bg: nightBg,
    shellBg: `linear-gradient(162deg, ${nightTop} 0%, ${nightMid} 50%, ${nightEnd} 100%)`,
    silk1: `radial-gradient(ellipse 78% 56% at 18% 12%, rgba(${r}, ${g}, ${b}, 0.48) 0%, rgba(${r}, ${g}, ${b}, 0.12) 52%, transparent 78%)`,
    silk2: `radial-gradient(ellipse 70% 56% at 84% 72%, rgba(${s2r}, ${s2g}, ${s2b}, 0.36) 0%, rgba(${s2r}, ${s2g}, ${s2b}, 0.09) 52%, transparent 76%)`,
    scrimBottom: `linear-gradient(180deg, rgba(${nightBgRgb[0]}, ${nightBgRgb[1]}, ${nightBgRgb[2]}, 0) 0%, rgba(${nightBgRgb[0]}, ${nightBgRgb[1]}, ${nightBgRgb[2]}, 0.78) 56%, rgba(${nightBgRgb[0]}, ${nightBgRgb[1]}, ${nightBgRgb[2]}, 0.96) 100%)`,
    accent: nightAccent,
    accentSoft: `rgba(${nr}, ${ng}, ${nb}, 0.20)`,
    accentGlow: `rgba(${nr}, ${ng}, ${nb}, 0.42)`,
    heroGrad: `linear-gradient(148deg, ${nightMid} 0%, ${nightTop} 100%)`,
  };

  return { day, night };
}
