import type { AdaptivePalettePair, MobilePalette } from "./types";

export const CLASSICAL_PALETTE: AdaptivePalettePair = {
  day: {
    bg: "#E3ECE7",
    orb1: "rgba(30,93,74,0.16)",
    orb2: "rgba(180,148,96,0.13)",
    orb3: "rgba(120,170,152,0.14)",
    accent: "#1E5D4A",
    accentBg: "rgba(30,93,74,0.11)",
    accentLine: "rgba(30,93,74,0.22)",
    heroGrad: "linear-gradient(148deg, #DCE7E0 0%, #D2E0D8 100%)",
  },
  night: {
    bg: "#070D0B",
    orb1: "rgba(44,122,98,0.26)",
    orb2: "rgba(196,158,92,0.16)",
    orb3: "rgba(32,96,78,0.18)",
    accent: "#7EC0A8",
    accentBg: "rgba(126,192,168,0.16)",
    accentLine: "rgba(126,192,168,0.34)",
    heroGrad: "linear-gradient(148deg, #162E26 0%, #091310 100%)",
  },
};

export const POP_NEUTRAL_PALETTE: AdaptivePalettePair = {
  day: {
    bg: "#EFF1F4",
    orb1: "rgba(96,118,144,0.13)",
    orb2: "rgba(176,148,120,0.10)",
    orb3: "rgba(128,150,176,0.11)",
    accent: "#3A4E63",
    accentBg: "rgba(58,78,99,0.10)",
    accentLine: "rgba(58,78,99,0.20)",
    heroGrad: "linear-gradient(148deg, #E8ECF2 0%, #DCE2EB 100%)",
  },
  night: {
    bg: "#090D14",
    orb1: "rgba(90,118,156,0.20)",
    orb2: "rgba(148,124,96,0.12)",
    orb3: "rgba(72,102,138,0.16)",
    accent: "#9DB8D6",
    accentBg: "rgba(157,184,214,0.14)",
    accentLine: "rgba(157,184,214,0.30)",
    heroGrad: "linear-gradient(148deg, #1B2332 0%, #0B0F18 100%)",
  },
};

export const DEFAULT_POP_PALETTE: AdaptivePalettePair = {
  day: {
    bg: "#DCE6F2",
    orb1: "rgba(56,116,200,0.22)",
    orb2: "rgba(180,148,96,0.14)",
    orb3: "rgba(116,164,224,0.18)",
    accent: "#1E4D8C",
    accentBg: "rgba(30,77,140,0.11)",
    accentLine: "rgba(30,77,140,0.24)",
    heroGrad: "linear-gradient(148deg, #D5E2F1 0%, #C4D6EC 100%)",
  },
  night: {
    bg: "#070A12",
    orb1: "rgba(44,104,196,0.34)",
    orb2: "rgba(184,132,72,0.18)",
    orb3: "rgba(62,130,218,0.22)",
    accent: "#8BB6F0",
    accentBg: "rgba(139,182,240,0.16)",
    accentLine: "rgba(139,182,240,0.34)",
    heroGrad: "linear-gradient(148deg, #182942 0%, #0A111D 100%)",
  },
};

export interface DecadeMeta {
  decade: string;
  label: string;
  tagline: string;
  startYear: number;
  endYear: number;
}

export const DECADE_DATA: DecadeMeta[] = [
  { decade: "2020s", label: "2020s", tagline: "近年的实体回归与独立制作", startYear: 2020, endYear: 2029 },
  { decade: "2010s", label: "2010s", tagline: "流媒体前夜与新世代爵士/流行", startYear: 2010, endYear: 2019 },
  { decade: "2000s", label: "2000s", tagline: "CD 黄金尾声与独立摇滚浪潮", startYear: 2000, endYear: 2009 },
  { decade: "1990s", label: "1990s", tagline: "英伦摇滚、另类与华语巅峰", startYear: 1990, endYear: 1999 },
  { decade: "1980s", label: "1980s", tagline: "City Pop、合成器与模拟母带", startYear: 1980, endYear: 1989 },
  { decade: "1970s", label: "1970s", tagline: "黑胶黄金年代与前卫摇滚", startYear: 1970, endYear: 1979 },
  { decade: "1960s", label: "1960s", tagline: "摇滚奠基与早期立体声唱片", startYear: 1960, endYear: 1969 },
];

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

