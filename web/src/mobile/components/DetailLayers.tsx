import { useEffect, useRef, useState } from "react";
import {
  ChevronLeft,
  Home,
  ArrowUpRight,
  ChevronDown,
  ChevronUp,
  Scale,
  Disc3,
  Music2,
  Plus,
  Trash2,
  X,
} from "lucide-react";
import type {
  ApiPopAlbum,
  ApiPopArtist,
  ClassicalComposerWorksResponse,
  ClassicalPerformerDetailResponse,
  ClassicalRecording,
  ClassicalRecordingRelease,
  ClassicalWorkDetailResponse,
  DataSourceMode,
  MobileTrackLyricsDTO,
  NavEntry,
  NavEntryType,
} from "../types";
import { mobileApi } from "../api";
import { ERA_LABELS, ROLE_LABELS } from "../palettes";
import { formatCatalogueCode, stripMobileLrcTimestamps } from "../navigation";

interface DetailLayerProps {
  mode: DataSourceMode;
  galleryWritable: boolean;
  entry: NavEntry;
  stackDepth: number;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string, currentScrollY?: number) => void;
  onToast: (msg: string) => void;
}

interface DockJump {
  label: string;
  onClick: () => void;
}

function DetailFloatingDock({
  stackDepth,
  onPop,
  onClearAll,
  jump,
}: {
  stackDepth: number;
  onPop: () => void;
  onClearAll: () => void;
  jump?: DockJump | null;
}) {
  return (
    <div className="ml-detail-dock" role="navigation" aria-label="详情底栏">
      <button
        type="button"
        onClick={onPop}
        className="ml-detail-dock-btn"
        aria-label="返回上一层"
      >
        <ChevronLeft size={17} />
        <span>返回{stackDepth > 1 ? ` (${stackDepth - 1})` : ""}</span>
      </button>

      <button
        type="button"
        onClick={onClearAll}
        className="ml-detail-dock-btn"
        aria-label="退出详情回到主馆"
        title="回到主馆"
      >
        <Home size={16} />
      </button>

      {jump ? (
        <button
          type="button"
          onClick={jump.onClick}
          className="ml-detail-dock-btn ml-detail-dock-primary"
        >
          <span className="truncate">{jump.label}</span>
          <ArrowUpRight size={14} className="shrink-0" />
        </button>
      ) : (
        <div className="flex-1 text-right pr-3 text-[11px] opacity-45 ml-mono">
          层 {stackDepth}
        </div>
      )}
    </div>
  );
}

function B2StatusDot({
  verified,
  hasFiles,
}: {
  verified: boolean;
  hasFiles: boolean;
}) {
  const color = verified
    ? "var(--arch-ok)"
    : hasFiles
    ? "var(--gold)"
    : "var(--text-3)";
  const label = verified ? "数字已核验" : hasFiles ? "已抓轨未核验" : "仅实体记录";
  return (
    <span className="inline-flex items-center gap-1.5 text-[11px] opacity-75">
      <span
        className="inline-block w-2 h-2 rounded-full shrink-0"
        style={{ background: color }}
      />
      <span>{label}</span>
    </span>
  );
}

export function DetailLayer({
  mode,
  galleryWritable,
  entry,
  stackDepth,
  onPop,
  onClearAll,
  onPush,
  onToast,
}: DetailLayerProps) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const edgeTouchRef = useRef<{ x: number; y: number } | null>(null);

  // Restore scroll position when returning via Pop-to-Existing
  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = entry.scrollY ?? 0;
    }
  }, [entry.navId, entry.scrollY]);

  const handleEdgeTouchStart = (e: React.TouchEvent) => {
    const t = e.touches[0];
    if (t && t.clientX <= 26) {
      edgeTouchRef.current = { x: t.clientX, y: t.clientY };
    } else {
      edgeTouchRef.current = null;
    }
  };

  const handleEdgeTouchEnd = (e: React.TouchEvent) => {
    const start = edgeTouchRef.current;
    edgeTouchRef.current = null;
    if (!start) return;
    const t = e.changedTouches[0];
    if (!t) return;
    const dx = t.clientX - start.x;
    const dy = Math.abs(t.clientY - start.y);
    if (dx > 64 && dy < 80) {
      onPop();
    }
  };

  const pushWithScroll = (type: NavEntryType, id: string) => {
    onPush(type, id, scrollRef.current?.scrollTop ?? 0);
  };

  return (
    <div
      ref={scrollRef}
      className="ml-detail-overlay"
      onTouchStart={handleEdgeTouchStart}
      onTouchEnd={handleEdgeTouchEnd}
    >
      <div className="ml-detail-inner">
        {entry.type === "pop-album" && (
          <PopAlbumDetailView
            mode={mode}
            albumId={entry.id}
            stackDepth={stackDepth}
            onPop={onPop}
            onClearAll={onClearAll}
            onPush={pushWithScroll}
          />
        )}
        {entry.type === "pop-artist" && (
          <PopArtistDetailView
            mode={mode}
            galleryWritable={galleryWritable}
            artistId={entry.id}
            stackDepth={stackDepth}
            onPop={onPop}
            onClearAll={onClearAll}
            onPush={pushWithScroll}
            onToast={onToast}
          />
        )}
        {entry.type === "classical-work" && (
          <ClassicalWorkDetailView
            mode={mode}
            workId={entry.id}
            stackDepth={stackDepth}
            onPop={onPop}
            onClearAll={onClearAll}
            onPush={pushWithScroll}
          />
        )}
        {entry.type === "classical-composer" && (
          <ClassicalComposerDetailView
            mode={mode}
            composerId={entry.id}
            stackDepth={stackDepth}
            onPop={onPop}
            onClearAll={onClearAll}
            onPush={pushWithScroll}
          />
        )}
        {entry.type === "classical-performer" && (
          <ClassicalPerformerDetailView
            mode={mode}
            performerKey={entry.id}
            stackDepth={stackDepth}
            onPop={onPop}
            onClearAll={onClearAll}
            onPush={pushWithScroll}
          />
        )}
      </div>
    </div>
  );
}

