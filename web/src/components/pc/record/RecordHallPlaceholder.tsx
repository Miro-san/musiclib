import type { CSSProperties } from "react";
import { usePcCoverColor } from "../hooks/usePcCoverColor.ts";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import type { PcRecordAlbum, PcViewRoute } from "../types.ts";

type RecordHallPlaceholderProps = {
  albums: PcRecordAlbum[];
  loading: boolean;
  error: string | null;
  route: PcViewRoute;
  selectedAlbumId: string | null;
  onSelectAlbum: (albumId: string) => void;
  onNavigateRoute: (route: PcViewRoute, fromLabel?: string) => void;
};

function CoverVisual({
  album,
  priority = false,
}: {
  album: PcRecordAlbum;
  priority?: boolean;
}) {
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
        <div>
          <div className="pc-ph-title">{album.title}</div>
          <div className="pc-ph-year">
            {album.year == null ? "年份未详" : album.year}
          </div>
        </div>
      </div>
    </div>
  );
}

/**
 * PR 4.1 Integration Anchor for the Record Hall.
 * Verifies live/synthetic data adapter, Material Color Utilities dominant color
 * extraction, query-param subview navigation, and `useGalleryHistory` roundtrips
 * before PR 4.2–4.4 replace it with the full Record Wall, Booth, and `⌘K` panel.
 */
