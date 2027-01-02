import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { BottomSheet } from "./BottomSheet";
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
  MobileViewId,
  NavEntry,
  NavEntryType,
} from "../types";
import { mobileApi } from "../api";
import { ERA_LABELS, ROLE_LABELS } from "../palettes";
import {
  formatCreditRole,
  resolveDisplayName,
  resolvePopArtistCoverUrl,
} from "../artistFallback";
import {
  buildArtistDiscographyEntries,
  buildArtistOwnedAlbumViews,
  computeArtistHeroBadge,
  pickLatestAcquiredWork,
  sortAndFilterArtistWorks,
} from "../artistDetail";
import { formatCatalogueCode, stripMobileLrcTimestamps } from "../navigation";
import { getAlbumHeaderOwnershipStatus, getCopyOwnershipBadge } from "../copyStatus";
import { toCoverThumbUrl } from "../../lib/coverThumb";
import {
  AudioStatusDot,
  formatAcquiredYM,
  formatTrackDurationTotal,
  getAlbumFormatSummary,
  getAlbumPrimaryLabel,
} from "./shared";

interface DetailLayerProps {
  mode: DataSourceMode;
  galleryWritable: boolean;
  entry: NavEntry;
  exiting?: boolean;
  stackDepth: number;
  popAlbums?: ApiPopAlbum[];
  onPop: (fromSwipe?: boolean) => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string, currentScrollY?: number) => void;
  onSelectHall: (view: MobileViewId) => void;
  onToast: (msg: string) => void;
}

interface DockJump {
  label: string;
  onClick: () => void;
}

/**
 * Unified centered single-hand floating pill dock (V5.3.2 invariant):
 * ALL 5 detail layers have ZERO top-left back buttons.
 */
function DetailFloatingDock({
  onPop,
  onClearAll,
  jump,
}: {
  onPop: () => void;
  onClearAll: () => void;
  jump?: DockJump | null;
}) {
  return (
    <>
      <div className="ml-detail-bottom-scrim" aria-hidden="true" />
      <div className="ml-detail-floating-dock" role="navigation" aria-label="详情导航栏">
        <button
          type="button"
          className="ml-dock-back-orb"
          onClick={onPop}
          aria-label="返回上一页"
        >
          <svg
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2.2"
            strokeLinecap="round"
            strokeLinejoin="round"
          >
            <path d="M15 18l-6-6 6-6" />
          </svg>
        </button>
        <button
          type="button"
          className="ml-dock-home-orb"
          onClick={onClearAll}
          aria-label="一键回到顶层"
          title="回到顶层"
        >
          <svg
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.95"
            strokeLinecap="round"
            strokeLinejoin="round"
          >
            <path d="M3 10.5L12 3l9 7.5" />
            <path d="M5.5 9.5V20a1 1 0 0 0 1 1h11a1 1 0 0 0 1-1V9.5" />
          </svg>
        </button>
        {jump && (
          <>
            <span className="ml-dock-divider" aria-hidden="true" />
            <button type="button" className="ml-dock-ctx-link" onClick={jump.onClick}>
              {jump.label} ›
            </button>
          </>
        )}
      </div>
    </>
  );
}

export function DetailLayer({
  mode,
  galleryWritable,
  entry,
  exiting = false,
  popAlbums,
  onPop,
  onClearAll,
  onPush,
  onSelectHall,
  onToast,
}: DetailLayerProps) {
  const layerRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const onPopRef = useRef(onPop);

  useEffect(() => {
    onPopRef.current = onPop;
  }, [onPop]);

  // Restore scroll position immediately before paint when entering/popping
  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = entry.scrollY ?? 0;
    }
  }, [entry.navId, entry.scrollY]);

  // 48px left-edge interactive swipe-right-to-go-back with live drag & pointercancel safety
  useEffect(() => {
    const el = layerRef.current;
    if (!el) return;

    let startX = 0;
    let startY = 0;
    let startTime = 0;
    let curDx = 0;
    let tracking = false;
    let locked = false;
    let activePointerId: number | null = null;
    let popTimer: number | null = null;

    const resetTransform = () => {
      tracking = false;
      locked = false;
      curDx = 0;
      activePointerId = null;
      el.classList.remove("swiping");
      el.style.transform = "";
    };

    const handlePointerDown = (e: PointerEvent) => {
      if (e.button !== undefined && e.button !== 0) return;
      const rect = el.getBoundingClientRect();
      const localX = e.clientX - rect.left;
      if (localX > 48) return;
      const target = e.target as HTMLElement | null;
      if (target?.closest("input, select, textarea")) return;
      startX = e.clientX;
      startY = e.clientY;
      startTime = Date.now();
      curDx = 0;
      tracking = true;
      locked = false;
      activePointerId = e.pointerId;
    };

    const handlePointerMove = (e: PointerEvent) => {
      if (!tracking || e.pointerId !== activePointerId) return;
      const dx = e.clientX - startX;
      const dy = e.clientY - startY;
      if (!locked) {
        if (Math.abs(dx) < 8 && Math.abs(dy) < 8) return;
        if (dx > 0 && dx > Math.abs(dy) * 1.2) {
          locked = true;
          el.classList.add("swiping");
        } else {
          tracking = false;
          return;
        }
      }
      if (locked) {
        curDx = Math.max(0, dx);
        el.style.transform = `translateX(${curDx}px)`;
      }
    };

    const handlePointerUp = (e: PointerEvent) => {
      if (!tracking || e.pointerId !== activePointerId) return;
      tracking = false;
      if (!locked) {
        activePointerId = null;
        return;
      }
      locked = false;
      const dt = Math.max(1, Date.now() - startTime);
      const velocity = curDx / dt;
      const w = el.offsetWidth || 360;
      const shouldPop =
        curDx > Math.min(110, w * 0.28) || (curDx > 48 && velocity > 0.45);
      el.classList.remove("swiping");
      if (shouldPop) {
        el.style.transform = `translateX(${w}px)`;
        popTimer = window.setTimeout(() => {
          el.style.transform = "";
          onPopRef.current(true);
        }, 140);
      } else {
        el.style.transform = "";
      }
      activePointerId = null;
    };

    const handleCancel = (e: PointerEvent) => {
      if (!tracking || e.pointerId !== activePointerId) return;
      resetTransform();
    };

    el.addEventListener("pointerdown", handlePointerDown);
    window.addEventListener("pointermove", handlePointerMove);
    window.addEventListener("pointerup", handlePointerUp);
    window.addEventListener("pointercancel", handleCancel);

    return () => {
      if (popTimer !== null) window.clearTimeout(popTimer);
      el.removeEventListener("pointerdown", handlePointerDown);
      window.removeEventListener("pointermove", handlePointerMove);
      window.removeEventListener("pointerup", handlePointerUp);
      window.removeEventListener("pointercancel", handleCancel);
      resetTransform();
    };
  }, []);

  const pushWithScroll = (type: NavEntryType, id: string) => {
    onPush(type, id, scrollRef.current?.scrollTop ?? 0);
  };

  return (
    <div ref={layerRef} className={`ml-detail-overlay ${exiting ? "is-exiting" : ""}`}>
      {entry.type === "pop-album" && (
        <PopAlbumDetailView
          mode={mode}
          albumId={entry.id}
          scrollRef={scrollRef}
          onPop={() => onPop(false)}
          onClearAll={onClearAll}
          onPush={pushWithScroll}
          onToast={onToast}
        />
      )}
      {entry.type === "pop-artist" && (
        <PopArtistDetailView
          mode={mode}
          galleryWritable={galleryWritable}
          artistId={entry.id}
          albums={popAlbums}
          scrollRef={scrollRef}
          onPop={() => onPop(false)}
          onClearAll={onClearAll}
          onPush={pushWithScroll}
          onSelectHall={onSelectHall}
          onToast={onToast}
        />
      )}
      {entry.type === "classical-work" && (
        <ClassicalWorkDetailView
          mode={mode}
          workId={entry.id}
          scrollRef={scrollRef}
          onPop={() => onPop(false)}
          onClearAll={onClearAll}
          onPush={pushWithScroll}
          onToast={onToast}
        />
      )}
      {entry.type === "classical-composer" && (
        <ClassicalComposerDetailView
          mode={mode}
          composerId={entry.id}
          scrollRef={scrollRef}
          onPop={() => onPop(false)}
          onClearAll={onClearAll}
          onPush={pushWithScroll}
          onSelectHall={onSelectHall}
        />
      )}
      {entry.type === "classical-performer" && (
        <ClassicalPerformerDetailView
          mode={mode}
          performerKey={entry.id}
          scrollRef={scrollRef}
          onPop={() => onPop(false)}
          onClearAll={onClearAll}
          onPush={pushWithScroll}
          onSelectHall={onSelectHall}
          onToast={onToast}
        />
      )}
    </div>
  );
}

// ── 1) Pop Album Detail (Frozen Head + Calm Neutral Reading Body) ───────────

