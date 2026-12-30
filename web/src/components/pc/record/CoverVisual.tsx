import type { PcRecordAlbum } from "../types.ts";

export type CoverVisualProps = {
  album: PcRecordAlbum;
  priority?: boolean;
};

/**
 * Renders an album cover image with explicit intrinsic dimensions (zero CLS)
 * or a desaturated paper-grain typographic placeholder (zero "占位" wording).
 * Uses React 18-compatible lowercase `fetchpriority` attribute when prioritized.
 */
export function CoverVisual({ album, priority = false }: CoverVisualProps) {
  if (album.coverUrl) {
    return (
      <div className="pc-cover-box">
        <img
          className="pc-cover-img"
          src={album.coverUrl}
          alt={`${album.title} — ${album.artist}`}
          width={600}
          height={600}
          loading={priority ? "eager" : "lazy"}
          decoding="async"
          {...(priority
            ? ({ fetchpriority: "high" } as Record<string, string>)
            : {})}
        />
      </div>
    );
  }

  return (
    <div className="pc-cover-box">
      <div className={`pc-cover-ph pc-tone-${album.placeholderTone}`}>
        <span className="pc-ph-artist">{album.artist}</span>
        <div className="pc-ph-bottom">
          <div className="pc-ph-title">{album.title}</div>
          <div className="pc-ph-year">
            {album.year == null ? "年份未详" : album.year}
          </div>
        </div>
      </div>
    </div>
  );
}
