import type {
  CmdkResultItem,
  CmdkSectionDefinition,
  GalleryHall,
  PcRecordAlbum,
} from "../types.ts";
import { normalizeLookupKey } from "../adapter/pcRecordAdapter.ts";

export type RecordCmdkContext = {
  albums: PcRecordAlbum[];
  onOpenAlbum: (album: PcRecordAlbum) => void;
  onOpenCopy: (
    album: PcRecordAlbum,
    copyId: string,
    revealRipPath?: boolean
  ) => void;
  onOpenArtist: (artistName: string, artistId?: string, firstAlbum?: PcRecordAlbum) => void;
};

/**
 * Pluggable `⌘K` Section Registry.
 * Stage 4 registers Record Hall sections ONLY (目录号 / 抓轨文件 / 专辑 / 艺人 / 具体藏品 / 手记中提到).
 * Future Stage 5 Classical Hall can append its own `hall: "classical"` sections without editing JSX.
 */
export function createCmdkSectionRegistry<TCtx>() {
  const sections: CmdkSectionDefinition<TCtx>[] = [];

  return {
    register(section: CmdkSectionDefinition<TCtx>): void {
      const existingIdx = sections.findIndex((s) => s.id === section.id);
      if (existingIdx >= 0) sections[existingIdx] = section;
      else sections.push(section);
    },

    getForHall(hall: GalleryHall): CmdkSectionDefinition<TCtx>[] {
      return sections
        .filter((s) => s.hall === "global" || s.hall === hall)
        .sort((a, b) => a.priority - b.priority);
    },

    all(): CmdkSectionDefinition<TCtx>[] {
      return [...sections].sort((a, b) => a.priority - b.priority);
    },
  };
}

function isFileOrPathQuery(rawQuery: string): boolean {
  return /(\.flac|\.wav|\.alac|\.mp3|\.dsf|\beac\b|\bxld\b|\/)/i.test(rawQuery);
}

