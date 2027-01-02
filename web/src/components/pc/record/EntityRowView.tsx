import { useMemo, type CSSProperties } from "react";
import { motion, useReducedMotion } from "motion/react";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import type { PcRecordAlbum } from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";
import { buildEntityRowData } from "./recordWallModel.ts";

export type EntityRowViewProps = {
  allAlbums: PcRecordAlbum[];
  route:
    | { type: "artist"; artistId?: string; name: string }
    | { type: "label"; name: string };
  activeFlightAlbumId?: string | null;
  onOpenDetail: (albumId: string, focusSelector: string) => void;
  onOpenEntity: (
    next:
      | { type: "artist"; artistId?: string; name: string }
      | { type: "label"; name: string },
    focusSelector?: string
  ) => void;
};

/**
 * Artist / Label Row View.
 * Strictly aggregates from owned `allAlbums` (NEVER calls `/api/v1/pop/artists`).
 * - 56px / 700 hero title + factual `共 N 张专辑 · N 份藏品` (no completion %).
 * - Single year label above each cover (zero duplicate year display).
 * - Bare cross-links (zero `厂牌：`/`艺人：` prefixes).
 * - `<6` albums enlarge to fill one full row + display `入藏与收藏记录` below.
 * - Supports shared-cover flight landing slot via `[data-entity-cover-id]`.
 */
export function EntityRowView({
  allAlbums,
  route,
  activeFlightAlbumId = null,
  onOpenDetail,
  onOpenEntity,
}: EntityRowViewProps) {
  const isArtist = route.type === "artist";
  const reducedMotion = useReducedMotion();
  const data = useMemo(
    () => buildEntityRowData(allAlbums, route),
    [allAlbums, route]
  );

  const gridClass = [
    "pc-entity-grid",
    data.isFew && !data.isSingle ? "is-few" : "",
    data.isSingle ? "is-single" : "",
  ]
    .filter(Boolean)
    .join(" ");

  const fewStyle =
    data.isFew && !data.isSingle
      ? ({ "--pc-entity-few-cols": data.albums.length } as CSSProperties)
      : undefined;

  return (
    <section className="pc-entity-view" aria-label={route.name}>
      <header className="pc-entity-header">
        <div className="pc-entity-header-left">
          <h1 className="pc-entity-title">{route.name}</h1>
        </div>
        <div className="pc-entity-summary">
          共 {data.albums.length} 张专辑 · {data.totalCopies} 份藏品
        </div>
      </header>

      {data.albums.length === 0 ? (
        <div className="pc-wall-empty">暂无相关收藏记录</div>
      ) : (
        <div className={gridClass} style={fewStyle}>
          {data.albums.map((album) => {
            const crossName = isArtist ? album.label : album.artist;
            const cardHoldings = formatHoldingsSummary(album.copies).card;
            const focusSelector = `.pc-entity-card-trigger[data-album-id="${CSS.escape(album.id)}"]`;
            const isFlightTarget = activeFlightAlbumId === album.id;

            return (
              <motion.article
                key={album.id}
                className="pc-entity-card"
                initial={isFlightTarget ? false : { opacity: 0 }}
                animate={{ opacity: 1 }}
                transition={{
                  duration: reducedMotion ? 0.15 : 0.25,
                  ease: [0.2, 0, 0, 1],
                }}
              >
                <div className="pc-entity-year-head">
                  {album.year == null ? "年份未详" : album.year}
                </div>
                <button
                  type="button"
                  className="pc-entity-card-trigger"
                  data-album-id={album.id}
                  onClick={() => onOpenDetail(album.id, focusSelector)}
                >
                  <div
                    className={`pc-entity-cover-slot${isFlightTarget ? " is-flight-hidden" : ""}`}
                    data-entity-cover-id={album.id}
                  >
                    <CoverVisual album={album} priority={data.isFew} thumbWidth={300} />
                  </div>
                  <div className="pc-card-row-top">
                    <span className="pc-card-title" title={album.title}>
                      {album.title}
                    </span>
                  </div>
                  {cardHoldings && (
                    <div className="pc-card-row-sub">
                      <span className="pc-card-holdings">{cardHoldings}</span>
                    </div>
                  )}
                </button>
                {crossName && (
                  <div className="pc-entity-card-cross">
                    <button
                      type="button"
                      className="pc-entity-link"
                      title={crossName}
                      onClick={() =>
                        onOpenEntity(
                          isArtist
                            ? { type: "label", name: crossName }
                            : {
                                type: "artist",
                                artistId: album.artistId,
                                name: crossName,
                              },
                          focusSelector
                        )
                      }
                    >
                      {crossName}
                    </button>
                  </div>
                )}
              </motion.article>
            );
          })}
        </div>
      )}

      {data.isFew && data.records.length > 0 && (
        <section className="pc-entity-records">
          <h2 className="pc-entity-records-heading">入藏与收藏记录</h2>
          <div>
            {data.records.map(({ album, copy }) => (
              <div key={copy.copyId} className="pc-entity-record-row">
                <span className="pc-entity-record-year">
                  {album.year ?? "未详"}
                </span>
                <div className="pc-entity-record-main">
                  <div className="pc-entity-record-title">
                    {album.title}
                    {copy.role ? ` · ${copy.role}` : ""}
                  </div>
                  <div className="pc-entity-record-meta">
                    {copy.edition}
                    {copy.catalogCode ? ` · ${copy.catalogCode}` : ""}
                  </div>
                  {copy.note && (
                    <div className="pc-entity-record-note">{copy.note}</div>
                  )}
                </div>
                <div className="pc-entity-record-side">
                  <span>
                    {copy.medium ?? copy.rawFormat ?? ""} {copy.indexLabel}
                  </span>
                  {copy.scanStatusText && (
                    <span className="pc-scan-status">
                      {copy.playable && <span className="pc-status-dot" aria-hidden="true" />}
                      {copy.scanStatusText}
                    </span>
                  )}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}
    </section>
  );
}
