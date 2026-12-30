import type { CSSProperties } from "react";
import { motion, useReducedMotion } from "motion/react";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import { usePcCoverColor } from "../hooks/usePcCoverColor.ts";
import type { PcRecordAlbum } from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";
import { RecordCopiesList } from "./RecordCopiesList.tsx";

export type RecordDetailViewProps = {
  album: PcRecordAlbum | null;
  highlightCopyId?: string;
  revealRipCopyId?: string;
  revealRipNonce?: number;
  onOpenArtist: (album: PcRecordAlbum) => void;
  onOpenLabel: (labelName: string) => void;
};

/**
 * Single-Page Liner Notes Detail View (Artist/Label drill-down & `<1024px` Plan B).
 * Uses opaque L2 `.pc-detail-panel` + top/outer ambient glow derived via
 * `usePcCoverColor` (Material Color Utilities; zero `backdrop-filter`).
 */
export function RecordDetailView({
  album,
  highlightCopyId,
  revealRipCopyId,
  revealRipNonce,
  onOpenArtist,
  onOpenLabel,
}: RecordDetailViewProps) {
  const reducedMotion = useReducedMotion();
  const glowHex = usePcCoverColor(album?.coverUrl, album?.dominantRgb);

  if (!album) {
    return (
      <section className="pc-detail-view">
        <p className="pc-meta-mono">未找到对应专辑</p>
      </section>
    );
  }

  const summary = formatHoldingsSummary(album.copies);
  const frameStyle = {
    "--pc-booth-glow-color": glowHex,
  } as CSSProperties;

  return (
    <motion.section
      key={album.id}
      className="pc-detail-view"
      aria-label={album.title}
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      transition={{
        duration: reducedMotion ? 0.15 : 0.25,
        ease: [0.3, 0, 0.8, 0.15],
      }}
    >
      <div className="pc-detail-frame" style={frameStyle}>
        <div className="pc-detail-glow" aria-hidden="true" />
        <div className="pc-detail-panel">
          <div className="pc-detail-layout">
            <div className="pc-detail-left">
              <CoverVisual album={album} priority />
              <h1 className="pc-detail-title">{album.title}</h1>
              <div className="pc-detail-meta">
                {album.artist && (
                  <>
                    <button
                      type="button"
                      className="pc-entity-link"
                      onClick={() => onOpenArtist(album)}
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
                      onClick={() => onOpenLabel(album.label)}
                    >
                      {album.label}
                    </button>
                  </>
                )}
              </div>
              <div className="pc-detail-action-row">
                <span className="pc-holdings-summary">{summary.booth}</span>
                {album.copies.length >= 2 && (
                  <button
                    type="button"
                    className="pc-btn-primary"
                    aria-disabled="true"
                    title="版本并排比较入口"
                  >
                    并排比较版本
                  </button>
                )}
              </div>
            </div>

            <div className="pc-detail-right">
              <div className="pc-section-label">藏品记录</div>
              <RecordCopiesList
                album={album}
                highlightCopyId={highlightCopyId}
                revealRipCopyId={revealRipCopyId}
                revealRipNonce={revealRipNonce}
              />
            </div>
          </div>
        </div>
      </div>
    </motion.section>
  );
}
