import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type {
  ApiPopAlbum,
  ApiPopArtist,
  DataSourceMode,
  MobileTheme,
  NavEntryType,
  PopTabIndex,
} from "../types";
import { DECADE_DATA } from "../palettes";
import {
  formatPopArtistCardCount,
  resolveDisplayName,
  resolvePopArtistCoverUrl,
} from "../artistFallback";
import { getWindowedIndices } from "../navigation";
import {
  expandDecadeLimit,
  getDecadeVisibleCount,
  groupAlbumsByDecade,
  resolveActiveDecadeFromIntersections,
} from "../decadeWindow";
import { isAlbumPendingRip } from "../copyStatus";
import { toCoverThumbUrl } from "../../lib/coverThumb";
import { mobileApi } from "../api";
import {
  AudioStatusDot,
  formatAcquiredYM,
  formatTrackDurationTotal,
  getAlbumAcquiredRaw,
  getAlbumDigitalStatus,
  getAlbumFormatSummary,
  getAlbumPrimaryLabel,
  getArtistInitialChar,
  ThemeToggleIcon,
} from "./shared";

interface PopHallScreenProps {
  isActive?: boolean;
  mode: DataSourceMode;
  theme: MobileTheme;
  onToggleTheme: () => void;
  activeTab: PopTabIndex;
  onTabChange: (tab: PopTabIndex) => void;
  albums: ApiPopAlbum[];
  allAlbums?: ApiPopAlbum[];
  pendingRipCount?: number;
  onlyPendingRip?: boolean;
  onToggleOnlyPendingRip?: () => void;
  artists: ApiPopArtist[];
  currentAlbumIdx: number;
  jumpToken?: number;
  onCurrentAlbumIdxChange: (idx: number) => void;
  onActiveDecadeChange: (decade: string) => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
  onToast: (msg: string) => void;
}

const POP_TABS = ["专辑", "艺人", "年代", "近期"] as const;

