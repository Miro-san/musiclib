import { useEffect, useState, type CSSProperties } from "react";
import { motion, useReducedMotion } from "motion/react";
import type { DataSourceMode } from "../../../types/collection.ts";
import { usePcCoverColor } from "../hooks/usePcCoverColor.ts";
import type { PcRecordAlbum, PcRecordTrack } from "../types.ts";
import { RecordDetailContent } from "./RecordDetailContent.tsx";

export type RecordDetailViewProps = {
  album: PcRecordAlbum | null;
  dataSource: DataSourceMode;
  highlightCopyId?: string;
  revealRipCopyId?: string;
  revealRipNonce?: number;
  onOpenArtist: (album: PcRecordAlbum) => void;
  onOpenLabel: (labelName: string) => void;
};

/**
 * Single-Page Liner Notes Detail View (`<1024px` Plan B).
 * Uses opaque L2 `.pc-detail-panel` + top/outer ambient glow derived via
 * `usePcCoverColor` (Material Color Utilities; zero `backdrop-filter`).
 * Shares `RecordDetailContent` with the desktop non-fullscreen overlay.
 */
export function RecordDetailView({
  album,
  dataSource,
  highlightCopyId,
  revealRipCopyId,
  revealRipNonce,
  onOpenArtist,
  onOpenLabel,
}: RecordDetailViewProps) {
  const reducedMotion = useReducedMotion();
  const glowHex = usePcCoverColor(album?.coverUrl, album?.dominantRgb);
  const [activeLyricTrack, setActiveLyricTrack] =
    useState<PcRecordTrack | null>(null);

  useEffect(() => {
    setActiveLyricTrack(null);
  }, [album?.id]);

  if (!album) {
    return (
      <section className="pc-detail-view">
        <p className="pc-meta-mono">未找到对应专辑</p>
      </section>
    );
  }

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
          <RecordDetailContent
            album={album}
            dataSource={dataSource}
            highlightCopyId={highlightCopyId}
            revealRipCopyId={revealRipCopyId}
            revealRipNonce={revealRipNonce}
            activeLyricTrack={activeLyricTrack}
            onSelectLyricTrack={setActiveLyricTrack}
            onOpenArtist={onOpenArtist}
            onOpenLabel={onOpenLabel}
          />
        </div>
      </div>
    </motion.section>
  );
}