function clamp(n: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, n));
}

function parseHexRgb(hex: string | null | undefined): [number, number, number] | null {
  if (!hex) return null;
  const cleaned = hex.trim().replace(/^#/, "");
  if (!/^[0-9a-fA-F]{6}$/.test(cleaned)) return null;
  return [
    parseInt(cleaned.slice(0, 2), 16),
    parseInt(cleaned.slice(2, 4), 16),
    parseInt(cleaned.slice(4, 6), 16),
  ];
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

/**
 * Generates a calm Day/Night Liquid Glass adaptive palette from a cover's
 * dominant RGB hex string (e.g. "#325892"). Falls back to DEFAULT_POP_PALETTE
 * if the input is absent or malformed.
 */
export function buildAdaptivePalette(dominantRgb: string | null | undefined): AdaptivePalettePair {
  const rgb = parseHexRgb(dominantRgb);
  if (!rgb) return DEFAULT_POP_PALETTE;

  // Day: subtle pastel wash on top of cool paper, high-contrast darkened accent.
  const dayBg = rgbToHex(mixRgb([242, 245, 249], rgb, 0.14));
  const dayHeroA = rgbToHex(mixRgb([238, 242, 247], rgb, 0.20));
  const dayHeroB = rgbToHex(mixRgb([224, 231, 240], rgb, 0.26));
  const dayAccentRgb = mixRgb([16, 22, 32], rgb, 0.58);
  const dayAccent = rgbToHex(dayAccentRgb);

  // Night: deep obsidian tint with luminous softened accent.
  const nightBg = rgbToHex(mixRgb([7, 10, 16], rgb, 0.10));
  const nightHeroA = rgbToHex(mixRgb([18, 24, 36], rgb, 0.34));
  const nightHeroB = rgbToHex(mixRgb([8, 12, 18], rgb, 0.16));
  const nightAccentRgb = mixRgb([238, 244, 255], rgb, 0.52);
  const nightAccent = rgbToHex(nightAccentRgb);

  const [r, g, b] = rgb;
  const [dr, dg, db] = dayAccentRgb;
  const [nr, ng, nb] = nightAccentRgb;

  const day: MobilePalette = {
    bg: dayBg,
    orb1: `rgba(${r},${g},${b},0.22)`,
    orb2: `rgba(${clamp(r + 36, 0, 255)},${clamp(g + 24, 0, 255)},${clamp(b - 18, 0, 255)},0.15)`,
    orb3: `rgba(${clamp(r - 18, 0, 255)},${clamp(g + 30, 0, 255)},${clamp(b + 28, 0, 255)},0.16)`,
    accent: dayAccent,
    accentBg: `rgba(${dr},${dg},${db},0.11)`,
    accentLine: `rgba(${dr},${dg},${db},0.24)`,
    heroGrad: `linear-gradient(148deg, ${dayHeroA} 0%, ${dayHeroB} 100%)`,
  };

  const night: MobilePalette = {
    bg: nightBg,
    orb1: `rgba(${r},${g},${b},0.34)`,
    orb2: `rgba(${clamp(r + 32, 0, 255)},${clamp(g + 16, 0, 255)},${clamp(b - 16, 0, 255)},0.20)`,
    orb3: `rgba(${clamp(r - 12, 0, 255)},${clamp(g + 28, 0, 255)},${clamp(b + 30, 0, 255)},0.22)`,
    accent: nightAccent,
    accentBg: `rgba(${nr},${ng},${nb},0.16)`,
    accentLine: `rgba(${nr},${ng},${nb},0.34)`,
    heroGrad: `linear-gradient(148deg, ${nightHeroA} 0%, ${nightHeroB} 100%)`,
  };

  return { day, night };
}
