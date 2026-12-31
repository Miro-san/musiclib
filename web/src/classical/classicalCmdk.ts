/**
 * Registers the 5 Classical Hall ⌘K sections onto PC Gallery's pluggable
 * section registry (`hall: "classical"`).
 *
 * Contract §1.7 & §3.2:
 *   - Aliases participate in matching ONLY and are NEVER shown in result text.
 *   - Release catalog hits jump to P3, expand containing recording, and
 *     highlight the release row (<= 1.5s).
 *   - Performer hits jump to `primary_work_id` P3 (no P5 performer page in PR-F1).
 */
import type { ClassicalSearchIndexResponse } from "./api-types.ts";
import {
  formatCatalogue,
  searchClassicalIndex,
} from "./classicalModel.ts";
import type {
  CmdkSectionRegistry,
  RecordCmdkContext,
} from "../components/pc/cmdk/sectionRegistry.ts";

export type ClassicalCmdkContext = {
  searchIndex: ClassicalSearchIndexResponse;
  onOpenWork: (
    workId: string,
    opts?: {
      expandRecordingId?: string;
      highlightReleaseId?: string;
    }
  ) => void;
  onOpenComposer: (artistId: string) => void;
};

export function registerClassicalCmdkSections(
  registry: CmdkSectionRegistry<RecordCmdkContext>
): void {
  // 1. 发行目录号 (priority 10)
  registry.register({
    id: "classical-releases",
    hall: "classical",
    title: "发行目录号",
    priority: 10,
    maxVisible: null,
    resolve: (query, ctx) => {
      const ch = ctx.classical;
      if (!ch) return [];
      const matches = searchClassicalIndex(ch.searchIndex, query);
      return matches.releases.map((rel) => ({
        id: `ch-rel-${rel.release_id}-${rel.recording_id}`,
        title: rel.catalog_number
          ? `${rel.label ? `${rel.label} ` : ""}${rel.catalog_number}`
          : rel.title,
        subtitle: [
          rel.title,
          rel.release_year !== null ? String(rel.release_year) : null,
        ]
          .filter(Boolean)
          .join(" · "),
        monoSubtitle: false,
        rightMeta: rel.is_box_set ? "套装" : undefined,
        actionLabel: "定位发行 ↵",
        onSelect: () =>
          ch.onOpenWork(rel.work_id, {
            expandRecordingId: rel.recording_id,
            highlightReleaseId: rel.release_id,
          }),
      }));
    },
  });

  // 2. 作品 (priority 20)
  registry.register({
    id: "classical-works",
    hall: "classical",
    title: "作品",
    priority: 20,
    maxVisible: 5,
    resolve: (query, ctx) => {
      const ch = ctx.classical;
      if (!ch) return [];
      const matches = searchClassicalIndex(ch.searchIndex, query);
      return matches.works.map((w) => {
        const cat = formatCatalogue(w.catalogue_system, w.catalogue_number);
        const displayTitle = w.nickname ? `${w.title}「${w.nickname}」` : w.title;
        return {
          id: `ch-work-${w.work_id}`,
          title: displayTitle,
          subtitle: [cat, w.composer_display_name].filter(Boolean).join(" · "),
          actionLabel: "打开作品 ↵",
          onSelect: () => ch.onOpenWork(w.work_id),
        };
      });
    },
  });

  // 3. 作曲家 (priority 30)
  registry.register({
    id: "classical-composers",
    hall: "classical",
    title: "作曲家",
    priority: 30,
    maxVisible: 5,
    resolve: (query, ctx) => {
      const ch = ctx.classical;
      if (!ch) return [];
      const matches = searchClassicalIndex(ch.searchIndex, query);
      return matches.composers.map((c) => ({
        id: `ch-composer-${c.artist_id}`,
        title: c.display_name,
        subtitle: c.canonical_name,
        actionLabel: "查看作品 ↵",
        onSelect: () => ch.onOpenComposer(c.artist_id),
      }));
    },
  });

  // 4. 演奏者 (priority 40 — routes to primary_work_id P3, NO P5 in PR-F1)
  registry.register({
    id: "classical-performers",
    hall: "classical",
    title: "演奏者",
    priority: 40,
    maxVisible: 5,
    resolve: (query, ctx) => {
      const ch = ctx.classical;
      if (!ch) return [];
      const matches = searchClassicalIndex(ch.searchIndex, query);
      return matches.performers.map((p) => ({
        id: `ch-perf-${p.artist_id ?? p.name}`,
        title: p.name,
        subtitle: `${p.recording_count} 条拥有录音`,
        actionLabel: "打开作品 ↵",
        onSelect: () =>
          ch.onOpenWork(p.primary_work_id, {
            expandRecordingId: p.primary_recording_id,
          }),
      }));
    },
  });

  // 5. 手记 (priority 50)
  registry.register({
    id: "classical-notes",
    hall: "classical",
    title: "手记",
    priority: 50,
    maxVisible: 5,
    resolve: (query, ctx) => {
      const ch = ctx.classical;
      if (!ch) return [];
      const matches = searchClassicalIndex(ch.searchIndex, query);
      return matches.notes.map((n, idx) => ({
        id: `ch-note-${n.scope}-${n.recording_id}-${n.item_id ?? idx}`,
        title: `“${n.snippet}”`,
        subtitle: `${n.work_title} · ${n.scope === "recording" ? "演绎手记" : "藏品手记"}`,
        actionLabel: n.release_id ? "定位发行 ↵" : "展开演绎 ↵",
        onSelect: () =>
          ch.onOpenWork(n.work_id, {
            expandRecordingId: n.recording_id,
            highlightReleaseId: n.release_id ?? undefined,
          }),
      }));
    },
  });
}
