import { useCallback, useEffect, useRef, useState } from "react";
import type { ApiMeta, DataSourceMode } from "../../types/collection";
import "../../styles/pc-tokens.css";
import "../../styles/pc-gallery.css";
import { GalleryShell } from "./GalleryShell.tsx";
import { loadPcRecordAlbums } from "./adapter/pcRecordAdapter.ts";
import { useGalleryHistory } from "./hooks/useGalleryHistory.ts";
import { EMPTY_SCOPE_FILTERS } from "./hooks/galleryHistoryCore.ts";
import { RecordHallPlaceholder } from "./record/RecordHallPlaceholder.tsx";
import type {
  GalleryHall,
  GalleryHistoryEntry,
  PcRecordAlbum,
  PcScopeFilters,
  PcSortMode,
  PcSyntheticTier,
  PcThemePreset,
  PcViewRoute,
} from "./types.ts";

const THEME_BG: Record<PcThemePreset, string> = {
  "purple-ink": "#15131C",
  "warm-gallery": "#F4F1EA",
  "warm-charcoal": "#1C1B1A",
};

const CLASSICAL_BG = "#F4EFE4";

export type PcGalleryAppProps = {
  dataSource: DataSourceMode;
  backendMeta: ApiMeta | null;
  onDataSourceChange: (next: DataSourceMode) => void;
};

/**
 * Top-level mount for `/pc` PC Gallery V4.0.
 * Keeps `<html>` background/theme-color synced only while mounted, restoring
 * legacy values cleanly on unmount so `/`, `/wall`, `/exhibit`, `/pop` stay untouched.
 */
export default function PcGalleryApp({
  dataSource,
  backendMeta,
  onDataSourceChange,
}: PcGalleryAppProps) {
  const [themePreset, setThemePreset] = useState<PcThemePreset>("purple-ink");
  const [syntheticTier, setSyntheticTier] =
    useState<PcSyntheticTier>("visual-12");
  const [albums, setAlbums] = useState<PcRecordAlbum[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selectedAlbumId, setSelectedAlbumId] = useState<string | null>(null);
  const [highlightedCopyId, setHighlightedCopyId] = useState<string | null>(null);
  const [sort, setSort] = useState<PcSortMode>("added");
  const [filters, setFilters] = useState<PcScopeFilters>(EMPTY_SCOPE_FILTERS);
  const preFilterRef = useRef<{ sort: PcSortMode; scrollY: number } | null>(null);

  const handleRestoreEntry = useCallback((entry: GalleryHistoryEntry) => {
    setSelectedAlbumId(entry.selectedAlbumId);
    setHighlightedCopyId(entry.highlightedCopyId);
    setSort(entry.sort);
    setFilters(entry.filters);
    preFilterRef.current = entry.preFilterSnapshot;
  }, []);

  const history = useGalleryHistory({
    getCurrentSnapshot: () => ({
      label: "唱片墙",
      scrollY: typeof window !== "undefined" ? window.scrollY : 0,
      selectedAlbumId,
      highlightedCopyId,
      sort,
      filters,
      preFilterSnapshot: preFilterRef.current,
      focusSelector:
        selectedAlbumId
          ? `.pc-stage-card[data-album-id="${selectedAlbumId}"]`
          : null,
    }),
    onRestoreEntry: handleRestoreEntry,
  });

  // Sync html background-color & meta theme-color ONLY while /pc is mounted.
  useEffect(() => {
    const html = document.documentElement;
    const prevBg = html.style.backgroundColor;
    const metaTheme = document.querySelector('meta[name="theme-color"]');
    const prevMeta = metaTheme?.getAttribute("content") ?? null;

    const activeBg =
      history.hall === "classical" ? CLASSICAL_BG : THEME_BG[themePreset];
    html.style.backgroundColor = activeBg;
    if (metaTheme) {
      metaTheme.setAttribute("content", activeBg);
    }

    return () => {
      html.style.backgroundColor = prevBg;
      if (metaTheme && prevMeta !== null) {
        metaTheme.setAttribute("content", prevMeta);
      }
    };
  }, [history.hall, themePreset]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    loadPcRecordAlbums({ dataSource, syntheticTier })
      .then((list) => {
        if (cancelled) return;
        setAlbums(list);
        setSelectedAlbumId((prev) =>
          prev && list.some((a) => a.id === prev) ? prev : (list[0]?.id ?? null)
        );
        setLoading(false);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setError(err instanceof Error ? err.message : "加载失败");
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [dataSource, syntheticTier]);

  const handleHallChange = useCallback(
    (nextHall: GalleryHall) => {
      if (nextHall === history.hall) return;
      const fromLabel =
        history.hall === "record"
          ? history.route.type === "wall"
            ? "唱片墙"
            : history.route.type === "artist" || history.route.type === "label"
              ? history.route.name
              : "唱片馆"
          : "古典馆";
      history.navigate(nextHall, { type: "wall" }, fromLabel);
    },
    [history]
  );

  const handleNavigateRoute = useCallback(
    (nextRoute: PcViewRoute, fromLabel?: string) => {
      history.navigate("record", nextRoute, fromLabel);
    },
    [history]
  );

  return (
    <GalleryShell
      hall={history.hall}
      themePreset={themePreset}
      onThemePresetChange={setThemePreset}
      dataSource={dataSource}
      backendAvailable={backendMeta !== null}
      onDataSourceChange={onDataSourceChange}
      syntheticTier={syntheticTier}
      onSyntheticTierChange={setSyntheticTier}
      backButtonLabel={history.backButtonLabel}
      onBack={history.goBack}
      onHallChange={handleHallChange}
    >
      <RecordHallPlaceholder
        albums={albums}
        loading={loading}
        error={error}
        route={history.route}
        selectedAlbumId={selectedAlbumId}
        onSelectAlbum={setSelectedAlbumId}
        onNavigateRoute={handleNavigateRoute}
      />
    </GalleryShell>
  );
}