export function PopHallScreen({
  isActive = true,
  mode,
  theme,
  onToggleTheme,
  activeTab,
  onTabChange,
  albums,
  allAlbums,
  pendingRipCount = 0,
  onlyPendingRip = false,
  onToggleOnlyPendingRip,
  artists,
  currentAlbumIdx,
  jumpToken = 0,
  onCurrentAlbumIdxChange,
  onActiveDecadeChange,
  onOpenDetail,
  onToast,
}: PopHallScreenProps) {
  const [flippedId, setFlippedId] = useState<string | null>(null);
  const [loadedFullAlbums, setLoadedFullAlbums] = useState<Record<string, ApiPopAlbum>>({});
  const [loadingFlipId, setLoadingFlipId] = useState<string | null>(null);
  const [activeDecade, setActiveDecade] = useState<string>(DECADE_DATA[0].decade);
  const [artistRenderLimit, setArtistRenderLimit] = useState(40);
  const [decadeLimits, setDecadeLimits] = useState<Record<string, number>>({});

  const pagerRef = useRef<HTMLDivElement>(null);
  const stageScrollRef = useRef<HTMLDivElement>(null);
  const decadesScrollRef = useRef<HTMLDivElement>(null);
  const pagerLockUntil = useRef<number>(0);
  const decadeLockUntil = useRef<number>(0);
  const decadeRefs = useRef<Record<string, HTMLElement | null>>({});
  const stageRestoredRef = useRef(false);
  const lastJumpTokenRef = useRef(jumpToken);

  const safeIdx =
    albums.length > 0 ? Math.max(0, Math.min(albums.length - 1, currentAlbumIdx)) : 0;
  const windowedSet = useMemo(
    () => new Set(getWindowedIndices(safeIdx, albums.length, 1)),
    [safeIdx, albums.length]
  );

  // Silent synchronous restore on mount & when kept-alive hall becomes active
  useLayoutEffect(() => {
    if (!isActive) return;
    const pager = pagerRef.current;
    if (pager) {
      const target = pager.children[activeTab] as HTMLElement | undefined;
      if (target && Math.abs(pager.scrollLeft - target.offsetLeft) > 8) {
        pager.scrollLeft = target.offsetLeft;
      }
    }
    const sc = stageScrollRef.current;
    if (!sc || albums.length === 0 || stageRestoredRef.current) return;
    const h = sc.clientHeight || 1;
    sc.scrollTop = safeIdx * h;
    stageRestoredRef.current = true;
  }, [isActive, albums.length, safeIdx, activeTab]);

  // Sync horizontal pager when activeTab changes from parent / tab tap
  useEffect(() => {
    if (!isActive) return;
    const pager = pagerRef.current;
    if (!pager) return;
    const target = pager.children[activeTab] as HTMLElement | undefined;
    if (!target) return;
    if (Math.abs(pager.scrollLeft - target.offsetLeft) > 8) {
      pagerLockUntil.current = Date.now() + 380;
      pager.scrollTo({ left: target.offsetLeft, behavior: "smooth" });
    }
  }, [isActive, activeTab]);

  // Smooth vertical stage scroll ONLY when triggered explicitly via Quick Navigator jumpToken
  useEffect(() => {
    if (jumpToken === lastJumpTokenRef.current) return;
    lastJumpTokenRef.current = jumpToken;
    const sc = stageScrollRef.current;
    if (!sc || albums.length === 0) return;
    const h = sc.clientHeight || 1;
    sc.scrollTo({ top: safeIdx * h, behavior: "smooth" });
  }, [jumpToken, safeIdx, albums.length]);

  // Clear flip state when moving to another album
  useEffect(() => {
    setFlippedId(null);
  }, [safeIdx]);

  const handlePagerScroll = () => {
    if (!isActive) return;
    const pager = pagerRef.current;
    if (!pager || Date.now() < pagerLockUntil.current) return;
    const w = pager.offsetWidth || 1;
    const idx = Math.max(0, Math.min(POP_TABS.length - 1, Math.round(pager.scrollLeft / w))) as PopTabIndex;
    if (idx !== activeTab) {
      onTabChange(idx);
    }
  };

  const handleStageScroll = () => {
    if (!isActive) return;
    const sc = stageScrollRef.current;
    if (!sc || albums.length === 0) return;
    const h = sc.clientHeight || 1;
    const idx = Math.max(0, Math.min(albums.length - 1, Math.round(sc.scrollTop / h)));
    if (idx !== safeIdx) {
      onCurrentAlbumIdxChange(idx);
    }
  };

  const handleTabClick = (idx: PopTabIndex) => {
    if (idx === activeTab) {
      if (idx === 0) {
        if (safeIdx > 0) {
          onCurrentAlbumIdxChange(0);
          stageScrollRef.current?.scrollTo({ top: 0, behavior: "smooth" });
        } else if (flippedId) {
          setFlippedId(null);
        }
      }
      return;
    }
    pagerLockUntil.current = Date.now() + 380;
    const pager = pagerRef.current;
    const target = pager?.children[idx] as HTMLElement | undefined;
    if (pager && target) {
      pager.scrollTo({ left: target.offsetLeft, behavior: "smooth" });
    }
    onTabChange(idx);
  };

  const handleToggleFlip = async (album: ApiPopAlbum) => {
    if (flippedId === album.id) {
      setFlippedId(null);
      return;
    }
    setFlippedId(album.id);
    const hasTracks = album.releases.some((r) => r.tracks && r.tracks.length > 0);
    if (!hasTracks && !loadedFullAlbums[album.id]) {
      setLoadingFlipId(album.id);
      try {
        const full = await mobileApi.getPopAlbum(mode, album.id);
        setLoadedFullAlbums((prev) => ({ ...prev, [album.id]: full }));
      } catch {
        // leave graceful summary fallback on back face
      } finally {
        setLoadingFlipId(null);
      }
    }
  };

  // Sorted artists A–Z (filtered to pending-rip artists when toggle is active)
  const pendingArtistIds = useMemo(() => {
    if (!onlyPendingRip) return null;
    const ids = new Set<string>();
    for (const a of albums) {
      if (a.primary_artist_id) ids.add(a.primary_artist_id);
    }
    return ids;
  }, [onlyPendingRip, albums]);

  const sortedArtists = useMemo(() => {
    const base = pendingArtistIds
      ? artists.filter((a) => pendingArtistIds.has(a.artist_id))
      : artists;
    return [...base].sort((a, b) =>
      getArtistInitialChar(resolveDisplayName(a.display_name, a.canonical_name)).localeCompare(
        getArtistInitialChar(resolveDisplayName(b.display_name, b.canonical_name))
      )
    );
  }, [artists, pendingArtistIds]);

  const artistCompleteMap = useMemo(() => {
    const m = new Map<string, boolean>();
    for (const a of artists) {
      m.set(a.artist_id, Boolean(a.badges?.studio_complete));
    }
    return m;
  }, [artists]);

  // Decade grouping
  const albumsByDecade = useMemo(
    () => groupAlbumsByDecade(albums, DECADE_DATA),
    [albums]
  );

  const populatedDecades = useMemo(
    () => DECADE_DATA.filter((d) => (albumsByDecade.map.get(d.decade)?.length ?? 0) > 0),
    [albumsByDecade]
  );

  // Ensure activeDecade points to a populated bucket if available
  useEffect(() => {
    if (populatedDecades.length === 0) return;
    if (!populatedDecades.some((d) => d.decade === activeDecade)) {
      const next = populatedDecades[0].decade;
      setActiveDecade(next);
      onActiveDecadeChange(next);
    }
  }, [populatedDecades, activeDecade, onActiveDecadeChange]);

  // IntersectionObserver with 450ms jump lock syncing decade anchor & Silk palette
  useEffect(() => {
    if (!isActive || activeTab !== 2) return;
    const rootEl = decadesScrollRef.current;
    if (!rootEl) return;
    const observer = new IntersectionObserver(
      (entries) => {
        const next = resolveActiveDecadeFromIntersections(
          entries.map((e) => ({
            isIntersecting: e.isIntersecting,
            top: e.boundingClientRect.top,
            decade: e.target.getAttribute("data-decade"),
          })),
          Date.now(),
          decadeLockUntil.current,
          activeDecade
        );
        if (next !== activeDecade) {
          setActiveDecade(next);
          onActiveDecadeChange(next);
        }
      },
      { root: rootEl, rootMargin: "-8% 0px -68% 0px", threshold: 0.01 }
    );
    for (const d of populatedDecades) {
      const el = decadeRefs.current[d.decade];
      if (el) observer.observe(el);
    }
    return () => observer.disconnect();
  }, [isActive, activeTab, populatedDecades, activeDecade, onActiveDecadeChange]);

  const jumpToDecade = (decade: string) => {
    decadeLockUntil.current = Date.now() + 450;
    setActiveDecade(decade);
    onActiveDecadeChange(decade);
    const el = decadeRefs.current[decade];
    const sc = decadesScrollRef.current;
    if (el && sc) {
      sc.scrollTo({ top: Math.max(0, el.offsetTop - 62), behavior: "smooth" });
    }
  };

  // Recent pane grouped by acquisition/viewed year
  const recentGrouped = useMemo(() => {
    const decorated = albums.map((a) => {
      const acq = getAlbumAcquiredRaw(a);
      const sortKey = acq || a.last_viewed_at || (a.first_release_year ? `${a.first_release_year}-01-01` : "");
      const yr = acq ? acq.slice(0, 4) : a.last_viewed_at ? a.last_viewed_at.slice(0, 4) : "";
      return { album: a, acqYM: formatAcquiredYM(acq), sortKey, yr: yr || "近期" };
    });
    decorated.sort((a, b) => b.sortKey.localeCompare(a.sortKey));
    const map = new Map<string, typeof decorated>();
    for (const item of decorated) {
      const list = map.get(item.yr) ?? [];
      list.push(item);
      map.set(item.yr, list);
    }
    return [...map.entries()];
  }, [albums]);

  return (
    <div style={{ position: "relative", width: "100%", height: "100%" }}>
      <div className="ml-top-scrim" aria-hidden="true" />
      <header className="ml-top-chrome">
        <nav className="ml-pop-top-tabs" role="tablist" aria-label="流行馆子视图">
          {POP_TABS.map((label, idx) => (
            <button
              key={label}
              type="button"
              role="tab"
              aria-selected={activeTab === idx}
              className={`ml-pop-tab-btn ${activeTab === idx ? "active" : ""}`}
              onClick={() => handleTabClick(idx as PopTabIndex)}
            >
              {label}
            </button>
          ))}
        </nav>
        <div className="ml-top-right-actions">
          {onToggleOnlyPendingRip && (pendingRipCount > 0 || onlyPendingRip) && (
            <button
              type="button"
              className={`ml-pending-filter-btn ${onlyPendingRip ? "active" : ""}`}
              aria-pressed={onlyPendingRip}
              onClick={onToggleOnlyPendingRip}
            >
              <span className="ml-dot-mini wait" aria-hidden="true" />
              <span>
                {onlyPendingRip ? "待抓轨" : `待抓轨 ${pendingRipCount}`}
              </span>
            </button>
          )}
          <ThemeToggleIcon theme={theme} onToggle={onToggleTheme} />
        </div>
      </header>

      <div ref={pagerRef} onScroll={handlePagerScroll} className="ml-pager" id="ml-pop-pager">
        {/* Pane 0: Vertical Snap Frameless Albums Stage (3-Slide Windowed + On-Demand Flip Back) */}
        <div className="ml-pane" data-pop-view="albums">
          {albums.length === 0 ? (
            <div className="ml-empty-stage">
              <div className="ml-empty-rule" />
              <div className="ml-empty-title">暂无流行馆藏</div>
              <div className="ml-empty-sub">通过底部右侧入库按钮登记第一张专辑。</div>
            </div>
          ) : (
            <div
              ref={stageScrollRef}
              onScroll={handleStageScroll}
              className="ml-stage-scroll"
              id="ml-stage-scroll"
              aria-label="流行专辑舞台"
            >
              {albums.map((album, idx) => {
                const inWindow = windowedSet.has(idx);
                if (!inWindow) {
                  // Lightweight snap placeholder keeps scroll height accurate for 1,000+ albums
                  return (
                    <article
                      key={album.id}
                      className="ml-album-slide"
                      aria-hidden="true"
                    />
                  );
                }

                const isFlipped = flippedId === album.id;
                const detailed = loadedFullAlbums[album.id] ?? album;
                const tracks = detailed.releases[0]?.tracks ?? [];
                const primaryLabel = getAlbumPrimaryLabel(album);
                const formatSummary = getAlbumFormatSummary(album);
                const acquiredYM = formatAcquiredYM(getAlbumAcquiredRaw(album));
                const digStatus = getAlbumDigitalStatus(album);
                const isGold = album.primary_artist_id
                  ? Boolean(artistCompleteMap.get(album.primary_artist_id))
                  : false;
                const identityLine = [
                  album.first_release_year ? String(album.first_release_year) : "",
                  primaryLabel,
                ]
                  .filter(Boolean)
                  .join(" · ");
                const story = album.archive?.liner_notes?.trim() ?? "";

                return (
                  <article key={album.id} className="ml-album-slide">
                    <div className="ml-flip-stage">
                      <div
                        className={`ml-flip-inner ${isFlipped ? "is-flipped" : ""}`}
                        onClick={() => handleToggleFlip(album)}
                      >
                        {/* Front Face */}
                        <div className={`ml-cover-face ml-cover-front ${isGold ? "gold-aura" : ""}`}>
                          {album.cover_url ? (
                            <img
                              src={toCoverThumbUrl(album.cover_url, 600) ?? undefined}
                              alt={album.title}
                              loading="lazy"
                            />
                          ) : (
                            <div className="ml-pop-cover-empty">
                              {album.first_release_year && (
                                <div className="ml-mono" style={{ fontSize: 11, color: "var(--accent)", letterSpacing: "0.08em" }}>
                                  {album.first_release_year}
                                </div>
                              )}
                              <div className="ml-serif" style={{ fontSize: 26, fontWeight: 700, lineHeight: 1.2 }}>
                                {album.title}
                              </div>
                              <div style={{ fontSize: 13, color: "var(--text-2)" }}>
                                {album.artist_display}
                              </div>
                            </div>
                          )}
                          <div className="ml-specular-sheen" aria-hidden="true" />
                        </div>

                        {/* Back Face: Mounted on demand only when flipped to save DOM/GPU memory */}
                        {isFlipped && (
                          <div className="ml-cover-face ml-cover-back">
                            <div className="ml-back-head">
                              <span>曲目</span>
                              <span className="ml-mono">
                                {loadingFlipId === album.id
                                  ? "读取中…"
                                  : tracks.length > 0
                                  ? `${tracks.length} 首`
                                  : "暂无曲目"}
                              </span>
                            </div>

                            {loadingFlipId === album.id ? (
                              <div style={{ flex: 1, display: "flex", alignItems: "center", justifyContent: "center", fontSize: 12, color: "var(--text-3)" }}>
                                正在读取曲目表…
                              </div>
                            ) : tracks.length > 0 ? (
                              <ul className="ml-back-tracks">
                                {tracks.map((tr) => (
                                  <li key={`${tr.disc_number}-${tr.track_number}`}>
                                    <span style={{ minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                                      <span className="ml-no">
                                        {String(tr.track_number).padStart(2, "0")}
                                      </span>
                                      {tr.title}
                                    </span>
                                    {tr.duration && <span className="ml-dur">{tr.duration}</span>}
                                  </li>
                                ))}
                              </ul>
                            ) : (
                              <div style={{ flex: 1, display: "flex", flexDirection: "column", justifyContent: "center", gap: 8, fontSize: 12.5, color: "var(--text-2)", lineHeight: 1.6 }}>
                                <div>
                                  {identityLine || formatSummary || "已登记馆藏版本"}
                                </div>
                                {story && (
                                  <div style={{ color: "var(--text-3)", fontSize: 12 }}>
                                    {story}
                                  </div>
                                )}
                              </div>
                            )}

                            <div className="ml-cover-back-foot">
                              <span>
                                {tracks.length > 0 ? formatTrackDurationTotal(tracks) : "轻点翻回"}
                              </span>
                              <button
                                type="button"
                                className="ml-back-detail-link"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onOpenDetail("pop-album", album.id);
                                }}
                              >
                                查看完整档案 ›
                              </button>
                            </div>
                          </div>
                        )}
                      </div>
                    </div>

                    {/* Frameless Typography Below Cover */}
                    <div className="ml-slide-info-frameless">
                      <button
                        type="button"
                        className="ml-title-btn ml-today-title-2"
                        onClick={() => onOpenDetail("pop-album", album.id)}
                      >
                        {album.title}
                      </button>
                      <button
                        type="button"
                        className={`ml-artist-trigger ml-today-artist-line ${isGold ? "studio-complete" : ""}`}
                        onClick={() => {
                          if (album.primary_artist_id) {
                            onOpenDetail("pop-artist", album.primary_artist_id);
                          } else {
                            onOpenDetail("pop-album", album.id);
                          }
                        }}
                      >
                        <span>{album.artist_display}</span>
                        <span style={{ opacity: 0.5 }}>›</span>
                      </button>
                      {identityLine && (
                        <div className="ml-today-identity-line">{identityLine}</div>
                      )}
                      {(formatSummary || acquiredYM || digStatus !== "none") && (
                        <div className="ml-today-edition-row">
                          <span className="ml-today-edition-left">{formatSummary}</span>
                          <span className="ml-today-ownership-right">
                            {acquiredYM && <span>入藏 {acquiredYM}</span>}
                            <AudioStatusDot status={digStatus} onToast={onToast} />
                          </span>
                        </div>
                      )}
                      {story && (
                        <div
                          className="ml-today-note-block"
                          onClick={() => onOpenDetail("pop-album", album.id)}
                        >
                          <div className="ml-t-story-2">{story}</div>
                        </div>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </div>

        {/* Pane 1: Frameless 2-Column Artists Grid */}
        <div className="ml-pane" data-pop-view="artists">
          <div className="ml-scroll-page" aria-label="流行艺人列表">
            {sortedArtists.length === 0 ? (
              <div className="ml-empty-stage">
                <div className="ml-empty-rule" />
                <div className="ml-empty-title">暂无艺人档案</div>
              </div>
            ) : (
              <>
                <div className="ml-pop-grid-2">
                  {sortedArtists.slice(0, artistRenderLimit).map((art) => {
                    const artistName = resolveDisplayName(art.display_name, art.canonical_name);
                    const coverUrl = resolvePopArtistCoverUrl(art, allAlbums ?? albums);
                    const countInfo = formatPopArtistCardCount(art);
                    return (
                      <button
                        key={art.artist_id}
                        type="button"
                        className="ml-pop-tile"
                        onClick={() => onOpenDetail("pop-artist", art.artist_id)}
                      >
                        <div className="ml-pop-tile-cover">
                          {coverUrl ? (
                            <img
                              src={toCoverThumbUrl(coverUrl, 300) ?? undefined}
                              alt={artistName}
                              loading="lazy"
                            />
                          ) : (
                            <div className="ml-pop-cover-empty">
                              <span className="ml-serif" style={{ fontSize: 22, fontWeight: 700, opacity: 0.72 }}>
                                {artistName.slice(0, 2)}
                              </span>
                            </div>
                          )}
                        </div>
                        <div
                          className="ml-pop-tile-title"
                          style={countInfo.studioComplete ? { color: "var(--gold)" } : undefined}
                        >
                          {artistName}
                        </div>
                        <div className="ml-pop-tile-meta">
                          <span>{countInfo.text}</span>
                          {countInfo.studioComplete && (
                            <span className="ml-gold-breathe" style={{ color: "var(--gold)" }}>
                              ◎ 全集
                            </span>
                          )}
                        </div>
                      </button>
                    );
                  })}
                </div>
                {sortedArtists.length > artistRenderLimit && (
                  <button
                    type="button"
                    className="ml-md-btn is-quiet"
                    style={{ width: "100%", marginTop: 22 }}
                    onClick={() => setArtistRenderLimit((n) => n + 40)}
                  >
                    展开更多艺人（剩余 {sortedArtists.length - artistRenderLimit}）
                  </button>
                )}
              </>
            )}
          </div>
        </div>

        {/* Pane 2: Decades with Wrapping Anchors, Verdict Box & Palette Sync */}
        <div className="ml-pane" data-pop-view="decades">
          <div ref={decadesScrollRef} className="ml-scroll-page" aria-label="年代浏览">
            {albums.length === 0 ? (
              <div className="ml-empty-stage">
                <div className="ml-empty-rule" />
                <div className="ml-empty-title">暂无年代分组</div>
              </div>
            ) : (
              <>
                {populatedDecades.length > 0 && (
                  <div className="ml-decade-wrap-strip">
                    {populatedDecades.map((d) => (
                      <button
                        key={d.decade}
                        type="button"
                        className={`ml-decade-anchor-btn ${activeDecade === d.decade ? "active" : ""}`}
                        onClick={() => jumpToDecade(d.decade)}
                      >
                        {d.label}
                      </button>
                    ))}
                  </div>
                )}

                {populatedDecades.map((d, secIdx) => {
                  const list = albumsByDecade.map.get(d.decade) ?? [];
                  if (list.length === 0) return null;
                  const visibleCount = getDecadeVisibleCount(d.decade, list.length, decadeLimits);
                  const visibleList = list.slice(0, visibleCount);
                  return (
                    <div
                      key={d.decade}
                      data-decade={d.decade}
                      ref={(el) => {
                        decadeRefs.current[d.decade] = el;
                      }}
                    >
                      <div className={`ml-pop-sec-head ${secIdx === 0 ? "is-first" : ""}`}>
                        <span className="ml-pop-sec-title">{d.label}</span>
                        <span className="ml-pop-sec-count">{list.length} 张</span>
                      </div>
                      <div className="ml-decade-verdict-box">
                        <div className="ml-decade-verdict-title">{d.title}</div>
                        <div className="ml-decade-verdict-text">{d.verdict}</div>
                      </div>
                      <div className="ml-pop-grid-2">
                        {visibleList.map((album) => {
                          const fmt = getAlbumFormatSummary(album);
                          return (
                            <button
                              key={album.id}
                              type="button"
                              className="ml-pop-tile"
                              onClick={() => onOpenDetail("pop-album", album.id)}
                            >
                              <div className="ml-pop-tile-cover">
                                {album.cover_url ? (
                                  <img
                                    src={toCoverThumbUrl(album.cover_url, 300) ?? undefined}
                                    alt={album.title}
                                    loading="lazy"
                                  />
                                ) : (
                                  <div className="ml-pop-cover-empty" style={{ padding: 12 }}>
                                    <div className="ml-serif" style={{ fontSize: 13.5, fontWeight: 680 }}>
                                      {album.title}
                                    </div>
                                  </div>
                                )}
                              </div>
                              <div className="ml-pop-tile-title">{album.title}</div>
                              <div className="ml-pop-tile-sub">
                                {[album.artist_display, album.first_release_year ? String(album.first_release_year) : ""]
                                  .filter(Boolean)
                                  .join(" · ")}
                              </div>
                              {(fmt || getAlbumDigitalStatus(album) !== "none") && (
                                <div className="ml-pop-tile-meta">
                                  <span>{fmt}</span>
                                  <AudioStatusDot status={getAlbumDigitalStatus(album)} onToast={onToast} />
                                </div>
                              )}
                            </button>
                          );
                        })}
                      </div>
                      {list.length > visibleCount && (
                        <button
                          type="button"
                          className="ml-md-btn is-quiet"
                          style={{ width: "100%", marginTop: 18 }}
                          onClick={() =>
                            setDecadeLimits((prev) => expandDecadeLimit(prev, d.decade))
                          }
                        >
                          展开本年代更多（剩余 {list.length - visibleCount} 张）
                        </button>
                      )}
                    </div>
                  );
                })}

                {albumsByDecade.older.length > 0 && (() => {
                  const olderList = albumsByDecade.older;
                  const olderVisible = getDecadeVisibleCount("older", olderList.length, decadeLimits);
                  return (
                    <div>
                      <div className={`ml-pop-sec-head ${populatedDecades.length === 0 ? "is-first" : ""}`}>
                        <span className="ml-pop-sec-title">更早 / 年份未注</span>
                        <span className="ml-pop-sec-count">{olderList.length} 张</span>
                      </div>
                      <div className="ml-pop-grid-2">
                        {olderList.slice(0, olderVisible).map((album) => (
                          <button
                            key={album.id}
                            type="button"
                            className="ml-pop-tile"
                            onClick={() => onOpenDetail("pop-album", album.id)}
                          >
                            <div className="ml-pop-tile-cover">
                              {album.cover_url ? (
                                <img
                                  src={toCoverThumbUrl(album.cover_url, 300) ?? undefined}
                                  alt={album.title}
                                  loading="lazy"
                                />
                              ) : (
                                <div className="ml-pop-cover-empty" style={{ padding: 12 }}>
                                  <div className="ml-serif" style={{ fontSize: 13.5, fontWeight: 680 }}>
                                    {album.title}
                                  </div>
                                </div>
                              )}
                            </div>
                            <div className="ml-pop-tile-title">{album.title}</div>
                            <div className="ml-pop-tile-sub">{album.artist_display}</div>
                          </button>
                        ))}
                      </div>
                      {olderList.length > olderVisible && (
                        <button
                          type="button"
                          className="ml-md-btn is-quiet"
                          style={{ width: "100%", marginTop: 18 }}
                          onClick={() => setDecadeLimits((prev) => expandDecadeLimit(prev, "older"))}
                        >
                          展开更多（剩余 {olderList.length - olderVisible} 张）
                        </button>
                      )}
                    </div>
                  );
                })()}
              </>
            )}
          </div>
        </div>

        {/* Pane 3: Year-Grouped Frameless Recent Collection Grid */}
        <div className="ml-pane" data-pop-view="recent">
          <div className="ml-scroll-page" aria-label="近期翻阅专辑">
            {recentGrouped.length === 0 ? (
              <div className="ml-empty-stage">
                <div className="ml-empty-rule" />
                <div className="ml-empty-title">暂无近期记录</div>
              </div>
            ) : (
              recentGrouped.map(([yr, items], groupIdx) => (
                <div key={yr}>
                  <div className={`ml-pop-sec-head ${groupIdx === 0 ? "is-first" : ""}`}>
                    <span className="ml-pop-sec-title">{yr === "近期" ? "近期" : `${yr} 入藏`}</span>
                    <span className="ml-pop-sec-count">{items.length} 张</span>
                  </div>
                  <div className="ml-pop-grid-2">
                    {items.map(({ album, acqYM }) => (
                      <button
                        key={album.id}
                        type="button"
                        className="ml-pop-tile"
                        onClick={() => onOpenDetail("pop-album", album.id)}
                      >
                        <div className="ml-pop-tile-cover">
                          {album.cover_url ? (
                            <img
                              src={toCoverThumbUrl(album.cover_url, 300) ?? undefined}
                              alt={album.title}
                              loading="lazy"
                            />
                          ) : (
                            <div className="ml-pop-cover-empty" style={{ padding: 12 }}>
                              <div className="ml-serif" style={{ fontSize: 13.5, fontWeight: 680 }}>
                                {album.title}
                              </div>
                            </div>
                          )}
                          {isAlbumPendingRip(album) && (
                            <span className="ml-tile-badge">待抓轨</span>
                          )}
                        </div>
                        <div className="ml-pop-tile-title">{album.title}</div>
                        <div className="ml-pop-tile-sub">{album.artist_display}</div>
                        <div className="ml-pop-tile-meta">
                          <span>
                            {acqYM
                              ? `入藏 ${acqYM}`
                              : album.last_viewed_at
                              ? `翻阅 ${album.last_viewed_at.slice(0, 7).replace("-", ".")}`
                              : album.first_release_year
                              ? String(album.first_release_year)
                              : `${album.copy_count} 藏品`}
                          </span>
                          <AudioStatusDot status={getAlbumDigitalStatus(album)} onToast={onToast} />
                        </div>
                      </button>
                    ))}
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
