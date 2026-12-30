import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import type { PcRecordAlbum, PcSortMode } from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";
import { IndexRail } from "./IndexRail.tsx";
import {
  computeIndexRailBuckets,
  findTypeaheadMatch,
  type IndexRailBucket,
} from "./recordWallModel.ts";

export type RecordWallViewProps = {
  visibleAlbums: PcRecordAlbum[];
  sort: PcSortMode;
  selectedAlbumId: string | null;
  isCompactViewport: boolean;
  onSelectAlbum: (albumId: string) => void;
  onOpenDetail: (albumId: string, focusSelector: string) => void;
  onOpenArtist: (album: PcRecordAlbum, focusSelector: string) => void;
  onClearFilters: () => void;
};

type WallAlbumCardProps = {
  album: PcRecordAlbum;
  isSelected: boolean;
  priority: boolean;
  onCardActivate: (albumId: string) => void;
  onArtistClick: (album: PcRecordAlbum) => void;
};

const WallAlbumCard = memo(function WallAlbumCard({
  album,
  isSelected,
  priority,
  onCardActivate,
  onArtistClick,
}: WallAlbumCardProps) {
  const cardHoldings = useMemo(
    () => formatHoldingsSummary(album.copies).card,
    [album.copies]
  );

  return (
    <article
      className={`pc-album-card${isSelected ? " is-selected" : ""}`}
      data-artist-group={album.artistGroup}
      data-decade={album.decade}
    >
      <button
        type="button"
        className="pc-card-select"
        data-album-id={album.id}
        aria-pressed={isSelected}
        onClick={() => onCardActivate(album.id)}
      >
        <CoverVisual album={album} priority={priority} />
        <div className="pc-card-row-top">
          <span className="pc-card-title">{album.title}</span>
          <span className="pc-card-year">{album.year ?? "—"}</span>
        </div>
      </button>
      <div className="pc-card-row-sub">
        <button
          type="button"
          className="pc-card-artist-link"
          onClick={() => onArtistClick(album)}
        >
          {album.artist}
        </button>
        {cardHoldings && (
          <>
            <span aria-hidden="true">·</span>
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
 * PR 4.2 Continuous L0 Record Wall.
 * Includes:
 *   - On-demand right Index Rail (`按艺人` / `按年代`, hidden in `入藏时间`)
 *   - IME-safe Type-ahead quick jump inside the wall when sorting by artist
 *   - Zero nested buttons: cover+title button + separate artist link button
 *   - Selection anchor preserved for PR 4.3 sticky booth integration
 *   - `<1024px` Plan B: clicking a card opens full-page `RecordDetailView`
 */
export function RecordWallView({
  visibleAlbums,
  sort,
  selectedAlbumId,
  isCompactViewport,
  onSelectAlbum,
  onOpenDetail,
  onOpenArtist,
  onClearFilters,
}: RecordWallViewProps) {
  const wallRef = useRef<HTMLElement | null>(null);
  const bufferRef = useRef("");
  const clearTimerRef = useRef<number | null>(null);
  const hudTimerRef = useRef<number | null>(null);
  const isComposingRef = useRef(false);

  const [hudState, setHudState] = useState<{
    query: string;
    matchText: string;
  } | null>(null);

  const railBuckets = useMemo(
    () => computeIndexRailBuckets(visibleAlbums, sort),
    [visibleAlbums, sort]
  );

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
      onSelectAlbum(albumId);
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

  const handleCardActivate = useCallback(
    (albumId: string) => {
      const focusSelector = `.pc-card-select[data-album-id="${CSS.escape(albumId)}"]`;
      if (isCompactViewport) {
        onOpenDetail(albumId, focusSelector);
        return;
      }
      onSelectAlbum(albumId);
      const el = wallRef.current?.querySelector<HTMLElement>(focusSelector);
      el?.focus({ preventScroll: true });
    },
    [isCompactViewport, onOpenDetail, onSelectAlbum]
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
  }, [sort, visibleAlbums, focusAlbumCard, showHud]);

  return (
    <>
      <section
        ref={wallRef}
        className="pc-wall-stage"
        tabIndex={-1}
        aria-label="唱片墙"
      >
        {visibleAlbums.length === 0 ? (
          <div className="pc-wall-empty">
            <div>当前筛选条件下没有匹配的唱片</div>
            <button
              type="button"
              className="pc-btn-primary"
              onClick={onClearFilters}
            >
              清除筛选条件
            </button>
          </div>
        ) : (
          <div className="pc-wall-grid">
            {visibleAlbums.map((album, idx) => (
              <WallAlbumCard
                key={album.id}
                album={album}
                isSelected={album.id === selectedAlbumId}
                priority={idx < 4}
                onCardActivate={handleCardActivate}
                onArtistClick={handleArtistClick}
              />
            ))}
          </div>
        )}
      </section>

      <IndexRail
        buckets={railBuckets}
        sort={sort}
        onJumpToBucket={handleJumpToBucket}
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