function PopAlbumDetailView({
  mode,
  albumId,
  scrollRef,
  onPop,
  onClearAll,
  onPush,
  onToast,
}: {
  mode: DataSourceMode;
  albumId: string;
  scrollRef: React.RefObject<HTMLDivElement>;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
  onToast: (msg: string) => void;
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

  const headerOwnership = album ? getAlbumHeaderOwnershipStatus(album) : null;
  const formatSummary = album ? getAlbumFormatSummary(album) : "";
  const primaryLabel = album ? getAlbumPrimaryLabel(album) : "";
  const primaryCopy = activeRel?.copies[0]?.item ?? null;
  const acquiredYM = formatAcquiredYM(primaryCopy?.acquired_on ?? primaryCopy?.created_at);

  return (
    <>
      {album && (
        <div className="ml-detail-frozen-head">
          <div className="ml-detail-frozen-row">
            <div className="ml-detail-frozen-cover">
              {album.cover_url ? (
                <img src={toCoverThumbUrl(album.cover_url, 600) ?? undefined} alt={album.title} />
              ) : (
                <div className="ml-pop-cover-empty" style={{ padding: 10 }}>
                  <div className="ml-serif" style={{ fontSize: 13, fontWeight: 700, lineHeight: 1.25 }}>
                    {album.title}
                  </div>
                </div>
              )}
            </div>
            <div className="ml-detail-frozen-meta">
              <div className="ml-detail-frozen-title">{album.title}</div>
              <button
                type="button"
                className="ml-detail-frozen-artist"
                onClick={() => {
                  if (album.primary_artist_id) onPush("pop-artist", album.primary_artist_id);
                }}
              >
                {album.artist_display} ›
              </button>
              <div className="ml-detail-frozen-id">
                {[album.first_release_year ? String(album.first_release_year) : "", primaryLabel]
                  .filter(Boolean)
                  .join(" · ")}
              </div>
            </div>
          </div>

          <div className="ml-detail-frozen-digital">
            <span>{formatSummary || `${album.copy_count} 藏品`}</span>
            <span className="ml-today-ownership-right">
              <span>{headerOwnership?.label ?? "仅实体"}</span>
              <AudioStatusDot status={headerOwnership?.dotStatus ?? "none"} onToast={onToast} />
            </span>
          </div>
        </div>
      )}

      <div ref={scrollRef} className="ml-detail-scroll">
        {error && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 64 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-title">加载失败</div>
            <div className="ml-empty-sub">{error}</div>
          </div>
        )}
        {!error && !album && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 80 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-sub">正在读取专辑档案…</div>
          </div>
        )}

        {album && (
          <>
            {/* Section 1: 馆藏版本 (3-group KV, switching keeps scroll position) */}
            {activeRel && (
              <div className="ml-detail-sec is-first">
                <div className="ml-detail-sec-head">
                  <span className="ml-detail-sec-title">馆藏版本</span>
                  <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)" }}>
                    {album.releases.length} 版 · {album.copy_count} 份
                  </span>
                </div>

                {album.releases.length > 1 && (
                  <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 10 }}>
                    {album.releases.map((r, idx) => (
                      <button
                        key={r.release.id}
                        type="button"
                        className={`ml-md-btn ${idx === selectedRelIdx ? "is-active" : "is-quiet"}`}
                        onClick={() => setSelectedRelIdx(idx)}
                      >
                        {r.release.format || "版本"} · #{idx + 1}
                      </button>
                    ))}
                  </div>
                )}

                <div className="ml-detail-meta-group is-first">
                  <div className="ml-detail-group-label">版本身份</div>
                  <div className="ml-kv-row">
                    <span className="ml-kv-k">版本</span>
                    <span className="ml-kv-v">{activeRel.release.title}</span>
                  </div>
                  {activeRel.release.format && (
                    <div className="ml-kv-row">
                      <span className="ml-kv-k">介质规格</span>
                      <span className="ml-kv-v ml-mono">{activeRel.release.format}</span>
                    </div>
                  )}
                  <div className="ml-kv-row">
                    <span className="ml-kv-k">厂牌</span>
                    <span className="ml-kv-v">{activeRel.release.label || "—"}</span>
                  </div>
                  <div className="ml-kv-row">
                    <span className="ml-kv-k">目录号</span>
                    <span className="ml-kv-v ml-mono">{activeRel.release.catalog_number || "—"}</span>
                  </div>
                </div>

                <div className="ml-detail-meta-group">
                  <div className="ml-detail-group-label">发行信息</div>
                  {album.first_release_year && (
                    <div className="ml-kv-row">
                      <span className="ml-kv-k">首版年份</span>
                      <span className="ml-kv-v ml-mono">{album.first_release_year}</span>
                    </div>
                  )}
                  <div className="ml-kv-row">
                    <span className="ml-kv-k">本版年份</span>
                    <span className="ml-kv-v ml-mono">
                      {activeRel.release.release_year ?? album.first_release_year ?? "—"}
                    </span>
                  </div>
                  <div className="ml-kv-row">
                    <span className="ml-kv-k">发行地区</span>
                    <span className="ml-kv-v ml-mono">{activeRel.release.country || "—"}</span>
                  </div>
                  <div className="ml-kv-row">
                    <span className="ml-kv-k">条码</span>
                    <span className="ml-kv-v ml-mono">{activeRel.release.barcode || "—"}</span>
                  </div>
                </div>

                <div className="ml-detail-meta-group">
                  <div className="ml-detail-group-label">收藏状态</div>
                  {activeRel.copies.length === 0 ? (
                    <div className="ml-kv-row">
                      <span className="ml-kv-k">馆藏记录</span>
                      <span className="ml-kv-v">{album.copy_count} 份</span>
                    </div>
                  ) : (
                    activeRel.copies.map((c, idx) => {
                      const badge = getCopyOwnershipBadge(c);
                      const pillTone =
                        badge.kind === "physical_pending_rip" || badge.kind === "digital_unlinked"
                          ? "is-pending"
                          : badge.kind === "digital_playable"
                          ? "is-digital"
                          : "is-playable";
                      return (
                        <div key={c.item.id} style={{ paddingTop: idx > 0 ? 8 : 0, borderTop: idx > 0 ? "1px solid var(--hairline)" : "none" }}>
                          <div className="ml-kv-row">
                            <span className="ml-kv-k">状态</span>
                            <span className="ml-kv-v" style={{ display: "inline-flex", alignItems: "center", justifyContent: "flex-end", gap: 6 }}>
                              <span className={`ml-copy-status-pill ${pillTone}`}>
                                {badge.label}
                              </span>
                              <AudioStatusDot status={badge.dotStatus} onToast={onToast} />
                            </span>
                          </div>
                          <div className="ml-kv-row">
                            <span className="ml-kv-k">品相</span>
                            <span className="ml-kv-v ml-mono">{c.item.condition || "—"}</span>
                          </div>
                          {c.item.shelf_location && (
                            <div className="ml-kv-row">
                              <span className="ml-kv-k">柜位</span>
                              <span className="ml-kv-v ml-mono">{c.item.shelf_location}</span>
                            </div>
                          )}
                          {(acquiredYM || c.item.acquired_on) && (
                            <div className="ml-kv-row">
                              <span className="ml-kv-k">入藏时间</span>
                              <span className="ml-kv-v ml-mono">
                                {formatAcquiredYM(c.item.acquired_on) || acquiredYM}
                              </span>
                            </div>
                          )}
                          {c.item.notes && (
                            <div className="ml-kv-row">
                              <span className="ml-kv-k">备注</span>
                              <span className="ml-kv-v">{c.item.notes}</span>
                            </div>
                          )}
                        </div>
                      );
                    })
                  )}
                </div>
              </div>
            )}

            {/* Section 2: Tracklist Window (max 5 visible rows + fade + inline lyrics) */}
            {activeRel && activeRel.tracks.length > 0 && (
              <div className="ml-detail-sec">
                <div className="ml-detail-sec-head">
                  <span className="ml-detail-sec-title">曲目</span>
                  <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)" }}>
                    {formatTrackDurationTotal(activeRel.tracks)}
                  </span>
                </div>
                <div className="ml-detail-track-wrap">
                  <div className="ml-detail-track-window">
                    <ul className="ml-back-tracks">
                      {activeRel.tracks.map((tr) => {
                        const lyrKey = `${activeRel.release.id}-${tr.disc_number}-${tr.track_number}`;
                        const isOpen = activeLyrics?.key === lyrKey;
                        return (
                          <li key={lyrKey} style={{ flexDirection: "column", alignItems: "stretch", padding: "7px 0" }}>
                            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
                              <span style={{ minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                                <span className="ml-no">
                                  {String(tr.track_number).padStart(2, "0")}
                                </span>
                                {tr.title}
                              </span>
                              <span style={{ display: "inline-flex", alignItems: "center", gap: 8, flexShrink: 0 }}>
                                {tr.has_lyrics && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      handleToggleLyrics(activeRel.release.id, tr.disc_number, tr.track_number)
                                    }
                                    style={{
                                      border: "none",
                                      background: "var(--accent-soft)",
                                      color: "var(--accent)",
                                      fontSize: 10.5,
                                      fontWeight: 600,
                                      padding: "2px 8px",
                                      borderRadius: 6,
                                      cursor: "pointer",
                                    }}
                                  >
                                    {isOpen ? "收起" : "歌词"}
                                  </button>
                                )}
                                {tr.duration && <span className="ml-dur">{tr.duration}</span>}
                              </span>
                            </div>
                            {isOpen && (
                              <div
                                style={{
                                  marginTop: 8,
                                  padding: "10px 12px",
                                  borderRadius: 10,
                                  background: "var(--glass-soft)",
                                  fontSize: 12,
                                  lineHeight: 1.7,
                                  whiteSpace: "pre-line",
                                  color: "var(--text-2)",
                                }}
                              >
                                {(() => {
                                  if (activeLyrics.loading) return "读取歌词中…";
                                  const body =
                                    activeLyrics.data?.plain_text?.trim() ||
                                    (activeLyrics.data?.synced_lrc
                                      ? stripMobileLrcTimestamps(activeLyrics.data.synced_lrc)
                                      : "");
                                  const translations = activeLyrics.data?.translations ?? [];
                                  if (!body && translations.length === 0) return "暂无可用歌词";
                                  return (
                                    <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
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
                                            style={{ paddingTop: 8, borderTop: "1px solid var(--hairline)" }}
                                          >
                                            <div className="ml-mono" style={{ fontSize: 10, color: "var(--text-3)", marginBottom: 4 }}>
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
                          </li>
                        );
                      })}
                    </ul>
                  </div>
                  {activeRel.tracks.length > 5 && !activeLyrics && (
                    <div className="ml-detail-track-fade" aria-hidden="true" />
                  )}
                </div>
              </div>
            )}

            {/* Section 3: Liner Notes */}
            {album.archive.liner_notes && (
              <div className="ml-detail-sec">
                <div className="ml-detail-sec-head">
                  <span className="ml-detail-sec-title">唱片故事</span>
                </div>
                <div className="ml-detail-prose">{album.archive.liner_notes}</div>
              </div>
            )}

            {/* Section 4: Credits */}
            {album.archive.credits.length > 0 && (
              <div className="ml-detail-sec">
                <div className="ml-detail-sec-head">
                  <span className="ml-detail-sec-title">制作与演职员</span>
                </div>
                {album.archive.credits.map((cr, idx) => (
                  <div key={idx} className="ml-kv-row">
                    <span className="ml-kv-k">{formatCreditRole(cr.role)}</span>
                    <span className="ml-kv-v">{cr.value}</span>
                  </div>
                ))}
              </div>
            )}
          </>
        )}
      </div>

      <DetailFloatingDock
        onPop={onPop}
        onClearAll={onClearAll}
        jump={
          album?.primary_artist_id
            ? {
                label: "艺人作品集",
                onClick: () => onPush("pop-artist", album.primary_artist_id!),
              }
            : null
        }
      />
    </>
  );
}

// ── 2) Pop Artist Detail (V5.4 Portrait Hero + Micro Ring + Spotlight + Discog) ─

function PopArtistDetailView({
  mode,
  galleryWritable,
  artistId,
  albums,
  scrollRef,
  onPop,
  onClearAll,
  onPush,
  onSelectHall,
  onToast,
}: {
  mode: DataSourceMode;
  galleryWritable: boolean;
  artistId: string;
  albums?: ApiPopAlbum[];
  scrollRef: React.RefObject<HTMLDivElement>;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
  onSelectHall: (view: MobileViewId) => void;
  onToast: (msg: string) => void;
}) {
  const [artist, setArtist] = useState<ApiPopArtist | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [heroImgFailed, setHeroImgFailed] = useState(false);
  const [stickyVisible, setStickyVisible] = useState(false);
  const [bioExpanded, setBioExpanded] = useState(false);
  const [sortBy, setSortBy] = useState<"year" | "acquired">("year");
  const [onlyPending, setOnlyPending] = useState(false);
  const [missingOpen, setMissingOpen] = useState(false);
  const [manualWishOpen, setManualWishOpen] = useState(false);
  const [wishTitle, setWishTitle] = useState("");
  const [wishYear, setWishYear] = useState("");
  const [wishBusy, setWishBusy] = useState(false);
  const [pendingWishKey, setPendingWishKey] = useState<string | null>(null);

  const artistReqSeqRef = useRef(0);
  const artistMountedRef = useRef(true);
  const gapSectionRef = useRef<HTMLDivElement>(null);

  const canWriteWishlist = mode === "live" && galleryWritable;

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
    setHeroImgFailed(false);
    setStickyVisible(false);
    setBioExpanded(false);
    setOnlyPending(false);
    setMissingOpen(false);
    setManualWishOpen(false);
    loadArtist();
  }, [mode, artistId]);

  const ownedViews = useMemo(
    () => (artist ? buildArtistOwnedAlbumViews(artist, albums) : []),
    [artist, albums]
  );

  const latestWork = useMemo(() => pickLatestAcquiredWork(ownedViews), [ownedViews]);
  const pendingCount = useMemo(
    () => ownedViews.filter((w) => w.isPendingRip).length,
    [ownedViews]
  );
  const losslessCount = useMemo(
    () => ownedViews.filter((w) => w.isLosslessPlayable).length,
    [ownedViews]
  );
  const gridWorks = useMemo(
    () => sortAndFilterArtistWorks(ownedViews, sortBy, onlyPending),
    [ownedViews, sortBy, onlyPending]
  );

  useEffect(() => {
    if (onlyPending && pendingCount === 0) {
      setOnlyPending(false);
    }
  }, [onlyPending, pendingCount]);

  const discogSections = useMemo(
    () =>
      artist
        ? buildArtistDiscographyEntries(artist)
        : { studioGapItems: [], otherWishlist: [], wishedCount: 0 },
    [artist]
  );

  const handleToggleMissingWish = async (item: {
    key: string;
    title: string;
    first_release_year: number | null;
    mbid: string;
    wished: boolean;
    wishlistId: string | null;
  }) => {
    if (!artist || !canWriteWishlist) return;
    setPendingWishKey(item.key);
    try {
      if (item.wished && item.wishlistId) {
        await mobileApi.deleteWishlist(mode, item.wishlistId);
        onToast("已移出想收清单");
      } else {
        await mobileApi.upsertWishlist(mode, {
          artist_id: artist.artist_id,
          work_title: item.title,
          release_year: item.first_release_year ?? null,
          release_type: "studio",
          external_mbid: item.mbid || undefined,
        });
        onToast(`已将《${item.title}》加入想收清单`);
      }
      loadArtist();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "操作失败");
    } finally {
      if (artistMountedRef.current) setPendingWishKey(null);
    }
  };

  const handleDeleteWishlist = async (id: string) => {
    if (!canWriteWishlist) return;
    setPendingWishKey(`wl-${id}`);
    try {
      await mobileApi.deleteWishlist(mode, id);
      onToast("已移出想收清单");
      loadArtist();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "删除失败");
    } finally {
      if (artistMountedRef.current) setPendingWishKey(null);
    }
  };

  const handleSubmitManualWishlist = async () => {
    if (!artist || !canWriteWishlist) return;
    const trimmed = wishTitle.trim();
    if (!trimmed) {
      onToast("请先输入专辑名");
      return;
    }
    setWishBusy(true);
    try {
      const y = parseInt(wishYear, 10);
      await mobileApi.upsertWishlist(mode, {
        artist_id: artist.artist_id,
        work_title: trimmed,
        release_year: Number.isNaN(y) ? null : y,
        release_type: "studio",
      });
      setWishTitle("");
      setWishYear("");
      setManualWishOpen(false);
      setMissingOpen(true);
      onToast(`已将《${trimmed}》加入想收清单`);
      loadArtist();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "写入失败");
    } finally {
      if (artistMountedRef.current) setWishBusy(false);
    }
  };

  const artistName = artist
    ? resolveDisplayName(artist.display_name, artist.canonical_name)
    : "";
  const canonicalDistinct =
    artist &&
    artist.canonical_name.trim() &&
    artist.canonical_name.trim() !== artistName
      ? artist.canonical_name.trim()
      : "";
  const heroBadge = artist ? computeArtistHeroBadge(artist) : null;
  const heroPortraitUrl =
    artist && !heroImgFailed ? (artist.hero_image_url ?? "").trim() : "";
  const fallbackCoverUrl = artist
    ? resolvePopArtistCoverUrl({ ...artist, hero_image_url: "" }, albums)
    : null;
  const bioText = (artist?.bio_short ?? "").trim();
  const hasGapSection = discogSections.studioGapItems.length > 0;
  const ringCirc = 2 * Math.PI * 5.2;
  const ringOffset = ringCirc * (1 - (heroBadge?.pct ?? 0) / 100);

  return (
    <>
      {artist && heroBadge && (
        <div
          className={`ml-artist-sticky-bar ${stickyVisible ? "is-visible" : ""}`}
          aria-hidden={!stickyVisible}
        >
          <span className="ml-sticky-name">{artistName}</span>
          <span className="ml-sticky-meta">{heroBadge.label}</span>
        </div>
      )}

      <div
        ref={scrollRef}
        className="ml-artist-scroll"
        onScroll={(e) => {
          setStickyVisible(e.currentTarget.scrollTop > 200);
        }}
      >
        {error && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 96 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-title">加载失败</div>
            <div className="ml-empty-sub">{error}</div>
          </div>
        )}
        {!error && !artist && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 112 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-sub">正在读取艺人档案…</div>
          </div>
        )}

        {artist && heroBadge && (
          <>
            <header className="ml-artist-hero">
              <div className="ml-artist-hero-media">
                {heroPortraitUrl ? (
                  <img
                    src={heroPortraitUrl}
                    alt={artistName}
                    onError={() => setHeroImgFailed(true)}
                  />
                ) : (
                  <div className="ml-artist-hero-fallback">
                    {fallbackCoverUrl && (
                      <div className="ml-hero-fallback-blur" aria-hidden="true">
                        <img src={toCoverThumbUrl(fallbackCoverUrl, 300) ?? undefined} alt="" />
                      </div>
                    )}
                    <div className="ml-hero-fallback-sleeve">
                      {fallbackCoverUrl ? (
                        <img
                          src={toCoverThumbUrl(fallbackCoverUrl, 300) ?? undefined}
                          alt={artistName}
                        />
                      ) : (
                        <div className="ml-pop-cover-empty" style={{ padding: 10 }}>
                          <span className="ml-serif" style={{ fontSize: 30, fontWeight: 720, opacity: 0.78 }}>
                            {artistName.slice(0, 2)}
                          </span>
                        </div>
                      )}
                    </div>
                  </div>
                )}
              </div>
              <div className="ml-artist-hero-scrim" aria-hidden="true" />

              {hasGapSection ? (
                <button
                  type="button"
                  className={`ml-hero-progress-pill ${heroBadge.kind === "complete" ? "is-complete" : ""}`}
                  onClick={() => {
                    setMissingOpen(true);
                    window.requestAnimationFrame(() => {
                      gapSectionRef.current?.scrollIntoView({
                        behavior: "smooth",
                        block: "start",
                      });
                    });
                  }}
                >
                  {heroBadge.kind === "progress" && (
                    <svg className="ml-hero-ring" viewBox="0 0 14 14" aria-hidden="true">
                      <circle cx="7" cy="7" r="5.2" fill="none" stroke="rgba(255,255,255,0.26)" strokeWidth="1.6" />
                      <circle
                        cx="7"
                        cy="7"
                        r="5.2"
                        fill="none"
                        stroke="#ffffff"
                        strokeWidth="1.6"
                        strokeDasharray={ringCirc.toFixed(1)}
                        strokeDashoffset={ringOffset.toFixed(1)}
                        strokeLinecap="round"
                      />
                    </svg>
                  )}
                  <span>{heroBadge.label}</span>
                </button>
              ) : (
                <div
                  className={`ml-hero-progress-pill is-static ${heroBadge.kind === "complete" ? "is-complete" : ""}`}
                >
                  {heroBadge.kind === "progress" && (
                    <svg className="ml-hero-ring" viewBox="0 0 14 14" aria-hidden="true">
                      <circle cx="7" cy="7" r="5.2" fill="none" stroke="rgba(255,255,255,0.26)" strokeWidth="1.6" />
                      <circle
                        cx="7"
                        cy="7"
                        r="5.2"
                        fill="none"
                        stroke="#ffffff"
                        strokeWidth="1.6"
                        strokeDasharray={ringCirc.toFixed(1)}
                        strokeDashoffset={ringOffset.toFixed(1)}
                        strokeLinecap="round"
                      />
                    </svg>
                  )}
                  <span>{heroBadge.label}</span>
                </div>
              )}

              <div className="ml-artist-hero-content">
                <h1 className={`ml-artist-name ${heroBadge.kind === "complete" ? "is-gold" : ""}`}>
                  {artistName}
                </h1>
                {canonicalDistinct && (
                  <div className="ml-artist-canon-sub">{canonicalDistinct}</div>
                )}
              </div>
            </header>

            <div className="ml-artist-body">
              {bioText && (
                <section className="ml-bio-block">
                  <p className={`ml-bio-text ${bioExpanded ? "is-expanded" : ""}`}>
                    {bioText}
                  </p>
                  {bioText.length > 48 && (
                    <button
                      type="button"
                      className="ml-bio-toggle"
                      onClick={() => setBioExpanded((v) => !v)}
                    >
                      {bioExpanded ? "收起" : "展开"}
                    </button>
                  )}
                </section>
              )}

              {(losslessCount > 0 || pendingCount > 0 || discogSections.wishedCount > 0) && (
                <div className="ml-whisper-meta">
                  {losslessCount > 0 && (
                    <span className="ml-whisper-item">
                      <span className="ml-dot-mini ok" aria-hidden="true" />
                      {losslessCount} 张无损可播
                    </span>
                  )}
                  {pendingCount > 0 && (
                    <span className="ml-whisper-item">
                      <span className="ml-dot-mini wait" aria-hidden="true" />
                      {pendingCount} 张实体待抓轨
                    </span>
                  )}
                  {discogSections.wishedCount > 0 && (
                    <span className="ml-whisper-item">
                      想收 {discogSections.wishedCount} 张
                    </span>
                  )}
                </div>
              )}

              {latestWork && (
                <>
                  <div className="ml-artist-sec-head is-first">
                    <span className="ml-artist-sec-title">最新入藏</span>
                    {latestWork.acquiredYM && (
                      <span className="ml-artist-sec-count">{latestWork.acquiredYM}</span>
                    )}
                  </div>
                  <button
                    type="button"
                    className="ml-spotlight-card"
                    onClick={() => onPush("pop-album", latestWork.work_id)}
                  >
                    <div className="ml-spotlight-cover">
                      {latestWork.coverUrl ? (
                        <img
                          src={toCoverThumbUrl(latestWork.coverUrl, 300) ?? undefined}
                          alt={latestWork.title}
                        />
                      ) : (
                        <div className="ml-pop-cover-empty" style={{ padding: 6 }}>
                          <span className="ml-serif" style={{ fontSize: 12, fontWeight: 680 }}>
                            {latestWork.title}
                          </span>
                        </div>
                      )}
                    </div>
                    <div className="ml-spotlight-info">
                      <div className="ml-spotlight-tag">
                        {[
                          latestWork.first_release_year ? String(latestWork.first_release_year) : "",
                          latestWork.acquiredYM ? `入藏 ${latestWork.acquiredYM}` : "",
                        ]
                          .filter(Boolean)
                          .join(" · ") || "最新入藏"}
                      </div>
                      <div className="ml-spotlight-title">{latestWork.title}</div>
                      {(latestWork.formatSummary || latestWork.primaryLabel) && (
                        <div className="ml-spotlight-sub">
                          {[latestWork.formatSummary, latestWork.primaryLabel]
                            .filter(Boolean)
                            .join(" · ")}
                        </div>
                      )}
                      <div className="ml-spotlight-foot">
                        <span
                          className={`ml-copy-status-pill ${
                            latestWork.ownershipTone === "pending"
                              ? "is-pending"
                              : latestWork.ownershipTone === "mixed"
                              ? "is-digital"
                              : "is-playable"
                          }`}
                        >
                          {latestWork.ownershipLabel}
                        </span>
                      </div>
                    </div>
                  </button>
                </>
              )}

              <div className={`ml-artist-sec-head ${latestWork ? "" : "is-first"}`}>
                <span className="ml-artist-sec-title">
                  馆藏唱片
                  <span className="ml-artist-sec-count">{gridWorks.length} 张</span>
                </span>
                <div className="ml-inline-sort-group">
                  <button
                    type="button"
                    className={`ml-inline-sort-btn ${sortBy === "year" ? "active" : ""}`}
                    onClick={() => setSortBy("year")}
                  >
                    年份
                  </button>
                  <button
                    type="button"
                    className={`ml-inline-sort-btn ${sortBy === "acquired" ? "active" : ""}`}
                    onClick={() => setSortBy("acquired")}
                  >
                    入藏
                  </button>
                  {pendingCount > 0 && (
                    <button
                      type="button"
                      className={`ml-inline-sort-btn ${onlyPending ? "active" : ""}`}
                      aria-pressed={onlyPending}
                      onClick={() => setOnlyPending((v) => !v)}
                    >
                      待抓轨
                    </button>
                  )}
                </div>
              </div>

              <div className="ml-pop-grid-2">
                {gridWorks.map((w) => (
                  <button
                    key={w.work_id}
                    type="button"
                    className="ml-pop-tile"
                    onClick={() => onPush("pop-album", w.work_id)}
                  >
                    <div className="ml-pop-tile-cover">
                      {w.coverUrl ? (
                        <img
                          src={toCoverThumbUrl(w.coverUrl, 300) ?? undefined}
                          alt={w.title}
                          loading="lazy"
                        />
                      ) : (
                        <div className="ml-pop-cover-empty" style={{ padding: 12 }}>
                          <div className="ml-serif" style={{ fontSize: 13.5, fontWeight: 680 }}>
                            {w.title}
                          </div>
                        </div>
                      )}
                      {w.isPendingRip && <span className="ml-tile-badge">待抓轨</span>}
                    </div>
                    <div className="ml-pop-tile-title">{w.title}</div>
                    <div className="ml-pop-tile-meta" style={{ justifyContent: "space-between" }}>
                      <span>
                        {[
                          w.first_release_year ? String(w.first_release_year) : "",
                          w.formatSummary.split(" / ")[0] || "",
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </span>
                      {w.isLosslessPlayable ? (
                        <AudioStatusDot status="verified" onToast={onToast} />
                      ) : w.isPendingRip ? (
                        <span
                          className="ml-audio-dot pending"
                          title="实体已登记 · 待抓轨"
                          aria-label="实体已登记 · 待抓轨"
                        />
                      ) : null}
                    </div>
                  </button>
                ))}
              </div>

              {hasGapSection && (
                <div ref={gapSectionRef}>
                  <button
                    type="button"
                    className="ml-discog-head-btn"
                    aria-expanded={missingOpen}
                    onClick={() => setMissingOpen((v) => !v)}
                  >
                    <span className="ml-artist-sec-title">
                      未收录的录音室专辑
                      <span className="ml-artist-sec-count">
                        {discogSections.studioGapItems.length} 张
                      </span>
                    </span>
                    <span className={`ml-discog-chevron ${missingOpen ? "is-open" : ""}`}>
                      ›
                    </span>
                  </button>

                  {missingOpen && (
                    <div>
                      {discogSections.studioGapItems.map((m) => (
                        <div key={m.key} className="ml-missing-row">
                          <div className="ml-missing-left">
                            <div className="ml-ghost-sleeve">{m.first_release_year || "LP"}</div>
                            <div style={{ minWidth: 0 }}>
                              <div className="ml-missing-title">{m.title}</div>
                              <div className="ml-missing-meta">
                                {[
                                  m.first_release_year ? String(m.first_release_year) : "",
                                  "录音室",
                                  m.note,
                                ]
                                  .filter(Boolean)
                                  .join(" · ")}
                              </div>
                            </div>
                          </div>
                          {canWriteWishlist ? (
                            <button
                              type="button"
                              className={`ml-wish-toggle ${m.wished ? "is-wished" : ""}`}
                              disabled={pendingWishKey === m.key}
                              onClick={() => handleToggleMissingWish(m)}
                            >
                              {m.wished ? "✓ 已想收" : "+ 想收"}
                            </button>
                          ) : m.wished ? (
                            <span className="ml-wish-static-tag">✓ 已想收</span>
                          ) : null}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              {!hasGapSection && heroBadge.kind === "complete" && (
                <div
                  style={{
                    marginTop: 22,
                    paddingTop: 16,
                    borderTop: "1px solid var(--hairline)",
                    textAlign: "center",
                    fontSize: 12.5,
                    color: "var(--gold)",
                    fontWeight: 620,
                  }}
                >
                  ◎ 录音室全集已齐
                </div>
              )}

              {discogSections.otherWishlist.length > 0 && (
                <div>
                  <div className="ml-artist-sec-head">
                    <span className="ml-artist-sec-title">
                      其他想收
                      <span className="ml-artist-sec-count">
                        {discogSections.otherWishlist.length} 张
                      </span>
                    </span>
                  </div>
                  <div>
                    {discogSections.otherWishlist.map((wl) => (
                      <div key={wl.id} className="ml-missing-row">
                        <div className="ml-missing-left">
                          <div className="ml-ghost-sleeve">{wl.release_year || "EP"}</div>
                          <div style={{ minWidth: 0 }}>
                            <div className="ml-missing-title">{wl.work_title}</div>
                            <div className="ml-missing-meta">
                              {[wl.release_year ? String(wl.release_year) : "", wl.release_type, wl.note]
                                .filter(Boolean)
                                .join(" · ")}
                            </div>
                          </div>
                        </div>
                        {canWriteWishlist && (
                          <button
                            type="button"
                            className="ml-wish-toggle is-wished"
                            disabled={pendingWishKey === `wl-${wl.id}`}
                            onClick={() => handleDeleteWishlist(wl.id)}
                          >
                            ✓ 已想收
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {canWriteWishlist && (
                <button
                  type="button"
                  className="ml-manual-wish-btn"
                  onClick={() => setManualWishOpen(true)}
                >
                  + 手动补充
                </button>
              )}
            </div>
          </>
        )}
      </div>

      <BottomSheet
        open={manualWishOpen}
        onClose={() => setManualWishOpen(false)}
        ariaLabel="手动补充想收专辑"
      >
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
          <strong style={{ fontSize: 15.5, color: "var(--text)" }}>手动补充想收专辑</strong>
          <button
            type="button"
            className="ml-md-btn is-quiet"
            onClick={() => setManualWishOpen(false)}
          >
            ✕
          </button>
        </div>
        <input
          id="ml-wishlist-title"
          name="wish_title"
          type="text"
          className="ml-input"
          value={wishTitle}
          onChange={(e) => setWishTitle(e.target.value)}
          placeholder="专辑名"
          aria-label="想收的专辑名"
        />
        <input
          id="ml-wishlist-year"
          name="wish_year"
          type="text"
          className="ml-input"
          value={wishYear}
          onChange={(e) => setWishYear(e.target.value)}
          placeholder="年份（可选）"
          aria-label="发行年份"
        />
        <button
          type="button"
          className="ml-md-btn is-active"
          style={{ width: "100%", height: 42, fontSize: 13.5 }}
          disabled={wishBusy || !wishTitle.trim()}
          onClick={handleSubmitManualWishlist}
        >
          加入想收清单
        </button>
      </BottomSheet>

      <DetailFloatingDock
        onPop={onPop}
        onClearAll={onClearAll}
        jump={{ label: "流行馆", onClick: () => onSelectHall("pop") }}
      />
    </>
  );
}

// ── 3) Classical Work Detail (Frozen Head + Accordion + Compare Matrix + Release Sheet) ──

function ClassicalWorkDetailView({
  mode,
  workId,
  scrollRef,
  onPop,
  onClearAll,
  onPush,
  onToast,
}: {
  mode: DataSourceMode;
  workId: string;
  scrollRef: React.RefObject<HTMLDivElement>;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
  onToast: (msg: string) => void;
}) {
  const [data, setData] = useState<ClassicalWorkDetailResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [expandedMap, setExpandedMap] = useState<Record<string, boolean>>({});
  const [compareOpen, setCompareOpen] = useState(false);
  const [cmpIdA, setCmpIdA] = useState<string>("");
  const [cmpIdB, setCmpIdB] = useState<string>("");
  const [activeReleaseCtx, setActiveReleaseCtx] = useState<{
    rec: ClassicalRecording;
    rel: ClassicalRecordingRelease;
  } | null>(null);
  const [renderedReleaseCtx, setRenderedReleaseCtx] = useState<{
    rec: ClassicalRecording;
    rel: ClassicalRecordingRelease;
  } | null>(null);

  useEffect(() => {
    if (activeReleaseCtx) {
      setRenderedReleaseCtx(activeReleaseCtx);
    }
  }, [activeReleaseCtx]);

  useEffect(() => {
    let cancelled = false;
    setData(null);
    setError(null);
    setExpandedMap({});
    setCompareOpen(false);
    setActiveReleaseCtx(null);
    mobileApi
      .getClassicalWork(mode, workId)
      .then((res) => {
        if (!cancelled) {
          setData(res);
          const defaultExp = res.recordings.length <= 3;
          const nextMap: Record<string, boolean> = {};
          res.recordings.forEach((r, idx) => {
            nextMap[r.recording_id] = defaultExp || idx === 0;
          });
          setExpandedMap(nextMap);
          if (res.recordings.length >= 2) {
            setCmpIdA(res.recordings[0].recording_id);
            setCmpIdB(res.recordings[1].recording_id);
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

  const totalReleaseCount = useMemo(() => {
    if (!data) return 0;
    const ids = new Set<string>();
    for (const rec of data.recordings) {
      for (const rel of rec.releases) {
        ids.add(rel.release_id);
      }
    }
    return ids.size;
  }, [data]);

  const firstCover = useMemo(() => {
    if (!data) return null;
    for (const rec of data.recordings) {
      for (const rel of rec.releases) {
        if (rel.cover_url) return rel.cover_url;
      }
    }
    return null;
  }, [data]);

  const recDigitalInfo = (rec: ClassicalRecording): { status: "verified" | "unverified" | "none"; spec: string } => {
    const allCopies = rec.releases.flatMap((rel) => rel.items.flatMap((it) => it.digital_copies));
    const verified = allCopies.find((dc) => dc.verify_status === "verified");
    if (verified) return { status: "verified", spec: verified.format_summary || "FLAC" };
    if (allCopies.length > 0) return { status: "unverified", spec: allCopies[0].format_summary || "数字待核验" };
    return { status: "none", spec: "仅实体" };
  };

  const bestDigitalInfo = useMemo(() => {
    if (!data) return { status: "none" as const, spec: "仅实体" };
    for (const rec of data.recordings) {
      const info = recDigitalInfo(rec);
      if (info.status === "verified") return info;
    }
    for (const rec of data.recordings) {
      const info = recDigitalInfo(rec);
      if (info.status === "unverified") return info;
    }
    return { status: "none" as const, spec: "仅实体" };
  }, [data]);

  const cmpRecA = data?.recordings.find((r) => r.recording_id === cmpIdA) ?? data?.recordings[0];
  const cmpRecB = data?.recordings.find((r) => r.recording_id === cmpIdB) ?? data?.recordings[1];

  return (
    <>
      {data && (
        <div className="ml-detail-frozen-head">
          <div className="ml-detail-frozen-row">
            <div className="ml-detail-frozen-cover">
              {firstCover ? (
                <img src={toCoverThumbUrl(firstCover, 600) ?? undefined} alt={data.work.title} />
              ) : (
                <div className="ml-vinyl-empty" style={{ padding: 10 }}>
                  {cat && (
                    <div className="ml-vinyl-empty-label" style={{ padding: "3px 6px" }}>
                      <div className="ml-mono" style={{ fontSize: 10, color: "var(--cl-accent)" }}>
                        {cat}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
            <div className="ml-detail-frozen-meta">
              <div className="ml-detail-frozen-title ml-serif">
                {data.work.title}
                {data.work.nickname && (
                  <span style={{ fontSize: 13, fontWeight: 500, color: "var(--cl-accent)", marginLeft: 6 }}>
                    「{data.work.nickname}」
                  </span>
                )}
              </div>
              {data.work.original_title && (
                <div
                  style={{
                    fontSize: 11.5,
                    color: "var(--text-3)",
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                >
                  {data.work.original_title}
                </div>
              )}
              <button
                type="button"
                className="ml-detail-frozen-artist"
                onClick={() => onPush("classical-composer", data.work.composer_artist_id)}
              >
                {resolveDisplayName(data.work.composer_display_name, data.work.composer_canonical_name, "作曲家")} ›
              </button>
              <div className="ml-detail-frozen-id">
                {[cat, data.work.composition_year_text, data.work.key_signature]
                  .filter(Boolean)
                  .join(" · ")}
              </div>
            </div>
          </div>

          <div className="ml-detail-frozen-digital">
            <span>
              {data.recordings.length} 录音 · {totalReleaseCount} 实体
            </span>
            <span className="ml-today-ownership-right">
              <span>{bestDigitalInfo.spec}</span>
              <AudioStatusDot status={bestDigitalInfo.status} onToast={onToast} />
            </span>
          </div>
        </div>
      )}

      <div ref={scrollRef} className="ml-detail-scroll">
        {error && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 64 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-title">加载失败</div>
            <div className="ml-empty-sub">{error}</div>
          </div>
        )}
        {!error && !data && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 80 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-sub">正在读取古典作品与录音版本…</div>
          </div>
        )}

        {data && (
          <div className="ml-detail-sec is-first">
            <div className="ml-detail-sec-head">
              <span className="ml-detail-sec-title">我的录音收藏</span>
              {data.recordings.length >= 2 ? (
                <button
                  type="button"
                  className="ml-md-btn is-quiet"
                  style={{ padding: "4px 10px", fontSize: 11.5 }}
                  onClick={() => setCompareOpen(true)}
                >
                  听音指引
                </button>
              ) : (
                <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)" }}>
                  {data.recordings.length} 录音
                </span>
              )}
            </div>

            <div>
              {data.recordings.map((rec) => {
                const isExp = Boolean(expandedMap[rec.recording_id]);
                const dig = recDigitalInfo(rec);
                const rCover = rec.releases.find((rel) => rel.cover_url)?.cover_url ?? null;
                const primaryLabel = rec.releases[0]?.label ?? "";
                return (
                  <div key={rec.recording_id} className="ml-rec-item">
                    <button
                      type="button"
                      className="ml-rec-header"
                      onClick={() =>
                        setExpandedMap((prev) => ({
                          ...prev,
                          [rec.recording_id]: !prev[rec.recording_id],
                        }))
                      }
                    >
                      <div className="ml-rec-cover">
                        {rCover ? (
                          <img src={toCoverThumbUrl(rCover, 300) ?? undefined} alt="" loading="lazy" />
                        ) : (
                          <div className="ml-vinyl-empty" style={{ padding: 4 }} />
                        )}
                      </div>
                      <div style={{ minWidth: 0, flex: 1 }}>
                        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                          <span className="ml-rec-year">
                            {rec.recording_year_start ?? rec.recording_date_text ?? "年份未注"}
                            {rec.is_live && (
                              <span style={{ color: "var(--live)" }}> · Live</span>
                            )}
                            {rec.is_excerpt && (
                              <span style={{ color: "var(--amber)" }}> · 节选</span>
                            )}
                          </span>
                          <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)" }}>
                            {primaryLabel}
                          </span>
                        </div>
                        <div className="ml-rec-perf">
                          {rec.performers.map((p) => p.name).join(" · ") || "未署名演绎"}
                        </div>
                        {rec.recording_venue && (
                          <div className="ml-rec-orch">{rec.recording_venue}</div>
                        )}
                        <div className="ml-cl-credit-chips">
                          {rec.performers.map((p, pIdx) => {
                            const key = p.artist_id ?? `name:${p.name.toLowerCase()}`;
                            return (
                              <span
                                key={`${key}-${pIdx}`}
                                role="button"
                                tabIndex={0}
                                className="ml-cl-credit-chip"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onPush("classical-performer", key);
                                }}
                                onKeyDown={(e) => {
                                  if (e.key === "Enter" || e.key === " ") {
                                    e.preventDefault();
                                    e.stopPropagation();
                                    onPush("classical-performer", key);
                                  }
                                }}
                              >
                                <span className="ml-r-lbl">{ROLE_LABELS[p.role] ?? p.role}</span>
                                <span>{p.name}</span>
                              </span>
                            );
                          })}
                        </div>
                        <div className="ml-rec-meta-row">
                          <span>{rec.releases.length} 份馆藏版本</span>
                          <span className="ml-today-ownership-right">
                            <span>{dig.spec}</span>
                            <AudioStatusDot status={dig.status} onToast={onToast} />
                          </span>
                        </div>
                      </div>
                    </button>

                    {isExp && (
                      <div className="ml-rec-body">
                        {rec.personal_note && (
                          <div style={{ fontSize: 12.5, lineHeight: 1.65, color: "var(--text-2)", marginBottom: 10 }}>
                            {rec.personal_note}
                          </div>
                        )}
                        {rec.releases.map((rel) => (
                          <button
                            key={rel.release_id}
                            type="button"
                            className="ml-rel-tap-row"
                            onClick={() => setActiveReleaseCtx({ rec, rel })}
                          >
                            <div style={{ minWidth: 0 }}>
                              <div style={{ fontWeight: 620, color: "var(--text)" }}>{rel.title}</div>
                              <div className="ml-mono" style={{ fontSize: 10.5, color: "var(--text-3)", marginTop: 2 }}>
                                {[rel.format, rel.catalog_number, rel.is_box_set ? "盒装" : ""]
                                  .filter(Boolean)
                                  .join(" · ")}
                              </div>
                            </div>
                            <span style={{ color: "var(--text-3)", flexShrink: 0 }}>›</span>
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </div>

      {/* Dual-Select 4-Row Listening Guide Comparison Sheet */}
      <BottomSheet
        open={Boolean(compareOpen && data && data.recordings.length >= 2 && cmpRecA && cmpRecB)}
        onClose={() => setCompareOpen(false)}
        ariaLabel="听音指引对比"
      >
        {data && cmpRecA && cmpRecB && (
          <>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
            <div className="ml-serif" style={{ fontSize: 18, fontWeight: 680 }}>
              {resolveDisplayName(data.work.composer_display_name, data.work.composer_canonical_name, "作曲家")} · {data.work.title}
            </div>
            <button type="button" className="ml-md-btn is-quiet" onClick={() => setCompareOpen(false)}>
              ✕
            </button>
          </div>
          <div className="ml-cmp-select-row">
            <select
              id="ml-compare-rec-a"
              name="compare_recording_a"
              className="ml-cmp-select"
              value={cmpRecA.recording_id}
              onChange={(e) => setCmpIdA(e.target.value)}
              aria-label="对比录音版本 A"
            >
              {data.recordings.map((r) => (
                <option key={r.recording_id} value={r.recording_id} disabled={r.recording_id === cmpRecB.recording_id}>
                  {r.recording_year_start ?? "—"} · {r.performers[0]?.name ?? "演绎"}
                </option>
              ))}
            </select>
            <select
              id="ml-compare-rec-b"
              name="compare_recording_b"
              className="ml-cmp-select"
              value={cmpRecB.recording_id}
              onChange={(e) => setCmpIdB(e.target.value)}
              aria-label="对比录音版本 B"
            >
              {data.recordings.map((r) => (
                <option key={r.recording_id} value={r.recording_id} disabled={r.recording_id === cmpRecA.recording_id}>
                  {r.recording_year_start ?? "—"} · {r.performers[0]?.name ?? "演绎"}
                </option>
              ))}
            </select>
          </div>
          <div className="ml-cmp-grid">
            <div className="ml-cmp-row-label">听感定位</div>
            <div className="ml-cmp-cell">{cmpRecA.personal_note || "—"}</div>
            <div className="ml-cmp-cell">{cmpRecB.personal_note || "—"}</div>

            <div className="ml-cmp-row-label">演绎与地点</div>
            <div className="ml-cmp-cell">
              {cmpRecA.performers.map((p) => p.name).join(" · ") || "—"}
              {cmpRecA.recording_venue && (
                <div style={{ color: "var(--text-3)", fontSize: 11, marginTop: 4 }}>{cmpRecA.recording_venue}</div>
              )}
            </div>
            <div className="ml-cmp-cell">
              {cmpRecB.performers.map((p) => p.name).join(" · ") || "—"}
              {cmpRecB.recording_venue && (
                <div style={{ color: "var(--text-3)", fontSize: 11, marginTop: 4 }}>{cmpRecB.recording_venue}</div>
              )}
            </div>

            <div className="ml-cmp-row-label">馆藏版本</div>
            <div className="ml-cmp-cell ml-mono" style={{ fontSize: 11 }}>
              {cmpRecA.releases.map((x) => `${x.format ?? ""} ${x.catalog_number ?? x.title}`).join(" / ")}
            </div>
            <div className="ml-cmp-cell ml-mono" style={{ fontSize: 11 }}>
              {cmpRecB.releases.map((x) => `${x.format ?? ""} ${x.catalog_number ?? x.title}`).join(" / ")}
            </div>

            <div className="ml-cmp-row-label">数字音源</div>
            <div className="ml-cmp-cell ml-mono" style={{ fontSize: 11 }}>
              {recDigitalInfo(cmpRecA).spec}
            </div>
            <div className="ml-cmp-cell ml-mono" style={{ fontSize: 11 }}>
              {recDigitalInfo(cmpRecB).spec}
            </div>
          </div>
          </>
        )}
      </BottomSheet>

      {/* Classical Release Detail Sheet (Cover + 3-Group KV + Tracklist with Movement Highlight) */}
      <BottomSheet
        open={Boolean(activeReleaseCtx && data)}
        onClose={() => setActiveReleaseCtx(null)}
        ariaLabel="馆藏版本详情"
      >
      {renderedReleaseCtx && data && (() => {
        const rel = renderedReleaseCtx.rel;
        const sheetCover = rel.cover_url || firstCover;
        const fmtDur = (ms?: number | null) => {
          if (!ms || ms <= 0) return "";
          const totalSec = Math.round(ms / 1000);
          return `${Math.floor(totalSec / 60)}:${String(totalSec % 60).padStart(2, "0")}`;
        };
        const isTrackInRec = (discNum: number, trackNum: number) => {
          if (rel.track_start == null && rel.track_end == null) return false;
          const ds = rel.disc_start ?? discNum;
          const de = rel.disc_end ?? ds;
          if (discNum < ds || discNum > de) return false;
          const ts = discNum === ds && rel.track_start != null ? rel.track_start : 1;
          const te = discNum === de && rel.track_end != null ? rel.track_end : Number.MAX_SAFE_INTEGER;
          return trackNum >= ts && trackNum <= te;
        };
        return (
          <>
            <div className="ml-rel-sheet-head">
              <div className="ml-rel-sheet-cover">
                {sheetCover ? (
                  <img src={toCoverThumbUrl(sheetCover, 600) ?? undefined} alt={rel.title} />
                ) : (
                  <div className="ml-vinyl-empty" style={{ padding: 6 }} />
                )}
              </div>
              <div style={{ minWidth: 0, flex: 1 }}>
                <div className="ml-mono" style={{ fontSize: 11, color: "var(--cl-accent)" }}>
                  {[
                    resolveDisplayName(data.work.composer_display_name, data.work.composer_canonical_name, "作曲家"),
                    cat,
                    renderedReleaseCtx.rec.recording_year_start,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </div>
                <div className="ml-serif" style={{ fontSize: 17, fontWeight: 720, marginTop: 3, lineHeight: 1.28 }}>
                  {rel.title}
                </div>
                {rel.edition_note && (
                  <div style={{ fontSize: 11.5, color: "var(--text-3)", marginTop: 3 }}>
                    {rel.edition_note}
                  </div>
                )}
              </div>
              <button type="button" className="ml-md-btn is-quiet" onClick={() => setActiveReleaseCtx(null)}>
                ✕
              </button>
            </div>

            <div className="ml-detail-meta-group is-first">
              <div className="ml-detail-group-label">版本身份</div>
              <div className="ml-kv-row">
                <span className="ml-kv-k">介质规格</span>
                <span className="ml-kv-v ml-mono">{rel.format || "—"}</span>
              </div>
              <div className="ml-kv-row">
                <span className="ml-kv-k">厂牌</span>
                <span className="ml-kv-v">{rel.label || "—"}</span>
              </div>
              <div className="ml-kv-row">
                <span className="ml-kv-k">目录号</span>
                <span className="ml-kv-v ml-mono">{rel.catalog_number || "—"}</span>
              </div>
              {rel.is_box_set && (
                <div className="ml-kv-row">
                  <span className="ml-kv-k">盒装规模</span>
                  <span className="ml-kv-v ml-mono">{rel.disc_count ?? "?"} 碟</span>
                </div>
              )}
            </div>

            <div className="ml-detail-meta-group">
              <div className="ml-detail-group-label">发行信息</div>
              <div className="ml-kv-row">
                <span className="ml-kv-k">本版年份</span>
                <span className="ml-kv-v ml-mono">{rel.release_year ?? "—"}</span>
              </div>
              <div className="ml-kv-row">
                <span className="ml-kv-k">发行地区</span>
                <span className="ml-kv-v ml-mono">{rel.country || "—"}</span>
              </div>
            </div>

            <div className="ml-detail-meta-group">
              <div className="ml-detail-group-label">收藏状态</div>
              {rel.items.map((it) => (
                <div key={it.id}>
                  <div className="ml-kv-row">
                    <span className="ml-kv-k">{it.kind === "physical" ? "实体品相" : "数字状态"}</span>
                    <span className="ml-kv-v ml-mono">{it.condition || it.status}</span>
                  </div>
                  {it.shelf_location && (
                    <div className="ml-kv-row">
                      <span className="ml-kv-k">柜位</span>
                      <span className="ml-kv-v ml-mono">{it.shelf_location}</span>
                    </div>
                  )}
                  {it.acquired_on && (
                    <div className="ml-kv-row">
                      <span className="ml-kv-k">入藏时间</span>
                      <span className="ml-kv-v ml-mono">{formatAcquiredYM(it.acquired_on) || it.acquired_on}</span>
                    </div>
                  )}
                  {it.notes && (
                    <div className="ml-kv-row">
                      <span className="ml-kv-k">备注</span>
                      <span className="ml-kv-v">{it.notes}</span>
                    </div>
                  )}
                </div>
              ))}
            </div>

            {rel.tracks && rel.tracks.length > 0 && (
              <div className="ml-detail-meta-group">
                <div className="ml-detail-group-label">
                  专辑曲目（{rel.tracks.length} 轨
                  {rel.track_start != null && rel.track_end != null
                    ? ` · 本录音 ${rel.track_start}–${rel.track_end}`
                    : ""}
                  ）
                </div>
                <div style={{ display: "flex", flexDirection: "column", marginTop: 4 }}>
                  {rel.tracks.map((tr) => {
                    const inRec = isTrackInRec(tr.disc_number || 1, tr.track_number);
                    return (
                      <div
                        key={`${tr.disc_number}-${tr.track_number}`}
                        className={`ml-cl-track-row ${inRec ? "is-in-recording" : ""}`}
                      >
                        <span className="ml-mono" style={{ width: 22, flexShrink: 0, fontSize: 11, color: "var(--text-3)" }}>
                          {String(tr.track_number).padStart(2, "0")}
                        </span>
                        <span style={{ flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis" }}>
                          {tr.title}
                        </span>
                        {inRec && <span className="ml-cl-track-badge">本录音</span>}
                        {tr.duration_ms ? (
                          <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)", flexShrink: 0 }}>
                            {fmtDur(tr.duration_ms)}
                          </span>
                        ) : null}
                      </div>
                    );
                  })}
                </div>
              </div>
            )}
          </>
        );
      })()}
      </BottomSheet>

      <DetailFloatingDock
        onPop={onPop}
        onClearAll={onClearAll}
        jump={
          data
            ? {
                label: "作曲家作品集",
                onClick: () => onPush("classical-composer", data.work.composer_artist_id),
              }
            : null
        }
      />
    </>
  );
}

// ── 4) Classical Composer Detail (Frameless Serif Archive + 2-Col Works) ────

function ClassicalComposerDetailView({
  mode,
  composerId,
  scrollRef,
  onPop,
  onClearAll,
  onPush,
  onSelectHall,
}: {
  mode: DataSourceMode;
  composerId: string;
  scrollRef: React.RefObject<HTMLDivElement>;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
  onSelectHall: (view: MobileViewId) => void;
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
      <div
        ref={scrollRef}
        className="ml-detail-scroll"
        style={{
          background: "transparent",
          paddingTop: "calc(var(--safe-top) + 18px)",
        }}
      >
        {error && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 64 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-title">加载失败</div>
            <div className="ml-empty-sub">{error}</div>
          </div>
        )}
        {!error && !data && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 80 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-sub">正在读取作曲家作品目录…</div>
          </div>
        )}

        {data && (
          <>
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 8 }}>
              <span className="ml-mono" style={{ fontSize: 11, color: "var(--cl-accent)", letterSpacing: "0.04em" }}>
                作曲家档案
              </span>
              <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)" }}>
                {data.composer.era ? ERA_LABELS[data.composer.era] ?? data.composer.era : "古典"}
                {data.composer.birth_year
                  ? ` · ${data.composer.birth_year}–${data.composer.death_year ?? ""}`
                  : ""}
              </span>
            </div>
            <div className="ml-serif" style={{ fontSize: 24, fontWeight: 700, color: "var(--text)" }}>
              {resolveDisplayName(data.composer.display_name, data.composer.canonical_name, "作曲家")}
            </div>
            <div style={{ fontSize: 13, color: "var(--text-2)", marginTop: 4 }}>
              {[
                data.composer.canonical_name &&
                data.composer.canonical_name !==
                  resolveDisplayName(data.composer.display_name, data.composer.canonical_name, "作曲家")
                  ? data.composer.canonical_name
                  : "",
                `${data.works.length} 作品`,
              ]
                .filter(Boolean)
                .join(" · ")}
            </div>
            {data.composer.bio_short && (
              <div
                style={{
                  fontSize: 13,
                  lineHeight: 1.65,
                  color: "var(--text-2)",
                  marginTop: 12,
                  paddingTop: 12,
                  borderTop: "1px solid var(--hairline)",
                }}
              >
                {data.composer.bio_short}
              </div>
            )}

            <div className="ml-pop-grid-2" style={{ marginTop: 20 }}>
              {data.works.map((w) => {
                const cat = formatCatalogueCode(w.catalogue_system, w.catalogue_number);
                return (
                  <button
                    key={w.work_id}
                    type="button"
                    className="ml-pop-tile"
                    onClick={() => onPush("classical-work", w.work_id)}
                  >
                    <div className="ml-pop-tile-cover">
                      {w.cover_url ? (
                        <img
                          src={toCoverThumbUrl(w.cover_url, 300) ?? undefined}
                          alt={w.title}
                          loading="lazy"
                        />
                      ) : (
                        <div className="ml-vinyl-empty" style={{ padding: 12 }}>
                          <div className="ml-vinyl-empty-label">
                            {cat && (
                              <div className="ml-mono" style={{ fontSize: 10, color: "var(--cl-accent)" }}>
                                {cat}
                              </div>
                            )}
                            <div className="ml-serif" style={{ fontSize: 13.5, fontWeight: 700, lineHeight: 1.25 }}>
                              {w.title}
                            </div>
                          </div>
                        </div>
                      )}
                    </div>
                    <div className="ml-pop-tile-title ml-serif">{w.title}</div>
                    <div className="ml-pop-tile-sub">{cat || w.original_title || "作品"}</div>
                    <div className="ml-pop-tile-meta">
                      <span>{w.recording_count} 录音</span>
                      {w.composition_year_text && <span>· {w.composition_year_text}</span>}
                    </div>
                  </button>
                );
              })}
            </div>
          </>
        )}
      </div>

      <DetailFloatingDock
        onPop={onPop}
        onClearAll={onClearAll}
        jump={{ label: "古典馆", onClick: () => onSelectHall("classical") }}
      />
    </>
  );
}

// ── 5) Classical Performer Detail (Frameless Serif Archive + Hairline List) ─

function ClassicalPerformerDetailView({
  mode,
  performerKey,
  scrollRef,
  onPop,
  onClearAll,
  onPush,
  onSelectHall,
  onToast,
}: {
  mode: DataSourceMode;
  performerKey: string;
  scrollRef: React.RefObject<HTMLDivElement>;
  onPop: () => void;
  onClearAll: () => void;
  onPush: (type: NavEntryType, id: string) => void;
  onSelectHall: (view: MobileViewId) => void;
  onToast: (msg: string) => void;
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
      <div
        ref={scrollRef}
        className="ml-detail-scroll"
        style={{
          background: "transparent",
          paddingTop: "calc(var(--safe-top) + 18px)",
        }}
      >
        {error && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 64 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-title">加载失败</div>
            <div className="ml-empty-sub">{error}</div>
          </div>
        )}
        {!error && !data && (
          <div className="ml-empty-stage" style={{ height: "auto", paddingTop: 80 }}>
            <div className="ml-empty-rule" />
            <div className="ml-empty-sub">正在读取演绎者档案…</div>
          </div>
        )}

        {data && (
          <>
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 8 }}>
              <span className="ml-mono" style={{ fontSize: 11, color: "var(--cl-accent)", letterSpacing: "0.04em" }}>
                演绎者档案
              </span>
              <span className="ml-cl-role-tag">
                {data.performer.roles.map((r) => ROLE_LABELS[r] ?? r).join(" · ")}
              </span>
            </div>
            <div className="ml-serif" style={{ fontSize: 24, fontWeight: 700, color: "var(--text)" }}>
              {data.performer.name}
            </div>
            <div
              className="ml-mono"
              style={{
                fontSize: 12,
                color: "var(--cl-accent)",
                marginTop: 8,
                paddingBottom: 14,
                borderBottom: "1px solid var(--hairline)",
              }}
            >
              馆藏 {data.performer.recording_count} 录音 · {data.performer.release_count} 实体
              {data.performer.box_set_count > 0 ? ` · 含 ${data.performer.box_set_count} 套盒装` : ""}
            </div>

            <div style={{ marginTop: 4 }}>
              {data.recordings.map((rec) => {
                const cat = formatCatalogueCode(rec.catalogue_system, rec.catalogue_number);
                const relSummary = rec.releases
                  .map((r) => `${r.format ?? ""}${r.is_box_set ? " (盒装)" : ""}`.trim())
                  .filter(Boolean)
                  .join(" / ");
                return (
                  <button
                    key={rec.recording_id}
                    type="button"
                    className="ml-cl-rec-row-card"
                    onClick={() => onPush("classical-work", rec.work_id)}
                  >
                    <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", gap: 8 }}>
                      <div className="ml-serif" style={{ fontSize: 15.5, fontWeight: 700, color: "var(--text)" }}>
                        {rec.composer_display_name} · {rec.work_title}
                      </div>
                      <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)", flexShrink: 0 }}>
                        {rec.recording_year_start ?? ""}
                        {rec.is_live ? " · Live" : ""}
                      </span>
                    </div>
                    <div style={{ fontSize: 12.5, color: "var(--text-2)", marginTop: 3 }}>
                      {[cat, rec.recording_venue].filter(Boolean).join(" · ")}
                    </div>
                    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, marginTop: 6 }}>
                      <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)" }}>
                        {relSummary || `${rec.releases.length} 发行版`}
                      </span>
                      <AudioStatusDot status="none" onToast={onToast} />
                    </div>
                  </button>
                );
              })}
            </div>
          </>
        )}
      </div>

      <DetailFloatingDock
        onPop={onPop}
        onClearAll={onClearAll}
        jump={{ label: "古典馆", onClick: () => onSelectHall("classical") }}
      />
    </>
  );
}
