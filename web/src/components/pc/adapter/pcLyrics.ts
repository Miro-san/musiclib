import { fetchPopLyrics } from "../../../api/popGalleryApi.ts";
import type { ApiPopTrackLyrics, DataSourceMode } from "../../../types/collection.ts";

export type PcResolvedLyrics = {
  text: string;
  rawSource: string;
  sourceLabel: string;
};

const LRC_META_RE = /^\[(ti|ar|al|by|offset|re|ve|length):[^\]]*\]$/i;
const LRC_LINE_TS_RE = /\[\d{1,2}:\d{2}(?::\d{2})?(?:[.,]\d{1,3})?\]/g;
const LRC_WORD_TS_RE = /<\d{1,2}:\d{2}(?::\d{2})?(?:[.,]\d{1,3})?>/g;

/**
 * Strips both classic line-level LRC timestamps (`[mm:ss.xx]`) and enhanced
 * word-level LRC timestamps (`<mm:ss.xxx>`), plus LRC metadata tags.
 * Keeps paragraph spacing intact while collapsing redundant blank lines.
 */
export function stripPcLrcTimestamps(raw: string): string {
  if (!raw) return "";
  const lines = raw.replace(/\r\n/g, "\n").split("\n");
  const out: string[] = [];

  for (const line of lines) {
    const trimmed = line.trim();
    if (LRC_META_RE.test(trimmed)) continue;
    const stripped = trimmed
      .replace(LRC_LINE_TS_RE, "")
      .replace(LRC_WORD_TS_RE, "")
      .replace(/[ \t]{2,}/g, " ")
      .trim();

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

export function formatLyricSourceLabel(source?: string): string {
  switch (source) {
    case "manual":
      return "手工录入";
    case "local_file":
      return "本地歌词文件";
    case "embedded_tag":
      return "音频内嵌标签";
    case "lrclib":
      return "LRCLIB";
    default:
      return source ? source.trim() : "";
  }
}

const SYNTHETIC_LYRICS_MAP: Record<
  string,
  { plain_text?: string; synced_lrc?: string; source: ApiPopTrackLyrics["source"] }
> = {
  "rel-for-you:1:1": {
    synced_lrc: [
      "[ti:Sparkle]",
      "[ar:山下達郎]",
      "[00:00.00]<00:00.00>（电吉他切音前奏渐起，夏日光感铺满声场）",
      "[00:18.40]<00:18.40>海风掠过<00:20.10>午后的<00:21.50>公路",
      "[00:24.80]<00:24.80>玻璃反射着<00:26.90>清澈的<00:28.20>天色",
      "",
      "[00:42.10]<00:42.10>合成器与和声<00:45.00>轻盈叠合",
      "[00:49.60]留白处仍能听见鼓点弹性",
    ].join("\n"),
    source: "local_file",
  },
  "rel-for-you:1:2": {
    plain_text: [
      "（离线演示歌词摘要 · Music Book）",
      "",
      "黄昏街角的唱片店亮起暖灯，",
      "铜管与贝斯线条并排滑入晚风。",
    ].join("\n"),
    source: "embedded_tag",
  },
  "rel-fuzao:1:1": {
    plain_text: [
      "（离线演示歌词摘要 · 无常）",
      "",
      "鼓点悬在极简的合成器织体上方，",
      "人声在冷冽与柔韧之间缓慢转身。",
    ].join("\n"),
    source: "manual",
  },
  "rel-fuzao:1:2": {
    plain_text: [
      "（离线演示歌词摘要 · 浮躁）",
      "",
      "吉他回授拉开空间，",
      "短促的吟唱反复切开静默。",
    ].join("\n"),
    source: "lrclib",
  },
  "rel-ir:1:3": {
    plain_text: [
      "（离线演示歌词摘要 · Nude）",
      "",
      "贝斯低频托住整片弦乐呼吸，",
      "克制的假声在高处停留片刻后落下。",
    ].join("\n"),
    source: "local_file",
  },
  "rel-ir:1:4": {
    synced_lrc: [
      "[00:00.00]（离线演示歌词摘要 · Weird Fishes / Arpeggi）",
      "[00:12.00]<00:12.00>三把吉他<00:14.20>交错织出<00:16.50>不断上扬的琶音",
      "[00:26.00]鼓组紧贴脉冲推进，直至声场豁然打开",
    ].join("\n"),
    source: "embedded_tag",
  },
  "rel-loveless:1:1": {
    plain_text: [
      "（离线演示歌词摘要 · Only Shallow）",
      "",
      "四拍鼓击之后，失真音墙骤然铺开，",
      "柔软的旋律线条埋在明亮泛音里缓缓漂浮。",
    ].join("\n"),
    source: "lrclib",
  },
  "rel-dsotm:1:2": {
    plain_text: [
      "（离线演示歌词摘要 · Breathe）",
      "",
      "滑棒吉他与和声从心跳余音中浮出，",
      "为整张无缝衔接的专辑拉开从容序幕。",
    ].join("\n"),
    source: "manual",
  },
  "rel-holv:1:3": {
    plain_text: [
      "（离线演示歌词摘要 · Heaven or Las Vegas）",
      "",
      "人声如明亮乐器悬浮在合唱效果器之上，",
      "鼓机与贝斯保持柔和而稳定的前行。",
    ].join("\n"),
    source: "local_file",
  },
};

const defaultCache = new Map<string, PcResolvedLyrics | null>();

export function clearPcLyricsCache(): void {
  defaultCache.clear();
}

export async function resolvePcTrackLyrics(params: {
  dataSource: DataSourceMode;
  releaseId: string;
  discNumber: number;
  trackNumber: number;
  fetchImpl?: (
    releaseId: string,
    disc: number,
    track: number
  ) => Promise<ApiPopTrackLyrics | null>;
  cache?: Map<string, PcResolvedLyrics | null>;
}): Promise<PcResolvedLyrics | null> {
  const { dataSource, releaseId, discNumber, trackNumber } = params;
  const cache = params.cache ?? defaultCache;
  const cacheKey = `${dataSource}:${releaseId}:${discNumber}:${trackNumber}`;
  if (cache.has(cacheKey)) {
    return cache.get(cacheKey) ?? null;
  }

  let rawRow:
    | Pick<ApiPopTrackLyrics, "plain_text" | "synced_lrc" | "source">
    | null = null;

  if (dataSource === "synthetic") {
    rawRow =
      SYNTHETIC_LYRICS_MAP[`${releaseId}:${discNumber}:${trackNumber}`] ?? null;
  } else {
    if (!releaseId) return null;
    const loader = params.fetchImpl ?? fetchPopLyrics;
    rawRow = await loader(releaseId, discNumber, trackNumber);
  }

  if (!rawRow) {
    cache.set(cacheKey, null);
    return null;
  }

  const plain = rawRow.plain_text?.trim() ?? "";
  const synced = rawRow.synced_lrc?.trim() ?? "";
  const text =
    plain.length > 0 ? stripPcLrcTimestamps(plain) : stripPcLrcTimestamps(synced);

  if (!text) {
    cache.set(cacheKey, null);
    return null;
  }

  const resolved: PcResolvedLyrics = {
    text,
    rawSource: rawRow.source ?? "",
    sourceLabel: formatLyricSourceLabel(rawRow.source),
  };
  cache.set(cacheKey, resolved);
  return resolved;
}
