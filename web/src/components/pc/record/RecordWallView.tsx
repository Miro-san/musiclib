import {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type MutableRefObject,
  type ReactNode,
} from "react";
import { useReducedMotion } from "motion/react";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import type { PcRecordAlbum, PcSortMode } from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";
import { IndexRail } from "./IndexRail.tsx";
import {
  computeIndexRailBuckets,
  findTypeaheadMatch,
  type IndexRailArtistEntry,
  type IndexRailBucket,
} from "./recordWallModel.ts";

export type RecordWallViewProps = {
  /** Plan A left sticky booth (omitted on `<1024px` Plan B). */
  booth?: ReactNode;
  visibleAlbums: PcRecordAlbum[];
  hasActiveFilters: boolean;
  sort: PcSortMode;
  selectedAlbumId: string | null;
  isCompactViewport: boolean;
  overlayOpen?: boolean;
  flipSnapshotRef: MutableRefObject<Map<string, DOMRect>>;
  onSelectAlbum: (albumId: string, fromCoverRect?: DOMRect | null) => void;
  onOpenOverlay: (albumId: string) => void;
  onOpenDetail: (albumId: string, focusSelector: string) => void;
  onOpenArtist: (album: PcRecordAlbum, focusSelector: string) => void;
  onClearFilters: () => void;
};

type WallAlbumCardProps = {
  album: PcRecordAlbum;
  isSelected: boolean;
  isCompactViewport: boolean;
  priority: boolean;
  onCardActivate: (
    albumId: string,
    coverRect: DOMRect | null,
    detailCount: number,
    wasSelected: boolean
  ) => void;
  onCardDoubleClick: (albumId: string) => void;
  onArtistClick: (album: PcRecordAlbum) => void;
};

function isRectInViewport(rect: DOMRect): boolean {
  return (
    rect.bottom > 0 &&
    rect.top < window.innerHeight &&
    rect.width > 0 &&
    rect.height > 0
  );
}

const WallAlbumCard = memo(function WallAlbumCard({
  album,
  isSelected,
  isCompactViewport,
  priority,
  onCardActivate,
  onCardDoubleClick,
  onArtistClick,
}: WallAlbumCardProps) {
  const cardHoldings = useMemo(
    () => formatHoldingsSummary(album.copies).card,
    [album.copies]
  );

  return (
    <article
      className={`pc-album-card${isSelected ? " is-selected" : ""}`}
      data-album-id={album.id}
      data-artist-group={album.artistGroup}
      data-decade={album.decade}
    >
      <button
        type="button"
        className="pc-card-select"
        data-album-id={album.id}
        aria-pressed={isSelected}
        onClick={(e) => {
          const coverEl = e.currentTarget.querySelector<HTMLElement>(".pc-cover-box");
          onCardActivate(
            album.id,
            coverEl?.getBoundingClientRect() ?? null,
            e.detail,
            isSelected
          );
        }}
        onDoubleClick={() => {
          if (!isCompactViewport) {
            onCardDoubleClick(album.id);
          }
        }}
        onKeyDown={(e) => {
          if (
            !isCompactViewport &&
            isSelected &&
            e.key === "Enter" &&
            !e.repeat
          ) {
            e.preventDefault();
            onCardDoubleClick(album.id);
          }
        }}
      >
        <CoverVisual album={album} priority={priority} thumbWidth={300} />
        <div className="pc-card-row-top">
          <span className="pc-card-title" title={album.title}>
            {album.title}
          </span>
          <span className="pc-card-year">{album.year ?? "—"}</span>
        </div>
      </button>
      <div className="pc-card-row-sub">
        {album.artist && (
          <button
            type="button"
            className="pc-card-artist-link"
            title={album.artist}
            onClick={() => onArtistClick(album)}
          >
            {album.artist}
          </button>
        )}
        {cardHoldings && (
          <>
            {album.artist && <span aria-hidden="true">·</span>}
            <span className="pc-card-holdings">{cardHoldings}</span>
          </>
        )}
      </div>
    </article>
  );
});

function scrollCardBelowChrome(cardEl: HTMLElement) {
  const chrome = document.querySelector<HTMLElement>(".pc-chrome-l1");
  const chromeH = chrome ? chrome.getBoundingClientRect().height : 98;
  const rect = cardEl.getBoundingClientRect();
  const targetY = Math.max(0, window.scrollY + rect.top - chromeH - 20);
  window.scrollTo({ top: targetY, behavior: "instant" });
}

/**
 * PR 4.3 Record Wall (+ optional Plan A left sticky booth).
 * Includes:
 *   - 320-safe viewport-scoped FLIP on sort / scope filter reorder
 *     (`300ms cubic-bezier(0.2,0,0,1)`, `stagger <= 20ms`, max 8 staggered cards;
 *     `prefers-reduced-motion` => `150ms` opacity crossfade).
 *   - On-demand right Index Rail (`按艺人` / `按年代`, hidden in `入藏时间`).
 *   - IME-safe Type-ahead quick jump inside the wall when sorting by artist.
 *   - `<1024px` Plan B: clicking a card opens full-page `RecordDetailView`.
 */
