import { useEffect, useState } from "react";
import type { PcRecordAlbum } from "../types.ts";

export type RecordCopiesListProps = {
  album: PcRecordAlbum;
  highlightCopyId?: string | null;
  revealRipCopyId?: string | null;
  revealRipNonce?: number;
  /** Optional handler used by left sticky RecordBooth to open detail overlay on that copy. */
  onSelectCopy?: (copyId: string) => void;
};

/**
 * Shared divider-separated copy records + album liner notes used by both
 * Plan A left sticky `RecordBooth` and Plan B / overlay detail views.
 *
 * Strictly obeys R8 & V4.0 §7:
 *   - No nested cards (divider hairlines only).
 *   - `copy.role` only rendered when authoritative data provides it.
 *   - `acquiredAt` / `acquisitionChannel` shown honestly when present.
 *   - Rip paths collapsed by default and revealed on demand (`路径` / `收起路径`).
 *   - Zero nested interactive `<button>` inside `<button>`.
 */
export function RecordCopiesList({
  album,
  highlightCopyId,
  revealRipCopyId,
  revealRipNonce,
  onSelectCopy,
}: RecordCopiesListProps) {
  const [revealedPaths, setRevealedPaths] = useState<Record<string, boolean>>(
    () => (revealRipCopyId ? { [revealRipCopyId]: true } : {})
  );

  useEffect(() => {
    setRevealedPaths(revealRipCopyId ? { [revealRipCopyId]: true } : {});
  }, [album.id, revealRipCopyId, revealRipNonce]);

  const togglePath = (copyId: string) => {
    setRevealedPaths((prev) => ({
      ...prev,
      [copyId]: !prev[copyId],
    }));
  };

  return (
    <>
      <div className="pc-copies-list">
        {album.copies.map((copy) => {
          const isHighlighted =
            Boolean(highlightCopyId) && highlightCopyId === copy.copyId;
          const hasPaths = copy.ripPaths.length > 0;
          const showPath = Boolean(revealedPaths[copy.copyId]);
          const mediumLabel = copy.medium ?? copy.rawFormat ?? "";
          const acqParts = [
            copy.acquiredAt ? `购入 ${copy.acquiredAt}` : "",
            copy.acquisitionChannel ?? "",
          ].filter(Boolean);
          const factParts = [
            copy.selfDeclaredText,
            copy.conditionText,
            copy.shelfLocation,
          ].filter(Boolean);

          const headingInner = (
            <>
              {copy.role && (
                <>
                  <span className="pc-copy-role">{copy.role}</span>
                  <span className="pc-copy-sep">·</span>
                </>
              )}
              <span>{copy.edition}</span>
            </>
          );

          return (
            <article
              key={copy.copyId}
              className={`pc-copy-row${isHighlighted ? " is-highlighted-copy" : ""}${onSelectCopy ? " is-interactive" : ""}`}
              data-copy-id={copy.copyId}
              tabIndex={isHighlighted ? -1 : undefined}
              onClick={
                onSelectCopy
                  ? (e) => {
                      const target = e.target as HTMLElement | null;
                      if (target?.closest("button, a")) return;
                      const sel = window.getSelection()?.toString();
                      if (sel && sel.length > 0) return;
                      onSelectCopy(copy.copyId);
                    }
                  : undefined
              }
            >
              <div className="pc-copy-head">
                {onSelectCopy ? (
                  <button
                    type="button"
                    className="pc-copy-heading pc-copy-trigger"
                    onClick={() => onSelectCopy(copy.copyId)}
                    aria-label={`查看藏品 ${copy.edition} ${copy.indexLabel}`}
                  >
                    {headingInner}
                  </button>
                ) : (
                  <div className="pc-copy-heading">{headingInner}</div>
                )}
                <span className="pc-copy-index">
                  {mediumLabel ? `${mediumLabel} · ` : ""}
                  {copy.indexLabel}
                </span>
              </div>

              {copy.catalogDisplay && (
                <div className="pc-copy-catalog">{copy.catalogDisplay}</div>
              )}

              {copy.note && <p className="pc-copy-note">{copy.note}</p>}

              {factParts.length > 0 && (
                <div className="pc-copy-self-fact">
                  {factParts.join(" · ")}
                </div>
              )}

              {acqParts.length > 0 && (
                <div className="pc-copy-acq">{acqParts.join(" · ")}</div>
              )}

              {(copy.attachedRipLabel || copy.scanStatusText || hasPaths) && (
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
                        {copy.playable && (
                          <span className="pc-status-dot" aria-hidden="true" />
                        )}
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
    </>
  );
}
