import { useEffect, useState } from "react";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import type { PcRecordAlbum } from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";

export type RecordDetailViewProps = {
  album: PcRecordAlbum | null;
  highlightCopyId?: string;
  revealRipCopyId?: string;
  onOpenArtist: (album: PcRecordAlbum) => void;
  onOpenLabel: (labelName: string) => void;
};

/**
 * Single-Page Liner Notes Detail View (Artist/Label drill-down & `<1024px` Plan B).
 *
 * PR 4.2 boundary:
 *   - Uses opaque L2 `.pc-detail-panel` WITHOUT dominant-color ambient glow (PR 4.3).
 *   - `并排比较版本` button shown ONLY when `copies.length >= 2` (placeholder entry).
 *   - Single `藏品记录` heading on the right (no duplicated count title).
 *   - Rip paths collapsed by default and toggled on demand (`路径` / `收起路径`).
 */
export function RecordDetailView({
  album,
  highlightCopyId,
  revealRipCopyId,
  onOpenArtist,
  onOpenLabel,
}: RecordDetailViewProps) {
  const [revealedPaths, setRevealedPaths] = useState<Record<string, boolean>>(
    () => (revealRipCopyId ? { [revealRipCopyId]: true } : {})
  );

  useEffect(() => {
    setRevealedPaths(revealRipCopyId ? { [revealRipCopyId]: true } : {});
  }, [album?.id, revealRipCopyId]);

  if (!album) {
    return (
      <section className="pc-detail-view">
        <p className="pc-meta-mono">未找到对应专辑</p>
      </section>
    );
  }

  const summary = formatHoldingsSummary(album.copies);

  const togglePath = (copyId: string) => {
    setRevealedPaths((prev) => ({
      ...prev,
      [copyId]: !prev[copyId],
    }));
  };

  return (
    <section className="pc-detail-view" aria-label={album.title}>
      <div className="pc-detail-panel">
        <div className="pc-detail-layout">
          <div className="pc-detail-left">
            <CoverVisual album={album} priority />
            <h1 className="pc-detail-title">{album.title}</h1>
            <div className="pc-detail-meta">
              <button
                type="button"
                className="pc-entity-link"
                onClick={() => onOpenArtist(album)}
              >
                {album.artist}
              </button>
              <span aria-hidden="true">·</span>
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
            <div className="pc-copies-list">
              {album.copies.map((copy) => {
                const isHighlighted = highlightCopyId === copy.copyId;
                const hasPaths = copy.ripPaths.length > 0;
                const showPath = Boolean(revealedPaths[copy.copyId]);
                const mediumLabel = copy.medium ?? copy.rawFormat ?? "";

                return (
                  <article
                    key={copy.copyId}
                    className={`pc-copy-row${isHighlighted ? " is-highlighted-copy" : ""}`}
                    data-copy-id={copy.copyId}
                  >
                    <div className="pc-copy-head">
                      <div className="pc-copy-heading">
                        {copy.role && (
                          <>
                            <span className="pc-copy-role">{copy.role}</span>
                            <span className="pc-copy-sep">·</span>
                          </>
                        )}
                        <span>{copy.edition}</span>
                      </div>
                      <span className="pc-copy-index">
                        {mediumLabel ? `${mediumLabel} · ` : ""}
                        {copy.indexLabel}
                      </span>
                    </div>

                    {copy.catalogDisplay && (
                      <div className="pc-copy-catalog">
                        {copy.catalogDisplay}
                      </div>
                    )}

                    {copy.note && <p className="pc-copy-note">{copy.note}</p>}

                    {(copy.selfDeclaredText ||
                      copy.conditionText ||
                      copy.shelfLocation) && (
                      <div className="pc-copy-self-fact">
                        {[
                          copy.selfDeclaredText,
                          copy.conditionText,
                          copy.shelfLocation,
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </div>
                    )}

                    {(copy.attachedRipLabel ||
                      copy.scanStatusText ||
                      hasPaths) && (
                      <div className="pc-copy-rip-row">
                        <div className="pc-copy-rip-line">
                          <span>
                            {copy.attachedRipLabel ?? ""}
                            {hasPaths && (
                              <>
                                {copy.attachedRipLabel ? " " : ""}
                                <button
                                  type="button"
                                  className="pc-copy-path-toggle"
                                  aria-expanded={showPath}
                                  onClick={() => togglePath(copy.copyId)}
                                >
                                  {showPath ? "收起路径" : "路径"}
                                </button>
                              </>
                            )}
                          </span>
                          {copy.scanStatusText && (
                            <span className="pc-scan-status">
                              <span
                                className="pc-status-dot"
                                aria-hidden="true"
                              />
                              {copy.scanStatusText}
                            </span>
                          )}
                        </div>
                        {hasPaths && showPath && (
                          <div className="pc-copy-rip-path">
                            {copy.ripPaths.map((p) => (
                              <div key={p}>{p}</div>
                            ))}
                          </div>
                        )}
                      </div>
                    )}
                  </article>
                );
              })}
            </div>

            {album.albumNote && (
              <section className="pc-album-notes-section">
                <div className="pc-section-label">专辑手记</div>
                <p className="pc-album-notes-body">{album.albumNote}</p>
              </section>
            )}
          </div>
        </div>
      </div>
    </section>
  );
}