export function createDefaultRecordCmdkRegistry() {
  const registry = createCmdkSectionRegistry<RecordCmdkContext>();

  // Pinned exact catalog number match (uncapped)
  registry.register({
    id: "record-catalog-exact",
    hall: "record",
    title: "目录号",
    priority: 10,
    maxVisible: null,
    when: (query) => normalizeLookupKey(query).length >= 3,
    resolve: (query, ctx) => {
      const qNorm = normalizeLookupKey(query);
      const out: CmdkResultItem[] = [];
      for (const album of ctx.albums) {
        for (const copy of album.copies) {
          if (copy.catalogCode && normalizeLookupKey(copy.catalogCode) === qNorm) {
            out.push({
              id: `cat-${copy.copyId}`,
              title: `${album.title} — ${copy.edition}`,
              subtitle: `${copy.catalogCode} · ${copy.medium ?? copy.rawFormat ?? ""} ${copy.indexLabel}${copy.role ? ` · ${copy.role}` : ""}`,
              monoSubtitle: true,
              coverUrl: album.coverUrl,
              placeholderTone: album.placeholderTone,
              actionLabel: "定位藏品 ↵",
              onSelect: () => ctx.onOpenCopy(album, copy.copyId, false),
            });
          }
        }
      }
      return out;
    },
  });

  // Conditional file/rip path hits (only on path-like queries)
  registry.register({
    id: "record-rip-files",
    hall: "record",
    title: "抓轨文件",
    priority: 20,
    maxVisible: 3,
    when: (query) => isFileOrPathQuery(query),
    resolve: (query, ctx) => {
      const tokens = query.toLowerCase().trim().split(/\s+/).filter(Boolean);
      const out: CmdkResultItem[] = [];
      for (const album of ctx.albums) {
        for (const copy of album.copies) {
          if (copy.ripPaths.length === 0) continue;
          const matchedPath = copy.ripPaths.find((p) => {
            const hay = `${p} ${copy.attachedRipLabel ?? ""}`.toLowerCase();
            return tokens.every((t) => hay.includes(t));
          });
          if (matchedPath) {
            out.push({
              id: `file-${copy.copyId}`,
              title: `${album.title} · ${copy.edition}`,
              subtitle: matchedPath,
              monoSubtitle: true,
              rightMeta: `${copy.medium ?? ""} ${copy.indexLabel}`.trim(),
              coverUrl: album.coverUrl,
              placeholderTone: album.placeholderTone,
              actionLabel: "定位藏品 ↵",
              onSelect: () => ctx.onOpenCopy(album, copy.copyId, true),
            });
          }
        }
      }
      return out;
    },
  });

  // Standard Group 1: 专辑
  registry.register({
    id: "record-albums",
    hall: "record",
    title: "专辑",
    priority: 30,
    maxVisible: 3,
    resolve: (query, ctx) => {
      const qLower = query.toLowerCase().trim();
      const qNorm = normalizeLookupKey(query);
      if (!qLower) return [];
      const out: CmdkResultItem[] = [];
      for (const album of ctx.albums) {
        const fields = [album.title, album.artist, album.label, album.artistSortKey, ...album.aliases];
        const hit = fields.some((f) => {
          const fl = f.toLowerCase();
          return fl.includes(qLower) || (qNorm !== "" && normalizeLookupKey(f).includes(qNorm));
        });
        if (!hit) continue;
        out.push({
          id: `album-${album.id}`,
          title: album.title,
          subtitle: `${album.artist} · ${album.year ?? "年份未详"}`,
          coverUrl: album.coverUrl,
          placeholderTone: album.placeholderTone,
          actionLabel: "打开专辑 ↵",
          onSelect: () => ctx.onOpenAlbum(album),
        });
      }
      return out;
    },
  });

  // Standard Group 2: 艺人
  registry.register({
    id: "record-artists",
    hall: "record",
    title: "艺人",
    priority: 40,
    maxVisible: 3,
    resolve: (query, ctx) => {
      const qLower = query.toLowerCase().trim();
      const qNorm = normalizeLookupKey(query);
      if (!qLower) return [];
      const grouped = new Map<string, { artistId?: string; count: number; first: PcRecordAlbum }>();
      for (const album of ctx.albums) {
        const fields = [album.artist, album.artistSortKey, album.initials, ...album.aliases];
        const hit = fields.some((f) => {
          const fl = f.toLowerCase();
          return fl.includes(qLower) || (qNorm !== "" && normalizeLookupKey(f).includes(qNorm));
        });
        if (!hit) continue;
        const prev = grouped.get(album.artist);
        if (prev) prev.count += 1;
        else grouped.set(album.artist, { artistId: album.artistId, count: 1, first: album });
      }
      return Array.from(grouped.entries()).map(([name, info]) => ({
        id: `artist-${name}`,
        title: name,
        subtitle: `${info.count} 张专辑`,
        coverUrl: info.first.coverUrl,
        placeholderTone: info.first.placeholderTone,
        actionLabel: "查看艺人 ↵",
        onSelect: () => ctx.onOpenArtist(name, info.artistId, info.first),
      }));
    },
  });

  // Standard Group 3: 具体藏品
  registry.register({
    id: "record-copies",
    hall: "record",
    title: "具体藏品",
    priority: 50,
    maxVisible: 3,
    resolve: (query, ctx) => {
      const qLower = query.toLowerCase().trim();
      const qNorm = normalizeLookupKey(query);
      if (!qLower) return [];
      const out: CmdkResultItem[] = [];
      for (const album of ctx.albums) {
        for (const copy of album.copies) {
          if (copy.catalogCode && normalizeLookupKey(copy.catalogCode) === qNorm) {
            continue;
          }
          const hay = `${copy.edition} ${copy.catalogDisplay} ${copy.catalogCode ?? ""} ${copy.role ?? ""} ${copy.medium ?? ""}`.toLowerCase();
          if (hay.includes(qLower) || (qNorm !== "" && normalizeLookupKey(hay).includes(qNorm))) {
            out.push({
              id: `copy-${copy.copyId}`,
              title: `${copy.edition}${copy.catalogCode ? ` · ${copy.catalogCode}` : ""}`,
              subtitle: `${album.title} · ${album.artist}${copy.role ? ` · ${copy.role}` : ""}`,
              rightMeta: `${copy.medium ?? ""} ${copy.indexLabel}`.trim(),
              coverUrl: album.coverUrl,
              placeholderTone: album.placeholderTone,
              actionLabel: "定位藏品 ↵",
              onSelect: () => ctx.onOpenCopy(album, copy.copyId, false),
            });
          }
        }
      }
      return out;
    },
  });

  // Standard Group 4: 手记中提到 (always bottom)
  registry.register({
    id: "record-notes",
    hall: "record",
    title: "手记中提到",
    priority: 60,
    maxVisible: 3,
    resolve: (query, ctx) => {
      const qLower = query.toLowerCase().trim();
      const qNorm = normalizeLookupKey(query);
      if (!qLower) return [];
      const out: CmdkResultItem[] = [];
      for (const album of ctx.albums) {
        if (
          album.albumNote &&
          (album.albumNote.toLowerCase().includes(qLower) ||
            (qNorm !== "" && normalizeLookupKey(album.albumNote).includes(qNorm)))
        ) {
          out.push({
            id: `note-album-${album.id}`,
            title: `${album.title} · 专辑手记`,
            subtitle: `“${album.albumNote}”`,
            actionLabel: "打开专辑 ↵",
            onSelect: () => ctx.onOpenAlbum(album),
          });
        }
        for (const copy of album.copies) {
          if (
            copy.note &&
            (copy.note.toLowerCase().includes(qLower) ||
              (qNorm !== "" && normalizeLookupKey(copy.note).includes(qNorm)))
          ) {
            out.push({
              id: `note-copy-${copy.copyId}`,
              title: `${album.title}${copy.role ? ` · ${copy.role}` : ""}`,
              subtitle: `“${copy.note}”`,
              actionLabel: "定位藏品 ↵",
              onSelect: () => ctx.onOpenCopy(album, copy.copyId, false),
            });
          }
        }
      }
      return out;
    },
  });

  return registry;
}
