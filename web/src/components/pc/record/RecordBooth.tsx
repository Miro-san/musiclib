import { useEffect, useRef, type CSSProperties } from "react";
import { motion, useReducedMotion } from "motion/react";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import { usePcCoverColor } from "../hooks/usePcCoverColor.ts";
import type { PcRecordAlbum } from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";
import { RecordCopiesList } from "./RecordCopiesList.tsx";

export type RecordBoothProps = {
  album: PcRecordAlbum;
  highlightCopyId?: string | null;
  revealRipCopyId?: string | null;
  revealRipNonce?: number;
  hideCoverForFlight?: boolean;
  onOpenDetail: (album: PcRecordAlbum, highlightCopyId?: string) => void;
  onOpenArtist: (album: PcRecordAlbum, fromCoverRect: DOMRect | null) => void;
  onOpenLabel: (
    album: PcRecordAlbum,
    labelName: string,
    fromCoverRect: DOMRect | null
  ) => void;
};

/**
 * Plan A Left Sticky Exhibition Booth (`>=1024px` only).
 * - Opaque L2 surface (`--pc-surface-l2`, strictly NO `backdrop-filter`).
 * - Top & outer ambient glow bleed derived from the single active cover via
 *   `usePcCoverColor` (Material Color Utilities; wall canvas never shifts color).
 * - Independent internal scrolling when copies + notes exceed viewport height.
 * - Clicking cover, album title, or `查看完整档案` opens the non-fullscreen
 *   detail overlay; clicking a specific copy opens overlay scrolled to that copy.
 */
export function RecordBooth({
  album,
  highlightCopyId,
  revealRipCopyId,
  revealRipNonce,
  hideCoverForFlight = false,
  onOpenDetail,
  onOpenArtist,
  onOpenLabel,
}: RecordBoothProps) {
  const panelRef = useRef<HTMLElement | null>(null);
  const coverFrameRef = useRef<HTMLDivElement | null>(null);
  const reducedMotion = useReducedMotion();
  const glowHex = usePcCoverColor(album.coverUrl, album.dominantRgb);
  const summary = formatHoldingsSummary(album.copies);

  useEffect(() => {
    const panel = panelRef.current;
    if (!panel) return;
    if (highlightCopyId) {
      const target = panel.querySelector<HTMLElement>(
        `[data-copy-id="${CSS.escape(highlightCopyId)}"]`
      );
      if (target) {
        const top =
          target.offsetTop - panel.clientHeight / 2 + target.offsetHeight / 2;
        panel.scrollTop = Math.max(0, top);
        return;
      }
    }
    panel.scrollTop = 0;
  }, [album.id, highlightCopyId, revealRipNonce]);

  const boothStyle = {
    "--pc-booth-glow-color": glowHex,
  } as CSSProperties;

  const measureCoverRect = () =>
    coverFrameRef.current?.getBoundingClientRect() ?? null;

  return (
    <aside
      className="pc-booth-column"
      style={boothStyle}
      aria-label="当前展位"
    >
      <div className="pc-booth-glow" aria-hidden="true" />
      <section ref={panelRef} className="pc-booth-panel">
        <motion.div
          key={album.id}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          transition={{
            duration: reducedMotion ? 0.15 : 0.15,
            ease: [0.2, 0, 0, 1],
          }}
        >
          {album.factLabel && (
            <div className="pc-booth-fact-row">
              <span className="pc-booth-fact-tag">{album.factLabel}</span>
            </div>
          )}

          <div
            ref={coverFrameRef}
            className={`pc-booth-cover-frame${hideCoverForFlight ? " is-flight-hidden" : ""}`}
            data-booth-cover-id={album.id}
          >
            <button
              type="button"
              className="pc-booth-cover-btn"
              onClick={() => onOpenDetail(album)}
              aria-label={`查看《${album.title}》完整档案`}
            >
              <CoverVisual album={album} priority />
            </button>
          </div>

          <h1 className="pc-booth-title">
            <button
              type="button"
              className="pc-booth-title-btn"
              onClick={() => onOpenDetail(album)}
            >
              {album.title}
            </button>
          </h1>

          <div className="pc-booth-meta">
            {album.artist && (
              <>
                <button
                  type="button"
                  className="pc-entity-link"
                  onClick={() => onOpenArtist(album, measureCoverRect())}
                >
                  {album.artist}
                </button>
                <span aria-hidden="true">·</span>
              </>
            )}
            <span className="pc-meta-year">
              {album.year == null ? "年份未详" : album.year}
            </span>
            {album.label && (
              <>
                <span aria-hidden="true">·</span>
                <button
                  type="button"
                  className="pc-entity-link"
                  onClick={() =>
                    onOpenLabel(album, album.label, measureCoverRect())
                  }
                >
                  {album.label}
                </button>
              </>
            )}
          </div>

          <div className="pc-booth-action-row">
            <span className="pc-holdings-summary">{summary.booth}</span>
            <button
              type="button"
              className="pc-booth-archive-link"
              onClick={() => onOpenDetail(album)}
            >
              查看完整档案
            </button>
          </div>

          <div className="pc-copies-section">
            <RecordCopiesList
              album={album}
              highlightCopyId={highlightCopyId}
              revealRipCopyId={revealRipCopyId}
              revealRipNonce={revealRipNonce}
              onSelectCopy={(copyId) => onOpenDetail(album, copyId)}
            />
          </div>
        </motion.div>
      </section>
    </aside>
  );
}
