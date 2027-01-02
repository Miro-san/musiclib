import { useEffect, useMemo, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Disc3, RotateCw, Sun, Moon } from "lucide-react";
import type {
  ApiPopAlbum,
  ApiPopArtist,
  DataSourceMode,
  MobileTheme,
  NavEntryType,
  PopTabIndex,
} from "../types";
import { DECADE_DATA } from "../palettes";
import { getWindowedIndices } from "../navigation";
import {
  expandDecadeLimit,
  getDecadeVisibleCount,
  groupAlbumsByDecade,
  resolveActiveDecadeFromIntersections,
} from "../decadeWindow";
import { toCoverThumbUrl } from "../../lib/coverThumb";
import { mobileApi } from "../api";

interface PopHallScreenProps {
  mode: DataSourceMode;
  theme: MobileTheme;
  onToggleTheme: () => void;
  activeTab: PopTabIndex;
  onTabChange: (tab: PopTabIndex) => void;
  albums: ApiPopAlbum[];
  artists: ApiPopArtist[];
  currentAlbumIdx: number;
  onCurrentAlbumIdxChange: (idx: number) => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
}

const POP_TABS = ["专辑", "艺人", "年代", "近期"] as const;

export function PopHallScreen({
  mode,
  theme,
  onToggleTheme,
  activeTab,
  onTabChange,
  albums,
  artists,
  currentAlbumIdx,
  onCurrentAlbumIdxChange,
  onOpenDetail,
}: PopHallScreenProps) {
  const [flippedId, setFlippedId] = useState<string | null>(null);
  const [loadedFullAlbums, setLoadedFullAlbums] = useState<Record<string, ApiPopAlbum>>({});
  const [loadingFlipId, setLoadingFlipId] = useState<string | null>(null);
  const [activeDecade, setActiveDecade] = useState<string>(DECADE_DATA[0].decade);
  const [artistRenderLimit, setArtistRenderLimit] = useState(40);
  const [decadeLimits, setDecadeLimits] = useState<Record<string, number>>({});

  const touchStartX = useRef<number | null>(null);
  const decadeLockUntil = useRef<number>(0);
  const decadeRefs = useRef<Record<string, HTMLElement | null>>({});

  const safeIdx = albums.length > 0 ? Math.max(0, Math.min(albums.length - 1, currentAlbumIdx)) : 0;
  const windowedIndices = useMemo(
    () => getWindowedIndices(safeIdx, albums.length, 1),
    [safeIdx, albums.length]
  );

  // Reset flip when changing active slide
  useEffect(() => {
    setFlippedId(null);
  }, [safeIdx]);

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
        // leave empty state gracefully
      } finally {
        setLoadingFlipId(null);
      }
    }
  };

  // Group albums by decade for Pane 2
  const albumsByDecade = useMemo(
    () => groupAlbumsByDecade(albums, DECADE_DATA),
    [albums]
  );

  // IntersectionObserver with 450ms programmatic scroll lock for Decades pane
  useEffect(() => {
    if (activeTab !== 2) return;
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
        }
      },
      { rootMargin: "-20% 0px -65% 0px", threshold: 0.05 }
    );
    for (const d of DECADE_DATA) {
      const el = decadeRefs.current[d.decade];
      if (el) observer.observe(el);
    }
    return () => observer.disconnect();
  }, [activeTab, albums, activeDecade]);

  const jumpToDecade = (decade: string) => {
    decadeLockUntil.current = Date.now() + 450;
    setActiveDecade(decade);
    const el = decadeRefs.current[decade];
    if (el) {
      el.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  };

  const recentAlbums = useMemo(() => {
    return [...albums]
      .sort((a, b) => {
        const ta = a.last_viewed_at ?? "";
        const tb = b.last_viewed_at ?? "";
        if (ta !== tb) return tb.localeCompare(ta);
        return (b.view_count ?? 0) - (a.view_count ?? 0);
      })
      .slice(0, 30);
  }, [albums]);

  const handleStageTouchStart = (e: React.TouchEvent) => {
    touchStartX.current = e.touches[0]?.clientX ?? null;
  };

  const handleStageTouchEnd = (e: React.TouchEvent) => {
    if (touchStartX.current === null || albums.length <= 1) return;
    const dx = (e.changedTouches[0]?.clientX ?? 0) - touchStartX.current;
    touchStartX.current = null;
    if (Math.abs(dx) < 42) return;
    if (dx < 0 && safeIdx < albums.length - 1) {
      onCurrentAlbumIdxChange(safeIdx + 1);
    } else if (dx > 0 && safeIdx > 0) {
      onCurrentAlbumIdxChange(safeIdx - 1);
    }
  };

  return (
    <div className="pb-6">
      {/* Top Bar */}
      <header className="ml-topbar">
        <div>
          <div className="ml-serif text-lg font-semibold">流行唱片馆</div>
          <div className="ml-mono text-[11px] opacity-60">
            {albums.length} 专辑 · {artists.length} 艺人
          </div>
        </div>
        <button
          type="button"
          onClick={onToggleTheme}
          className="ml-glass ml-pill-btn"
          aria-label="切换主题"
        >
          {theme === "day" ? <Moon size={14} /> : <Sun size={14} />}
        </button>
      </header>

      {/* 4-pane Segmented Sub-tabs */}
      <div role="tablist" aria-label="流行馆子视图" className="ml-glass ml-seg-tabs">
        {POP_TABS.map((label, idx) => (
          <button
            key={label}
            type="button"
            role="tab"
            aria-selected={activeTab === idx}
            onClick={() => onTabChange(idx as PopTabIndex)}
            className="ml-seg-tab"
          >
            {label}
          </button>
        ))}
      </div>

      {/* Pane 0: Windowed 3-Slide Immersive Albums Stage */}
      {activeTab === 0 && (
        <section
          aria-label="流行专辑舞台"
          className="px-4 pt-2"
          onTouchStart={handleStageTouchStart}
          onTouchEnd={handleStageTouchEnd}
        >
          {albums.length === 0 ? (
            <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-70">
              当前账本中暂无流行专辑。
            </div>
          ) : (
            <>
              <div className="mb-2 flex items-center justify-between px-1">
                <span className="ml-mono text-xs opacity-60">
                  {safeIdx + 1} / {albums.length}
                </span>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={safeIdx === 0}
                    onClick={() => onCurrentAlbumIdxChange(Math.max(0, safeIdx - 1))}
                    className="ml-glass w-8 h-8 rounded-full flex items-center justify-center disabled:opacity-30"
                    aria-label="上一张专辑"
                  >
                    <ChevronLeft size={16} />
                  </button>
                  <button
                    type="button"
                    disabled={safeIdx >= albums.length - 1}
                    onClick={() => onCurrentAlbumIdxChange(Math.min(albums.length - 1, safeIdx + 1))}
                    className="ml-glass w-8 h-8 rounded-full flex items-center justify-center disabled:opacity-30"
                    aria-label="下一张专辑"
                  >
                    <ChevronRight size={16} />
                  </button>
                </div>
              </div>

              {/* Only render the 3-slide window [current-1, current, current+1] */}
              <div className="relative">
                {windowedIndices.map((idx) => {
                  const album = albums[idx];
                  const isCurrent = idx === safeIdx;
                  if (!isCurrent) {
                    // Pre-warm image in hidden adjacent slide without heavy layout cost
                    return (
                      <div key={album.id} className="sr-only" aria-hidden="true">
                        {album.cover_url && <img src={album.cover_url} alt="" />}
                      </div>
                    );
                  }

                  const detailed = loadedFullAlbums[album.id] ?? album;
                  const tracks = detailed.releases[0]?.tracks ?? [];
                  const primaryRel = detailed.releases[0]?.release;
                  const isFlipped = flippedId === album.id;

                  return (
                    <div key={album.id} className="ml-flip-scene">
                      <div className={`ml-flip-inner ${isFlipped ? "is-flipped" : ""}`}>
                        {/* Front Face */}
                        <div className="ml-flip-face ml-glass-hero p-5 space-y-4">
                          <div
                            onClick={() => onOpenDetail("pop-album", album.id)}
                            role="button"
                            tabIndex={0}
                            onKeyDown={(e) => {
                              if (e.key === "Enter" || e.key === " ") {
                                e.preventDefault();
                                onOpenDetail("pop-album", album.id);
                              }
                            }}
                            className="ml-cover aspect-square w-full max-w-[300px] mx-auto flex items-center justify-center cursor-pointer"
                          >
                            {album.cover_url ? (
                              <img src={album.cover_url} alt={album.title} />
                            ) : (
                              <div className="p-6 text-center space-y-2 opacity-65">
                                <Disc3 size={36} className="mx-auto opacity-50" />
                                <div className="ml-serif text-lg font-medium">{album.title}</div>
                              </div>
                            )}
                          </div>

                          <div className="space-y-1.5 text-center">
                            <h2 className="ml-serif text-xl font-semibold leading-snug">
                              {album.title}
                            </h2>
                            <button
                              type="button"
                              onClick={() => {
                                if (album.primary_artist_id) {
                                  onOpenDetail("pop-artist", album.primary_artist_id);
                                }
                              }}
                              className="text-sm font-medium hover:underline"
                              style={{ color: "var(--accent)" }}
                            >
                              {album.artist_display}
                            </button>
                            <div className="ml-mono text-xs opacity-60 flex items-center justify-center gap-2 flex-wrap">
                              {album.first_release_year && <span>{album.first_release_year}</span>}
                              {primaryRel?.format && <span>· {primaryRel.format}</span>}
                              {primaryRel?.label && <span>· {primaryRel.label}</span>}
                              <span>· {album.copy_count} 藏品</span>
                            </div>
                          </div>

                          <div className="flex items-center gap-2 pt-1">
                            <button
                              type="button"
                              onClick={() => onOpenDetail("pop-album", album.id)}
                              className="flex-1 h-10 rounded-full text-xs font-semibold transition-transform active:scale-95"
                              style={{
                                background: "var(--accent-bg)",
                                color: "var(--accent)",
                                border: "1px solid var(--accent-line)",
                              }}
                            >
                              查看档案与版本
                            </button>
                            <button
                              type="button"
                              onClick={() => handleToggleFlip(album)}
                              className="ml-glass h-10 px-4 rounded-full text-xs font-medium inline-flex items-center gap-1.5"
                            >
                              <RotateCw size={13} />
                              <span>曲目</span>
                            </button>
                          </div>
                        </div>

                        {/* Back Face: Tracklist */}
                        <div className="ml-flip-face ml-flip-back ml-glass-hero p-5 flex flex-col">
                          <div className="flex items-center justify-between pb-3 border-b border-[var(--glass-border)]">
                            <div className="min-w-0">
                              <div className="ml-serif text-base font-semibold truncate">
                                {album.title}
                              </div>
                              <div className="text-xs opacity-60">曲目表</div>
                            </div>
                            <button
                              type="button"
                              onClick={() => setFlippedId(null)}
                              className="ml-glass ml-pill-btn text-xs"
                            >
                              翻回封面
                            </button>
                          </div>

                          <div className="flex-1 overflow-y-auto py-3 space-y-2">
                            {loadingFlipId === album.id ? (
                              <div className="py-10 text-center text-xs opacity-60">
                                正在读取曲目表…
                              </div>
                            ) : tracks.length === 0 ? (
                              <div className="py-10 text-center text-xs opacity-60">
                                该专辑尚未录入曲目表
                              </div>
                            ) : (
                              tracks.map((tr) => (
                                <div
                                  key={`${tr.disc_number}-${tr.track_number}`}
                                  className="flex items-center justify-between gap-3 py-1.5 text-sm border-b border-[var(--glass-border)] last:border-b-0"
                                >
                                  <div className="flex items-baseline gap-2.5 min-w-0">
                                    <span className="ml-mono text-xs opacity-45 w-5 shrink-0">
                                      {String(tr.track_number).padStart(2, "0")}
                                    </span>
                                    <span className="truncate">{tr.title}</span>
                                  </div>
                                  {tr.duration && (
                                    <span className="ml-mono text-xs opacity-50 shrink-0">
                                      {tr.duration}
                                    </span>
                                  )}
                                </div>
                              ))
                            )}
                          </div>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </>
          )}
        </section>
      )}

      {/* Pane 1: Pop Artists 2-column Grid */}
      {activeTab === 1 && (
        <section aria-label="流行艺人列表" className="px-4 pt-1 space-y-3">
          {artists.length === 0 ? (
            <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-70">
              暂无艺人档案。
            </div>
          ) : (
            <>
              <div className="grid grid-cols-2 gap-3">
                {artists.slice(0, artistRenderLimit).map((art) => (
                  <button
                    key={art.artist_id}
                    type="button"
                    onClick={() => onOpenDetail("pop-artist", art.artist_id)}
                    className="ml-glass rounded-[var(--r-lg)] p-3.5 text-left space-y-2.5 active:scale-[0.97] transition-transform"
                  >
                    <div className="ml-cover aspect-square w-full flex items-center justify-center">
                      {art.hero_image_url ? (
                        <img
                          src={toCoverThumbUrl(art.hero_image_url, 300) ?? undefined}
                          alt={art.display_name}
                          loading="lazy"
                        />
                      ) : (
                        <span className="ml-serif text-xl opacity-50">
                          {art.display_name.slice(0, 2)}
                        </span>
                      )}
                    </div>
                    <div className="min-w-0">
                      <div className="font-semibold text-sm truncate">{art.display_name}</div>
                      <div className="ml-mono text-[11px] opacity-60 mt-0.5">
                        {art.badges.studio_owned} 张收录
                        {art.badges.studio_complete ? " · 完集" : ""}
                      </div>
                    </div>
                  </button>
                ))}
              </div>
              {artists.length > artistRenderLimit && (
                <button
                  type="button"
                  onClick={() => setArtistRenderLimit((n) => n + 40)}
                  className="ml-glass w-full py-2.5 rounded-full text-xs font-medium"
                >
                  展开更多艺人（剩余 {artists.length - artistRenderLimit}）
                </button>
              )}
            </>
          )}
        </section>
      )}

      {/* Pane 2: Decades with IntersectionObserver + 450ms Lock */}
      {activeTab === 2 && (
        <section aria-label="年代浏览" className="px-4 pt-1 space-y-4">
          <div className="ml-snap-row -mx-4 px-4 gap-2 sticky top-[62px] z-10 py-1.5">
            {DECADE_DATA.map((d) => {
              const count = albumsByDecade.map.get(d.decade)?.length ?? 0;
              const isAct = activeDecade === d.decade;
              return (
                <button
                  key={d.decade}
                  type="button"
                  onClick={() => jumpToDecade(d.decade)}
                  className="shrink-0 px-3.5 py-1.5 rounded-full text-xs font-medium transition-colors"
                  style={{
                    background: isAct ? "var(--accent-bg)" : "var(--glass-strong)",
                    color: isAct ? "var(--accent)" : "var(--text-2)",
                    border: `1px solid ${isAct ? "var(--accent-line)" : "var(--glass-border)"}`,
                  }}
                >
                  {d.label} ({count})
                </button>
              );
            })}
          </div>

          <div className="space-y-6">
            {DECADE_DATA.map((d) => {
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
                  className="space-y-2.5 scroll-mt-28"
                >
                  <div className="px-1">
                    <div className="ml-serif text-lg font-semibold">{d.label}</div>
                    <div className="text-xs opacity-60">{d.tagline}</div>
                  </div>
                  <div className="grid grid-cols-2 gap-3">
                    {visibleList.map((album) => (
                      <button
                        key={album.id}
                        type="button"
                        onClick={() => onOpenDetail("pop-album", album.id)}
                        className="ml-glass rounded-[var(--r-lg)] p-2.5 text-left space-y-2 active:scale-[0.97] transition-transform"
                      >
                        <div className="ml-cover aspect-square w-full flex items-center justify-center">
                          {album.cover_url ? (
                            <img
                              src={toCoverThumbUrl(album.cover_url, 300) ?? undefined}
                              alt={album.title}
                              loading="lazy"
                            />
                          ) : (
                            <span className="ml-serif text-xs opacity-50 px-2 text-center line-clamp-2">
                              {album.title}
                            </span>
                          )}
                        </div>
                        <div className="min-w-0 px-0.5">
                          <div className="text-xs font-semibold truncate">{album.title}</div>
                          <div className="text-[11px] opacity-60 truncate">
                            {album.artist_display} · {album.first_release_year ?? ""}
                          </div>
                        </div>
                      </button>
                    ))}
                  </div>
                  {list.length > visibleCount && (
                    <button
                      type="button"
                      onClick={() =>
                        setDecadeLimits((prev) => expandDecadeLimit(prev, d.decade))
                      }
                      className="ml-glass w-full py-2 rounded-full text-xs font-medium"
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
                <div className="space-y-2.5">
                  <div className="ml-serif text-base font-semibold px-1">更早 / 年份未注</div>
                  <div className="grid grid-cols-2 gap-3">
                    {olderList.slice(0, olderVisible).map((album) => (
                      <button
                        key={album.id}
                        type="button"
                        onClick={() => onOpenDetail("pop-album", album.id)}
                        className="ml-glass rounded-[var(--r-lg)] p-2.5 text-left space-y-2"
                      >
                        <div className="text-xs font-semibold truncate">{album.title}</div>
                        <div className="text-[11px] opacity-60 truncate">{album.artist_display}</div>
                      </button>
                    ))}
                  </div>
                  {olderList.length > olderVisible && (
                    <button
                      type="button"
                      onClick={() =>
                        setDecadeLimits((prev) => expandDecadeLimit(prev, "older"))
                      }
                      className="ml-glass w-full py-2 rounded-full text-xs font-medium"
                    >
                      展开更多（剩余 {olderList.length - olderVisible} 张）
                    </button>
                  )}
                </div>
              );
            })()}
          </div>
        </section>
      )}

      {/* Pane 3: Recent */}
      {activeTab === 3 && (
        <section aria-label="近期翻阅专辑" className="px-4 pt-1 space-y-2.5">
          {recentAlbums.map((album) => (
            <button
              key={album.id}
              type="button"
              onClick={() => onOpenDetail("pop-album", album.id)}
              className="ml-glass w-full rounded-[var(--r-lg)] p-3 flex items-center gap-3 text-left active:scale-[0.98] transition-transform"
            >
              <div className="ml-cover w-14 h-14 shrink-0 flex items-center justify-center">
                {album.cover_url ? (
                  <img
                    src={toCoverThumbUrl(album.cover_url, 300) ?? undefined}
                    alt={album.title}
                    loading="lazy"
                  />
                ) : (
                  <Disc3 size={18} className="opacity-45" />
                )}
              </div>
              <div className="min-w-0 flex-1">
                <div className="text-sm font-semibold truncate">{album.title}</div>
                <div className="text-xs opacity-65 truncate">{album.artist_display}</div>
                <div className="ml-mono text-[11px] opacity-50 mt-0.5">
                  {album.last_viewed_at
                    ? `最近翻阅 ${album.last_viewed_at.slice(0, 10)}`
                    : `${album.first_release_year ?? "年份未注"} · ${album.copy_count} 藏品`}
                </div>
              </div>
            </button>
          ))}
        </section>
      )}
    </div>
  );
}