// ── 1) Pop Album Detail ─────────────────────────────────────────────────────

function PopAlbumDetailView({
  mode,
  albumId,
  stackDepth,
  onPop,
  onClearAll,
  onPush,
}: {
  mode: DataSourceMode;
  albumId: string;
  stackDepth: number;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
}) {
  const [album, setAlbum] = useState<ApiPopAlbum | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selectedRelIdx, setSelectedRelIdx] = useState(0);
  const [activeLyrics, setActiveLyrics] = useState<{
    key: string;
    data: MobileTrackLyricsDTO | null;
    loading: boolean;
  } | null>(null);
  const lyricsReqSeqRef = useRef(0);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      lyricsReqSeqRef.current += 1;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    lyricsReqSeqRef.current += 1;
    setError(null);
    setAlbum(null);
    setSelectedRelIdx(0);
    setActiveLyrics(null);

    mobileApi
      .getPopAlbum(mode, albumId)
      .then((res) => {
        if (!cancelled) {
          setAlbum(res);
          mobileApi.recordPopView(mode, res.id);
        }
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      });
    return () => {
      cancelled = true;
    };
  }, [mode, albumId]);

  const activeRel = album?.releases[selectedRelIdx] ?? album?.releases[0] ?? null;

  const handleToggleLyrics = async (releaseId: string, disc: number, track: number) => {
    const key = `${releaseId}-${disc}-${track}`;
    if (activeLyrics?.key === key) {
      lyricsReqSeqRef.current += 1;
      setActiveLyrics(null);
      return;
    }
    const seq = ++lyricsReqSeqRef.current;
    setActiveLyrics({ key, data: null, loading: true });
    const lyr = await mobileApi.getTrackLyrics(mode, releaseId, disc, track);
    if (!mountedRef.current || lyricsReqSeqRef.current !== seq) return;
    setActiveLyrics({ key, data: lyr, loading: false });
  };

  return (
    <>
      {error && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-6 text-center text-sm opacity-75">
          加载失败：{error}
        </div>
      )}
      {!error && !album && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-65">
          正在读取专辑档案…
        </div>
      )}
      {album && (
        <div className="space-y-5">
          <div className="ml-glass-hero rounded-[var(--r-lg)] p-5 space-y-4">
            <div className="ml-cover aspect-square w-56 mx-auto flex items-center justify-center">
              {album.cover_url ? (
                <img src={album.cover_url} alt={album.title} />
              ) : (
                <Disc3 size={42} className="opacity-45" />
              )}
            </div>
            <div className="text-center space-y-1">
              <h1 className="ml-serif text-2xl font-semibold">{album.title}</h1>
              <div className="text-sm font-medium" style={{ color: "var(--accent)" }}>
                {album.artist_display}
              </div>
              <div className="ml-mono text-xs opacity-60">
                {album.first_release_year ?? "年份未注"} · {album.release_count} 发行版 ·{" "}
                {album.copy_count} 藏品
              </div>
            </div>
          </div>

          {/* Edition switcher if multiple releases */}
          {album.releases.length > 1 && (
            <div className="ml-snap-row -mx-4 px-4 gap-2">
              {album.releases.map((r, idx) => (
                <button
                  key={r.release.id}
                  type="button"
                  onClick={() => setSelectedRelIdx(idx)}
                  className="shrink-0 px-3.5 py-1.5 rounded-full text-xs font-medium"
                  style={{
                    background: idx === selectedRelIdx ? "var(--accent-bg)" : "var(--glass)",
                    color: idx === selectedRelIdx ? "var(--accent)" : "var(--text-2)",
                    border: `1px solid ${idx === selectedRelIdx ? "var(--accent-line)" : "var(--glass-border)"}`,
                  }}
                >
                  {r.release.format || "版本"} · {r.release.label || r.release.release_year || idx + 1}
                </button>
              ))}
            </div>
          )}

          {/* Edition Metadata & Copies */}
          {activeRel && (
            <div className="ml-glass rounded-[var(--r-lg)] p-4 space-y-3">
              <div className="text-xs font-semibold opacity-65">版本与实体馆藏</div>
              <div className="grid grid-cols-2 gap-2 text-xs">
                <div>
                  <span className="opacity-50">厂牌：</span>
                  <span>{activeRel.release.label || "—"}</span>
                </div>
                <div>
                  <span className="opacity-50">编号：</span>
                  <span className="ml-mono">{activeRel.release.catalog_number || "—"}</span>
                </div>
                <div>
                  <span className="opacity-50">介质：</span>
                  <span>{activeRel.release.format || "—"}</span>
                </div>
                <div>
                  <span className="opacity-50">国家/年份：</span>
                  <span>
                    {activeRel.release.country || "—"} · {activeRel.release.release_year ?? "—"}
                  </span>
                </div>
              </div>

              {activeRel.copies.length > 0 && (
                <div className="pt-2 border-t border-[var(--glass-border)] space-y-2">
                  {activeRel.copies.map((c) => {
                    const st = c.asset_status;
                    return (
                      <div
                        key={c.item.id}
                        className="rounded-[var(--r-md)] p-2.5 bg-[var(--glass)] flex items-center justify-between gap-2 text-xs"
                      >
                        <div className="space-y-0.5 min-w-0">
                          <div className="font-medium">
                            {c.item.kind === "physical" ? "实体" : "数字"}
                            {c.item.shelf_location ? ` · 柜位 ${c.item.shelf_location}` : ""}
                            {c.item.condition ? ` · ${c.item.condition}` : ""}
                          </div>
                          {c.item.notes && (
                            <div className="text-[11px] opacity-65 truncate">{c.item.notes}</div>
                          )}
                        </div>
                        <B2StatusDot
                          verified={st.consistency_verified}
                          hasFiles={st.file_set_count > 0}
                        />
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {/* Tracklist + Lyrics */}
          {activeRel && activeRel.tracks.length > 0 && (
            <div className="ml-glass rounded-[var(--r-lg)] p-4 space-y-2">
              <div className="text-xs font-semibold opacity-65 mb-2">曲目表</div>
              {activeRel.tracks.map((tr) => {
                const lyrKey = `${activeRel.release.id}-${tr.disc_number}-${tr.track_number}`;
                const isOpen = activeLyrics?.key === lyrKey;
                return (
                  <div
                    key={lyrKey}
                    className="border-b border-[var(--glass-border)] last:border-b-0 py-1.5"
                  >
                    <div className="flex items-center justify-between gap-2 text-sm">
                      <div className="flex items-baseline gap-2.5 min-w-0">
                        <span className="ml-mono text-xs opacity-45 w-5 shrink-0">
                          {String(tr.track_number).padStart(2, "0")}
                        </span>
                        <span className="truncate">{tr.title}</span>
                      </div>
                      <div className="flex items-center gap-2 shrink-0">
                        {tr.has_lyrics && (
                          <button
                            type="button"
                            onClick={() =>
                              handleToggleLyrics(activeRel.release.id, tr.disc_number, tr.track_number)
                            }
                            className="text-[11px] px-2 py-0.5 rounded-full"
                            style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                          >
                            {isOpen ? "收起词" : "歌词"}
                          </button>
                        )}
                        {tr.duration && (
                          <span className="ml-mono text-xs opacity-50">{tr.duration}</span>
                        )}
                      </div>
                    </div>
                    {isOpen && (
                      <div className="mt-2 p-3 rounded-[var(--r-md)] bg-[var(--glass)] text-xs whitespace-pre-line leading-relaxed opacity-85">
                        {(() => {
                          if (activeLyrics.loading) return "读取歌词中…";
                          const body =
                            activeLyrics.data?.plain_text?.trim() ||
                            (activeLyrics.data?.synced_lrc
                              ? stripMobileLrcTimestamps(activeLyrics.data.synced_lrc)
                              : "");
                          const translations = activeLyrics.data?.translations ?? [];
                          if (!body && translations.length === 0) {
                            return "暂无可用歌词";
                          }
                          return (
                            <div className="space-y-3">
                              {body && <div>{body}</div>}
                              {translations.map((trItem, tIdx) => {
                                const tBody =
                                  trItem.plain_text?.trim() ||
                                  (trItem.synced_lrc
                                    ? stripMobileLrcTimestamps(trItem.synced_lrc)
                                    : "");
                                if (!tBody) return null;
                                return (
                                  <div
                                    key={trItem.id ?? `${trItem.target_lang}-${tIdx}`}
                                    className="pt-2 border-t border-[var(--glass-border)] space-y-1"
                                  >
                                    <div className="ml-mono text-[10px] opacity-55">
                                      译文 · {trItem.target_lang}
                                    </div>
                                    <div>{tBody}</div>
                                  </div>
                                );
                              })}
                            </div>
                          );
                        })()}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* Liner notes & credits */}
          {(album.archive.liner_notes || album.archive.credits.length > 0) && (
            <div className="ml-glass rounded-[var(--r-lg)] p-4 space-y-2.5 text-xs leading-relaxed">
              <div className="font-semibold opacity-65">唱片内页与演职员</div>
              {album.archive.liner_notes && (
                <p className="opacity-85">{album.archive.liner_notes}</p>
              )}
              {album.archive.credits.map((cr, idx) => (
                <div key={idx} className="flex justify-between gap-3">
                  <span className="opacity-55 shrink-0">{cr.role}</span>
                  <span className="text-right">{cr.value}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      <DetailFloatingDock
        stackDepth={stackDepth}
        onPop={onPop}
        onClearAll={onClearAll}
        jump={
          album?.primary_artist_id
            ? {
                label: `艺人 · ${album.artist_display}`,
                onClick: () => onPush("pop-artist", album.primary_artist_id!),
              }
            : null
        }
      />
    </>
  );
}

// ── 2) Pop Artist Detail ────────────────────────────────────────────────────

function PopArtistDetailView({
  mode,
  galleryWritable,
  artistId,
  stackDepth,
  onPop,
  onClearAll,
  onPush,
  onToast,
}: {
  mode: DataSourceMode;
  galleryWritable: boolean;
  artistId: string;
  stackDepth: number;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
  onToast: (msg: string) => void;
}) {
  const [artist, setArtist] = useState<ApiPopArtist | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [wishTitle, setWishTitle] = useState("");
  const [wishYear, setWishYear] = useState("");
  const [wishBusy, setWishBusy] = useState(false);
  const artistReqSeqRef = useRef(0);
  const artistMountedRef = useRef(true);

  useEffect(() => {
    artistMountedRef.current = true;
    return () => {
      artistMountedRef.current = false;
      artistReqSeqRef.current += 1;
    };
  }, []);

  const loadArtist = () => {
    const seq = ++artistReqSeqRef.current;
    mobileApi
      .getPopArtist(mode, artistId)
      .then((res) => {
        if (!artistMountedRef.current || artistReqSeqRef.current !== seq) return;
        setArtist(res);
      })
      .catch((err) => {
        if (!artistMountedRef.current || artistReqSeqRef.current !== seq) return;
        setError(err instanceof Error ? err.message : String(err));
      });
  };

  useEffect(() => {
    setArtist(null);
    setError(null);
    loadArtist();
  }, [mode, artistId]);

  const handleAddWishlist = async () => {
    if (!artist || !wishTitle.trim()) return;
    if (!galleryWritable) {
      onToast("当前服务器为只读模式（需 --gallery-state 启用愿望单写入）");
      return;
    }
    setWishBusy(true);
    try {
      const y = parseInt(wishYear, 10);
      await mobileApi.upsertWishlist(mode, {
        artist_id: artist.artist_id,
        work_title: wishTitle.trim(),
        release_year: Number.isNaN(y) ? null : y,
        release_type: "studio",
      });
      setWishTitle("");
      setWishYear("");
      onToast("已加入愿望单");
      loadArtist();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "写入失败");
    } finally {
      setWishBusy(false);
    }
  };

  const handleDeleteWishlist = async (id: string) => {
    if (!galleryWritable) {
      onToast("当前服务器为只读模式");
      return;
    }
    try {
      await mobileApi.deleteWishlist(mode, id);
      onToast("已移出愿望单");
      loadArtist();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "删除失败");
    }
  };

  return (
    <>
      {error && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-6 text-center text-sm opacity-75">
          加载失败：{error}
        </div>
      )}
      {!error && !artist && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-65">
          正在读取艺人档案…
        </div>
      )}
      {artist && (
        <div className="space-y-5">
          <div className="ml-glass-hero rounded-[var(--r-lg)] p-5 space-y-3">
            <h1 className="ml-serif text-2xl font-semibold">{artist.display_name}</h1>
            {artist.canonical_name !== artist.display_name && (
              <div className="text-xs opacity-55">{artist.canonical_name}</div>
            )}
            {artist.bio_short && (
              <p className="text-xs leading-relaxed opacity-80">{artist.bio_short}</p>
            )}
            <div className="flex flex-wrap gap-2 pt-1">
              <span
                className="ml-mono text-[11px] px-2.5 py-1 rounded-full"
                style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
              >
                录音室 {artist.badges.studio_owned}/{artist.badges.studio_total || artist.badges.studio_owned}
              </span>
              <span className="ml-glass ml-mono text-[11px] px-2.5 py-1 rounded-full">
                黑胶 {artist.badges.vinyl_owned}/{artist.badges.vinyl_total}
              </span>
              {artist.badges.lossless_verified && (
                <span
                  className="ml-mono text-[11px] px-2.5 py-1 rounded-full"
                  style={{ background: "rgba(38,97,70,0.16)", color: "var(--arch-ok)" }}
                >
                  无损已核验
                </span>
              )}
            </div>
          </div>

          <div className="ml-glass rounded-[var(--r-lg)] p-4 space-y-2.5">
            <div className="text-xs font-semibold opacity-65">馆藏作品 ({artist.works.length})</div>
            {artist.works.map((w) => (
              <button
                key={w.work_id}
                type="button"
                onClick={() => onPush("pop-album", w.work_id)}
                className="w-full rounded-[var(--r-md)] p-2.5 bg-[var(--glass)] flex items-center justify-between gap-2 text-left"
              >
                <div className="min-w-0">
                  <div className="text-sm font-medium truncate">{w.title}</div>
                  <div className="ml-mono text-[11px] opacity-55">
                    {w.first_release_year ?? "年份未注"}
                    {w.has_vinyl_copy ? " · LP" : ""}
                    {w.lossless_verified ? " · 无损" : ""}
                  </div>
                </div>
                <ArrowUpRight size={15} className="opacity-50 shrink-0" />
              </button>
            ))}
          </div>

          {/* Wishlist */}
          <div className="ml-glass rounded-[var(--r-lg)] p-4 space-y-3">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold opacity-65">
                待收愿望单 ({artist.wishlist.length})
              </span>
              {!galleryWritable && (
                <span className="text-[10px] opacity-45">只读模式</span>
              )}
            </div>

            {artist.wishlist.map((w) => (
              <div
                key={w.id}
                className="rounded-[var(--r-md)] p-2.5 bg-[var(--glass)] flex items-center justify-between gap-2 text-xs"
              >
                <div className="min-w-0">
                  <div className="font-medium truncate">
                    {w.work_title} {w.release_year ? `(${w.release_year})` : ""}
                  </div>
                  {w.note && <div className="opacity-60 truncate">{w.note}</div>}
                </div>
                {galleryWritable && (
                  <button
                    type="button"
                    onClick={() => handleDeleteWishlist(w.id)}
                    aria-label="移出愿望单"
                    className="p-1 opacity-60 hover:opacity-100"
                  >
                    <Trash2 size={14} />
                  </button>
                )}
              </div>
            ))}

            {galleryWritable && (
              <div className="flex gap-2 pt-1">
                <input
                  type="text"
                  value={wishTitle}
                  onChange={(e) => setWishTitle(e.target.value)}
                  placeholder="想收的专辑名"
                  className="ml-glass flex-1 rounded-full px-3 py-1.5 text-xs bg-transparent outline-none"
                />
                <input
                  type="text"
                  value={wishYear}
                  onChange={(e) => setWishYear(e.target.value)}
                  placeholder="年份"
                  className="ml-glass w-16 rounded-full px-2.5 py-1.5 text-xs bg-transparent outline-none"
                />
                <button
                  type="button"
                  disabled={wishBusy || !wishTitle.trim()}
                  onClick={handleAddWishlist}
                  className="px-3 rounded-full text-xs font-medium inline-flex items-center gap-1 disabled:opacity-40"
                  style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                >
                  <Plus size={13} />
                </button>
              </div>
            )}
          </div>
        </div>
      )}

      <DetailFloatingDock
        stackDepth={stackDepth}
        onPop={onPop}
        onClearAll={onClearAll}
      />
    </>
  );
}

// ── 3) Classical Work Detail (Accordion + Compare Sheet + Release Sheet) ────

function ClassicalWorkDetailView({
  mode,
  workId,
  stackDepth,
  onPop,
  onClearAll,
  onPush,
}: {
  mode: DataSourceMode;
  workId: string;
  stackDepth: number;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
}) {
  const [data, setData] = useState<ClassicalWorkDetailResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [expandedRecId, setExpandedRecId] = useState<string | null>(null);
  const [compareOpen, setCompareOpen] = useState(false);
  const [activeRelease, setActiveRelease] = useState<ClassicalRecordingRelease | null>(null);

  useEffect(() => {
    let cancelled = false;
    setData(null);
    setError(null);
    setExpandedRecId(null);
    mobileApi
      .getClassicalWork(mode, workId)
      .then((res) => {
        if (!cancelled) {
          setData(res);
          if (res.recordings.length > 0) {
            setExpandedRecId(res.recordings[0].recording_id);
          }
        }
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      });
    return () => {
      cancelled = true;
    };
  }, [mode, workId]);

  const cat = data
    ? formatCatalogueCode(data.work.catalogue_system, data.work.catalogue_number)
    : "";

  const recordingDigitalStatus = (rec: ClassicalRecording) => {
    const allCopies = rec.releases.flatMap((rel) =>
      rel.items.flatMap((it) => it.digital_copies)
    );
    const verified = allCopies.some((dc) => dc.verify_status === "verified");
    return { verified, hasFiles: allCopies.length > 0 };
  };

  return (
    <>
      {error && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-6 text-center text-sm opacity-75">
          加载失败：{error}
        </div>
      )}
      {!error && !data && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-65">
          正在读取古典作品与录音版本…
        </div>
      )}
      {data && (
        <div className="space-y-4">
          <div className="ml-glass-hero rounded-[var(--r-lg)] p-5 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <span
                className="ml-mono text-[11px] px-2.5 py-0.5 rounded-full"
                style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
              >
                {cat || "古典作品"}
              </span>
              {data.recordings.length >= 2 && (
                <button
                  type="button"
                  onClick={() => setCompareOpen(true)}
                  className="ml-glass ml-pill-btn text-xs"
                >
                  <Scale size={13} />
                  <span>版本对比</span>
                </button>
              )}
            </div>
            <h1 className="ml-serif text-2xl font-semibold leading-snug">{data.work.title}</h1>
            {data.work.original_title && (
              <div className="text-xs italic opacity-60">{data.work.original_title}</div>
            )}
            <div className="text-xs opacity-70 flex flex-wrap gap-2 pt-1">
              <span>{data.work.composer_display_name}</span>
              {data.work.key_signature && <span>· {data.work.key_signature}</span>}
              {data.work.composition_year_text && <span>· {data.work.composition_year_text}</span>}
              <span className="ml-mono">· {data.recordings.length} 录音</span>
            </div>
          </div>

          {/* Recordings Accordion */}
          <div className="space-y-2.5">
            {data.recordings.map((rec) => {
              const isOpen = expandedRecId === rec.recording_id;
              const b2 = recordingDigitalStatus(rec);
              return (
                <div key={rec.recording_id} className="ml-glass rounded-[var(--r-lg)] overflow-hidden">
                  <button
                    type="button"
                    onClick={() =>
                      setExpandedRecId(isOpen ? null : rec.recording_id)
                    }
                    className="w-full p-4 text-left flex items-start justify-between gap-3"
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="text-sm font-semibold leading-snug">
                        {rec.performers.map((p) => p.name).join(" · ") || "未署名演奏"}
                      </div>
                      <div className="ml-mono text-[11px] opacity-60 flex flex-wrap gap-2">
                        <span>{rec.recording_year_start ?? rec.recording_date_text ?? "年份未注"}</span>
                        <span>· {rec.audio_channel.toUpperCase()}</span>
                        {rec.is_live && <span>· 现场</span>}
                        {rec.is_excerpt && <span>· 节选</span>}
                      </div>
                      <B2StatusDot verified={b2.verified} hasFiles={b2.hasFiles} />
                    </div>
                    {isOpen ? <ChevronUp size={16} className="opacity-50 mt-1" /> : <ChevronDown size={16} className="opacity-50 mt-1" />}
                  </button>

                  {isOpen && (
                    <div className="px-4 pb-4 pt-1 border-t border-[var(--glass-border)] space-y-3 text-xs">
                      {rec.recording_venue && (
                        <div className="opacity-70">录音地点：{rec.recording_venue}</div>
                      )}
                      {rec.personal_note && (
                        <p className="opacity-85 leading-relaxed">{rec.personal_note}</p>
                      )}

                      {/* Clickable performer chips */}
                      <div className="flex flex-wrap gap-1.5">
                        {rec.performers.map((p, idx) => {
                          const key = p.artist_id ?? `name:${p.name.toLowerCase()}`;
                          return (
                            <button
                              key={`${key}-${idx}`}
                              type="button"
                              onClick={() => onPush("classical-performer", key)}
                              className="px-2.5 py-1 rounded-full text-[11px] font-medium"
                              style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                            >
                              {ROLE_LABELS[p.role] ?? p.role} · {p.name}
                            </button>
                          );
                        })}
                      </div>

                      {/* Releases carrying this recording */}
                      <div className="space-y-1.5">
                        <div className="opacity-55 font-medium">载体发行版 ({rec.releases.length})</div>
                        {rec.releases.map((rel) => (
                          <button
                            key={rel.release_id}
                            type="button"
                            onClick={() => setActiveRelease(rel)}
                            className="w-full rounded-[var(--r-md)] p-2.5 bg-[var(--glass)] flex items-center justify-between gap-2 text-left"
                          >
                            <div className="min-w-0">
                              <div className="font-medium truncate">{rel.title}</div>
                              <div className="ml-mono text-[11px] opacity-60 truncate">
                                {rel.label ?? "—"} {rel.catalog_number ?? ""} · {rel.format ?? ""}
                                {rel.is_box_set ? " · 盒装" : ""}
                              </div>
                            </div>
                            <ArrowUpRight size={14} className="opacity-50 shrink-0" />
                          </button>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}

      {/* Compare Sheet */}
      {compareOpen && data && (
        <div className="ml-sheet-backdrop" onClick={() => setCompareOpen(false)}>
          <div className="ml-sheet-panel space-y-3" onClick={(e) => e.stopPropagation()}>
            <div className="flex items-center justify-between">
              <div className="ml-serif text-base font-semibold">录音版本横向对比</div>
              <button type="button" onClick={() => setCompareOpen(false)} aria-label="关闭对比">
                <X size={18} />
              </button>
            </div>
            <div className="space-y-2.5">
              {data.recordings.map((rec) => (
                <div key={rec.recording_id} className="ml-glass rounded-[var(--r-md)] p-3 space-y-1 text-xs">
                  <div className="font-semibold">
                    {rec.performers.map((p) => p.name).join(" · ")}
                  </div>
                  <div className="ml-mono opacity-65">
                    {rec.recording_date_text ?? rec.recording_year_start ?? "—"} ·{" "}
                    {rec.audio_channel.toUpperCase()} {rec.is_live ? "· LIVE" : ""}
                  </div>
                  {rec.recording_venue && <div className="opacity-65">{rec.recording_venue}</div>}
                  {rec.personal_note && <div className="opacity-85 pt-1">{rec.personal_note}</div>}
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* Release Detail Sheet */}
      {activeRelease && (
        <div className="ml-sheet-backdrop" onClick={() => setActiveRelease(null)}>
          <div className="ml-sheet-panel space-y-3" onClick={(e) => e.stopPropagation()}>
            <div className="flex items-center justify-between">
              <div className="ml-serif text-base font-semibold">发行版与藏品详情</div>
              <button type="button" onClick={() => setActiveRelease(null)} aria-label="关闭发行版详情">
                <X size={18} />
              </button>
            </div>
            <div className="text-sm font-semibold">{activeRelease.title}</div>
            <div className="grid grid-cols-2 gap-2 text-xs opacity-80">
              <div>厂牌：{activeRelease.label ?? "—"}</div>
              <div className="ml-mono">编号：{activeRelease.catalog_number ?? "—"}</div>
              <div>年份：{activeRelease.release_year ?? "—"}</div>
              <div>介质：{activeRelease.format ?? "—"}</div>
              {activeRelease.is_box_set && (
                <div>盒装：{activeRelease.disc_count ?? "?"} 碟</div>
              )}
              {activeRelease.disc_start && (
                <div className="ml-mono">
                  位置：Disc {activeRelease.disc_start}
                  {activeRelease.track_start ? ` Tr.${activeRelease.track_start}` : ""}
                </div>
              )}
            </div>
            <div className="space-y-2 pt-2 border-t border-[var(--glass-border)]">
              {activeRelease.items.map((it) => (
                <div key={it.id} className="ml-glass rounded-[var(--r-md)] p-2.5 text-xs space-y-1">
                  <div className="font-medium">
                    {it.kind === "physical" ? "实体" : "数字"}
                    {it.shelf_location ? ` · 柜位 ${it.shelf_location}` : ""}
                    {it.condition ? ` · ${it.condition}` : ""}
                  </div>
                  {it.notes && <div className="opacity-70">{it.notes}</div>}
                  {it.digital_copies.length > 0 && (
                    <div className="ml-mono text-[11px] opacity-75">
                      数字副本：{it.digital_copies.map((d) => `${d.format_summary ?? d.provenance} (${d.verify_status})`).join(" / ")}
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      <DetailFloatingDock
        stackDepth={stackDepth}
        onPop={onPop}
        onClearAll={onClearAll}
        jump={
          data
            ? {
                label: `作曲家 · ${data.work.composer_display_name}`,
                onClick: () => onPush("classical-composer", data.work.composer_artist_id),
              }
            : null
        }
      />
    </>
  );
}

// ── 4) Classical Composer Detail ────────────────────────────────────────────

function ClassicalComposerDetailView({
  mode,
  composerId,
  stackDepth,
  onPop,
  onClearAll,
  onPush,
}: {
  mode: DataSourceMode;
  composerId: string;
  stackDepth: number;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
}) {
  const [data, setData] = useState<ClassicalComposerWorksResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setData(null);
    setError(null);
    mobileApi
      .getClassicalComposerWorks(mode, composerId)
      .then((res) => {
        if (!cancelled) setData(res);
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      });
    return () => {
      cancelled = true;
    };
  }, [mode, composerId]);

  return (
    <>
      {error && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-6 text-center text-sm opacity-75">
          加载失败：{error}
        </div>
      )}
      {!error && !data && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-65">
          正在读取作曲家作品目录…
        </div>
      )}
      {data && (
        <div className="space-y-4">
          <div className="ml-glass-hero rounded-[var(--r-lg)] p-5 space-y-1.5">
            <div className="text-xs opacity-60">
              {data.composer.era ? ERA_LABELS[data.composer.era] ?? data.composer.era : "古典作曲家"}
              {data.composer.birth_year
                ? ` · ${data.composer.birth_year}–${data.composer.death_year ?? ""}`
                : ""}
            </div>
            <h1 className="ml-serif text-2xl font-semibold">{data.composer.display_name}</h1>
            <div className="text-xs opacity-55">{data.composer.canonical_name}</div>
          </div>

          <div className="space-y-2">
            {data.works.map((w) => {
              const cat = formatCatalogueCode(w.catalogue_system, w.catalogue_number);
              return (
                <button
                  key={w.work_id}
                  type="button"
                  onClick={() => onPush("classical-work", w.work_id)}
                  className="ml-glass w-full rounded-[var(--r-lg)] p-3.5 text-left flex items-center justify-between gap-3"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="ml-serif text-sm font-semibold truncate">{w.title}</div>
                    {w.original_title && (
                      <div className="text-[11px] italic opacity-55 truncate">
                        {w.original_title}
                      </div>
                    )}
                    <div className="ml-mono text-[11px] opacity-60">
                      {cat || "作品"} {w.key_signature ? `· ${w.key_signature}` : ""}
                    </div>
                  </div>
                  <span
                    className="ml-mono text-xs px-2.5 py-1 rounded-full shrink-0"
                    style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                  >
                    {w.recording_count} 版
                  </span>
                </button>
              );
            })}
          </div>
        </div>
      )}

      <DetailFloatingDock stackDepth={stackDepth} onPop={onPop} onClearAll={onClearAll} />
    </>
  );
}

// ── 5) Classical Performer Detail ───────────────────────────────────────────

function ClassicalPerformerDetailView({
  mode,
  performerKey,
  stackDepth,
  onPop,
  onClearAll,
  onPush,
}: {
  mode: DataSourceMode;
  performerKey: string;
  stackDepth: number;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
}) {
  const [data, setData] = useState<ClassicalPerformerDetailResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setData(null);
    setError(null);
    mobileApi
      .getClassicalPerformer(mode, performerKey)
      .then((res) => {
        if (!cancelled) setData(res);
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      });
    return () => {
      cancelled = true;
    };
  }, [mode, performerKey]);

  return (
    <>
      {error && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-6 text-center text-sm opacity-75">
          加载失败：{error}
        </div>
      )}
      {!error && !data && (
        <div className="ml-glass-hero rounded-[var(--r-lg)] p-8 text-center text-sm opacity-65">
          正在读取演奏家录音档案…
        </div>
      )}
      {data && (
        <div className="space-y-4">
          <div className="ml-glass-hero rounded-[var(--r-lg)] p-5 space-y-2.5">
            <div className="flex items-center gap-2 flex-wrap">
              <Music2 size={16} style={{ color: "var(--accent)" }} />
              {data.performer.roles.map((r) => (
                <span
                  key={r}
                  className="text-[11px] px-2.5 py-0.5 rounded-full"
                  style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
                >
                  {ROLE_LABELS[r] ?? r}
                </span>
              ))}
            </div>
            <h1 className="ml-serif text-2xl font-semibold">{data.performer.name}</h1>
            <div className="ml-mono text-xs opacity-65 flex flex-wrap gap-3">
              <span>{data.performer.recording_count} 录音</span>
              <span>{data.performer.work_count} 作品</span>
              <span>{data.performer.release_count} 发行版（已去重）</span>
              {data.performer.box_set_count > 0 && (
                <span>含 {data.performer.box_set_count} 套盒装</span>
              )}
            </div>
          </div>

          <div className="space-y-2.5">
            {data.recordings.map((rec) => {
              const cat = formatCatalogueCode(rec.catalogue_system, rec.catalogue_number);
              return (
                <button
                  key={rec.recording_id}
                  type="button"
                  onClick={() => onPush("classical-work", rec.work_id)}
                  className="ml-glass w-full rounded-[var(--r-lg)] p-3.5 text-left space-y-1.5"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="ml-serif text-sm font-semibold">{rec.work_title}</div>
                    <span className="ml-mono text-[11px] opacity-55 shrink-0">
                      {rec.recording_year_start ?? ""}
                    </span>
                  </div>
                  <div className="text-xs opacity-65">
                    {rec.composer_display_name}
                    {cat ? ` · ${cat}` : ""}
                  </div>
                  {rec.releases.length > 0 && (
                    <div className="ml-mono text-[11px] opacity-50 truncate">
                      {rec.releases.map((rel) => `${rel.label ?? ""} ${rel.catalog_number ?? rel.title}`).join(" / ")}
                    </div>
                  )}
                </button>
              );
            })}
          </div>
        </div>
      )}

      <DetailFloatingDock stackDepth={stackDepth} onPop={onPop} onClearAll={onClearAll} />
    </>
  );
}