export function RecordHallPlaceholder({
  albums,
  loading,
  error,
  route,
  selectedAlbumId,
  onSelectAlbum,
  onNavigateRoute,
}: RecordHallPlaceholderProps) {
  const activeAlbum =
    albums.find((a) => a.id === selectedAlbumId) ?? albums[0] ?? null;

  const glowHex = usePcCoverColor(
    activeAlbum?.coverUrl,
    activeAlbum?.dominantRgb
  );

  if (loading) {
    return (
      <p className="pc-meta-mono" aria-live="polite">
        正在载入唱片馆…
      </p>
    );
  }

  if (error) {
    return (
      <p className="pc-meta-mono" role="alert">
        {error}
      </p>
    );
  }

  if (route.type === "artist" || route.type === "label") {
    const isArtist = route.type === "artist";
    const matched = albums
      .filter((a) =>
        isArtist
          ? route.artistId
            ? a.artistId === route.artistId || a.artist === route.name
            : a.artist === route.name
          : a.label === route.name
      )
      .sort((a, b) => (a.year ?? 9999) - (b.year ?? 9999));
    const totalCopies = matched.reduce((sum, a) => sum + a.copies.length, 0);

    return (
      <section className="pc-entity-preview" aria-label={route.name}>
        <h1 className="pc-entity-hero">{route.name}</h1>
        <p className="pc-meta-mono">
          共 {matched.length} 张专辑 · {totalCopies} 份藏品
        </p>
        <div
          className="pc-stage-grid-cards"
          style={{ marginTop: "var(--pc-space-8)" }}
        >
          {matched.map((album) => (
            <button
              key={album.id}
              type="button"
              className="pc-stage-card"
              onClick={() =>
                onNavigateRoute({ type: "detail", albumId: album.id }, route.name)
              }
            >
              <CoverVisual album={album} />
              <span className="pc-card-title">{album.title}</span>
              <span className="pc-meta-mono">{album.year ?? "年份未详"}</span>
            </button>
          ))}
        </div>
      </section>
    );
  }

  if (route.type === "detail") {
    const album = albums.find((a) => a.id === route.albumId) ?? activeAlbum;
    if (!album) {
      return <p className="pc-meta-mono">未找到对应专辑</p>;
    }
    const summary = formatHoldingsSummary(album.copies);
    return (
      <section
        className="pc-booth-card"
        style={
          { "--pc-booth-glow-color": glowHex } as CSSProperties
        }
      >
        <h1 className="pc-booth-title">{album.title}</h1>
        <div className="pc-booth-meta">
          <button
            type="button"
            className="pc-entity-link"
            onClick={() =>
              onNavigateRoute(
                { type: "artist", artistId: album.artistId, name: album.artist },
                album.title
              )
            }
          >
            {album.artist}
          </button>
          <span>·</span>
          <span className="pc-meta-mono">{album.year ?? "年份未详"}</span>
          {album.label && (
            <>
              <span>·</span>
              <button
                type="button"
                className="pc-entity-link"
                onClick={() =>
                  onNavigateRoute(
                    { type: "label", name: album.label },
                    album.title
                  )
                }
              >
                {album.label}
              </button>
            </>
          )}
        </div>
        <p className="pc-meta-mono" style={{ marginTop: "var(--pc-space-4)" }}>
          {summary.booth}
        </p>
        <div style={{ marginTop: "var(--pc-space-4)" }}>
          {album.copies.map((copy) => (
            <div key={copy.copyId} className="pc-divider-row">
              <div className="pc-card-row">
                <span>
                  {copy.role ? `${copy.role} · ` : ""}
                  {copy.edition}
                </span>
                <span className="pc-meta-mono">
                  {copy.medium ?? copy.rawFormat ?? ""} {copy.indexLabel}
                </span>
              </div>
              <div className="pc-meta-mono">{copy.catalogDisplay}</div>
            </div>
          ))}
        </div>
      </section>
    );
  }

  const boothStyle = {
    "--pc-booth-glow-color": glowHex,
  } as CSSProperties;

  return (
    <div className="pc-stage-grid">
      {activeAlbum && (
        <aside className="pc-booth-wrap" style={boothStyle} aria-label="当前展位">
          <div className="pc-booth-glow" aria-hidden="true" />
          <section className="pc-booth-card">
            <CoverVisual album={activeAlbum} priority />
            <h1 className="pc-booth-title">{activeAlbum.title}</h1>
            <div className="pc-booth-meta">
              <button
                type="button"
                className="pc-entity-link"
                onClick={() =>
                  onNavigateRoute(
                    {
                      type: "artist",
                      artistId: activeAlbum.artistId,
                      name: activeAlbum.artist,
                    },
                    "唱片墙"
                  )
                }
              >
                {activeAlbum.artist}
              </button>
              <span>·</span>
              <span className="pc-meta-mono">
                {activeAlbum.year ?? "年份未详"}
              </span>
              {activeAlbum.label && (
                <>
                  <span>·</span>
                  <button
                    type="button"
                    className="pc-entity-link"
                    onClick={() =>
                      onNavigateRoute(
                        { type: "label", name: activeAlbum.label },
                        "唱片墙"
                      )
                    }
                  >
                    {activeAlbum.label}
                  </button>
                </>
              )}
            </div>
            <p
              className="pc-meta-mono"
              style={{ marginTop: "var(--pc-space-4)" }}
            >
              {formatHoldingsSummary(activeAlbum.copies).booth}
            </p>
          </section>
        </aside>
      )}

      <section aria-label="唱片墙">
        <div className="pc-stage-wall-head">
          <span className="pc-meta-mono">全部收藏 · {albums.length} 张</span>
        </div>
        <div className="pc-stage-grid-cards">
          {albums.slice(0, 18).map((album) => {
            const isSelected = activeAlbum?.id === album.id;
            return (
              <button
                key={album.id}
                type="button"
                className={`pc-stage-card${isSelected ? " is-selected" : ""}`}
                data-album-id={album.id}
                aria-pressed={isSelected}
                onClick={() => onSelectAlbum(album.id)}
              >
                <CoverVisual album={album} />
                <div className="pc-card-row">
                  <span className="pc-card-title">{album.title}</span>
                  <span className="pc-meta-mono">{album.year ?? "—"}</span>
                </div>
                <span className="pc-card-sub">
                  {album.artist} · {formatHoldingsSummary(album.copies).card}
                </span>
              </button>
            );
          })}
        </div>
      </section>
    </div>
  );
}