export function RecordWallView({
  booth,
  visibleAlbums,
  hasActiveFilters,
  sort,
  selectedAlbumId,
  isCompactViewport,
  overlayOpen = false,
  flipSnapshotRef,
  onSelectAlbum,
  onOpenOverlay,
  onOpenDetail,
  onOpenArtist,
  onClearFilters,
}: RecordWallViewProps) {
  const wallRef = useRef<HTMLElement | null>(null);
  const gridRef = useRef<HTMLDivElement | null>(null);
  const bufferRef = useRef("");
  const clearTimerRef = useRef<number | null>(null);
  const hudTimerRef = useRef<number | null>(null);
  const isComposingRef = useRef(false);
  const reducedMotion = useReducedMotion();

  const [hudState, setHudState] = useState<{
    query: string;
    matchText: string;
  } | null>(null);

  const railBuckets = useMemo(
    () => computeIndexRailBuckets(visibleAlbums, sort),
    [visibleAlbums, sort]
  );

  // Viewport-scoped FLIP animation after sort / scope filter updates.
  useLayoutEffect(() => {
    const firstRects = flipSnapshotRef.current;
    if (!firstRects || firstRects.size === 0) return;

    const gridEl = gridRef.current;
    const snapshot = new Map(firstRects);
    firstRects.clear();

    if (!gridEl) return;

    if (reducedMotion) {
      if (typeof gridEl.animate === "function") {
        gridEl.animate([{ opacity: 0 }, { opacity: 1 }], {
          duration: 150,
          easing: "cubic-bezier(0.2, 0, 0, 1)",
        });
      }
      return;
    }

    let staggerIdx = 0;
    const cards = gridEl.querySelectorAll<HTMLElement>(
      ".pc-album-card[data-album-id]"
    );
    cards.forEach((el) => {
      const lastRect = el.getBoundingClientRect();
      if (!isRectInViewport(lastRect)) return;
      const id = el.dataset.albumId;
      if (!id) return;
      const firstRect = snapshot.get(id);
      if (firstRect) {
        const dx = firstRect.left - lastRect.left;
        const dy = firstRect.top - lastRect.top;
        if (
          (Math.abs(dx) > 1 || Math.abs(dy) > 1) &&
          typeof el.animate === "function"
        ) {
          const delay = Math.min(staggerIdx, 7) * 20;
          staggerIdx += 1;
          el.animate(
            [
              { transform: `translate(${dx}px, ${dy}px)` },
              { transform: "translate(0px, 0px)" },
            ],
            {
              duration: 300,
              delay,
              easing: "cubic-bezier(0.2, 0, 0, 1)",
              fill: "backwards",
            }
          );
        }
      } else if (typeof el.animate === "function") {
        el.animate([{ opacity: 0 }, { opacity: 1 }], {
          duration: 150,
          easing: "cubic-bezier(0.2, 0, 0, 1)",
        });
      }
    });
  }, [visibleAlbums, flipSnapshotRef, reducedMotion]);

  const showHud = useCallback((query: string, matchText: string) => {
    setHudState({ query: query.toUpperCase(), matchText });
    if (hudTimerRef.current !== null) {
      window.clearTimeout(hudTimerRef.current);
    }
    hudTimerRef.current = window.setTimeout(() => {
      setHudState(null);
      hudTimerRef.current = null;
    }, 1400);
  }, []);

  useEffect(() => {
    return () => {
      if (clearTimerRef.current !== null) window.clearTimeout(clearTimerRef.current);
      if (hudTimerRef.current !== null) window.clearTimeout(hudTimerRef.current);
    };
  }, []);

  const focusAlbumCard = useCallback(
    (albumId: string) => {
      const selector = `.pc-card-select[data-album-id="${CSS.escape(albumId)}"]`;
      const el = wallRef.current?.querySelector<HTMLElement>(selector);
      if (!el) return;
      scrollCardBelowChrome(el);
      onSelectAlbum(albumId, null);
      el.focus({ preventScroll: true });
    },
    [onSelectAlbum]
  );

  const handleJumpToBucket = useCallback(
    (bucket: IndexRailBucket) => {
      if (!bucket.firstAlbumId) return;
      focusAlbumCard(bucket.firstAlbumId);
    },
    [focusAlbumCard]
  );

  const handleSelectArtistFromRail = useCallback(
    (artist: IndexRailArtistEntry) => {
      focusAlbumCard(artist.firstAlbumId);
      showHud(artist.name.slice(0, 1), artist.name);
    },
    [focusAlbumCard, showHud]
  );

  const handleCardActivate = useCallback(
    (
      albumId: string,
      coverRect: DOMRect | null,
      detailCount: number,
      wasSelected: boolean
    ) => {
      const focusSelector = `.pc-card-select[data-album-id="${CSS.escape(albumId)}"]`;
      if (isCompactViewport) {
        onOpenDetail(albumId, focusSelector);
        return;
      }
      // Never launch a cover flight on double-click or when clicking an already-selected card.
      const shouldFly = detailCount <= 1 && !wasSelected;
      if (detailCount >= 2 && wasSelected) {
        return;
      }
      onSelectAlbum(albumId, shouldFly ? coverRect : null);
      const el = wallRef.current?.querySelector<HTMLElement>(focusSelector);
      el?.focus({ preventScroll: true });
    },
    [isCompactViewport, onOpenDetail, onSelectAlbum]
  );

  const handleCardDoubleClick = useCallback(
    (albumId: string) => {
      onOpenOverlay(albumId);
    },
    [onOpenOverlay]
  );

  const handleArtistClick = useCallback(
    (album: PcRecordAlbum) => {
      const focusSelector = `.pc-card-select[data-album-id="${CSS.escape(album.id)}"]`;
      onOpenArtist(album, focusSelector);
    },
    [onOpenArtist]
  );

  // IME-safe Type-ahead: only when sort === "artist" and focus stays inside wall.
  useEffect(() => {
    const onCompositionStart = () => {
      isComposingRef.current = true;
    };
    const onCompositionEnd = () => {
      isComposingRef.current = false;
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && bufferRef.current) {
        bufferRef.current = "";
        if (clearTimerRef.current !== null) {
          window.clearTimeout(clearTimerRef.current);
          clearTimerRef.current = null;
        }
        setHudState(null);
        return;
      }

      if (
        overlayOpen ||
        sort !== "artist" ||
        event.isComposing ||
        isComposingRef.current ||
        event.keyCode === 229 ||
        event.metaKey ||
        event.ctrlKey ||
        event.altKey
      ) {
        return;
      }

      const active = document.activeElement;
      if (!active || !wallRef.current?.contains(active)) return;
      if (
        active instanceof HTMLInputElement ||
        active instanceof HTMLTextAreaElement ||
        active.closest('[role="dialog"]')
      ) {
        return;
      }

      const runMatch = (buf: string) => {
        const hit = findTypeaheadMatch(visibleAlbums, buf);
        if (hit) {
          focusAlbumCard(hit.id);
          showHud(buf, hit.artist);
        } else {
          showHud(buf, "无匹配艺人");
        }
      };

      if (event.key === "Backspace" && bufferRef.current) {
        event.preventDefault();
        bufferRef.current = bufferRef.current.slice(0, -1);
        if (clearTimerRef.current !== null) window.clearTimeout(clearTimerRef.current);
        if (bufferRef.current) {
          runMatch(bufferRef.current);
          clearTimerRef.current = window.setTimeout(() => {
            bufferRef.current = "";
            clearTimerRef.current = null;
          }, 900);
        } else {
          setHudState(null);
        }
        return;
      }

      if (/^[a-zA-Z0-9]$/.test(event.key)) {
        event.preventDefault();
        bufferRef.current += event.key.toLowerCase();
        if (clearTimerRef.current !== null) window.clearTimeout(clearTimerRef.current);
        runMatch(bufferRef.current);
        clearTimerRef.current = window.setTimeout(() => {
          bufferRef.current = "";
          clearTimerRef.current = null;
        }, 900);
      }
    };

    document.addEventListener("compositionstart", onCompositionStart);
    document.addEventListener("compositionend", onCompositionEnd);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("compositionstart", onCompositionStart);
      document.removeEventListener("compositionend", onCompositionEnd);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [overlayOpen, sort, visibleAlbums, focusAlbumCard, showHud]);

  const wallSection = (
    <section
      ref={wallRef}
      className="pc-wall-stage"
      tabIndex={-1}
      aria-label="唱片墙"
    >
      {visibleAlbums.length === 0 ? (
        <div className="pc-wall-empty">
          <div>
            {hasActiveFilters
              ? "当前筛选条件下没有匹配的唱片"
              : "唱片馆暂无收藏记录"}
          </div>
          {hasActiveFilters && (
            <button
              type="button"
              className="pc-btn-primary"
              onClick={onClearFilters}
            >
              清除筛选条件
            </button>
          )}
        </div>
      ) : (
        <div ref={gridRef} className="pc-wall-grid">
          {visibleAlbums.map((album, idx) => (
            <WallAlbumCard
              key={album.id}
              album={album}
              isSelected={album.id === selectedAlbumId}
              isCompactViewport={isCompactViewport}
              priority={idx < 4}
              onCardActivate={handleCardActivate}
              onCardDoubleClick={handleCardDoubleClick}
              onArtistClick={handleArtistClick}
            />
          ))}
        </div>
      )}
    </section>
  );

  return (
    <>
      {booth ? (
        <div className="pc-plan-a-workspace">
          {booth}
          {wallSection}
        </div>
      ) : (
        wallSection
      )}

      <IndexRail
        buckets={railBuckets}
        sort={sort}
        onJumpToBucket={handleJumpToBucket}
        onSelectArtist={handleSelectArtistFromRail}
      />

      <div
        className={`pc-typeahead-hud${hudState ? " is-visible" : ""}`}
        aria-live="polite"
        aria-hidden={!hudState}
      >
        {hudState && (
          <>
            <span>跳转</span>
            <span className="pc-typeahead-query">{hudState.query}</span>
            <span className="pc-typeahead-match">{hudState.matchText}</span>
          </>
        )}
      </div>
    </>
  );
}
