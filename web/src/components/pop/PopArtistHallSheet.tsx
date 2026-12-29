import { useEffect, useRef, useState } from "react";
import { ChevronRight, X } from "lucide-react";
import type { PopAlbum, PopArtistCertification } from "../../lib/popGalleryAdapter";
import { makeArtistAlbumKey } from "../../lib/popStorage";
import { PopArtistBadges } from "./PopArtistBadges";

export type PopArtistHallSheetProps = {
  artist: string | null;
  cert: PopArtistCertification | null;
  heroCoverUrl?: string;
  isLiveMode: boolean;
  celebrating: boolean;
  wishlist: Record<string, boolean>;
  onClose: () => void;
  onJumpToAlbum: (albumId: string) => void;
  onToggleWishlist: (artist: string, title: string) => void;
  onCompleteSyntheticAlbum: (artist: string, title: string) => void;
};

/**
 * 艺人收藏殿堂（Artist Hall）：
 * - 顶部暗调黑白/双色调艺人视觉头图（录音室全集达成后平滑转为暖暗金双色调 + 金属扫光）
 * - 仅统计录音室专辑（剔除精选集/单曲/现场）
 * - live 模式下若无 MusicBrainz 总目接口，仅诚实展示当前已收专辑与已有校验铭牌，不伪造 total
 */
export function PopArtistHallSheet({
  artist,
  cert,
  heroCoverUrl,
  isLiveMode,
  celebrating,
  wishlist,
  onClose,
  onJumpToAlbum,
  onToggleWishlist,
  onCompleteSyntheticAlbum,
}: PopArtistHallSheetProps) {
  const isOpen = artist !== null && cert !== null;
  const [rendered, setRendered] = useState<{
    artist: string;
    cert: PopArtistCertification;
    heroCoverUrl?: string;
  } | null>(
    artist && cert ? { artist, cert, heroCoverUrl } : null
  );

  const panelRef = useRef<HTMLDivElement | null>(null);
  const closeBtnRef = useRef<HTMLButtonElement | null>(null);
  const dragRef = useRef<{
    pointerId: number;
    startY: number;
    lastY: number;
    lastTime: number;
    velocityY: number;
  } | null>(null);

  useEffect(() => {
    if (artist && cert) {
      setRendered({ artist, cert, heroCoverUrl });
    }
  }, [artist, cert, heroCoverUrl]);

  useEffect(() => {
    if (!isOpen) return;
    closeBtnRef.current?.focus({ preventScroll: true });
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isOpen, onClose]);

  const handleGrabDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement).closest("button")) return;
    dragRef.current = {
      pointerId: e.pointerId,
      startY: e.clientY,
      lastY: e.clientY,
      lastTime: performance.now(),
      velocityY: 0,
    };
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // ignore
    }
  };

  const handleGrabMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = dragRef.current;
    const panel = panelRef.current;
    if (!g || !panel || g.pointerId !== e.pointerId) return;

    const now = performance.now();
    const dt = Math.max(now - g.lastTime, 8);
    if (e.clientY !== g.lastY) {
      g.velocityY = ((e.clientY - g.lastY) / dt) * 1000;
      g.lastY = e.clientY;
      g.lastTime = now;
    }

    const dy = Math.max(0, e.clientY - g.startY);
    panel.style.transition = "none";
    panel.style.transform = `translate3d(0, ${dy}px, 0)`;
  };

  const handleGrabEnd = (
    e: React.PointerEvent<HTMLDivElement>,
    cancelled: boolean
  ) => {
    const g = dragRef.current;
    const panel = panelRef.current;
    if (!g || g.pointerId !== e.pointerId) return;
    dragRef.current = null;

    if (panel) {
      panel.style.transition = "";
      panel.style.transform = "";
    }

    const dy = e.clientY - g.startY;
    const rested = performance.now() - g.lastTime > 50;
    const velocity = cancelled || rested ? 0 : g.velocityY;
    const flickedBack = velocity < -180;

    if (!cancelled && !flickedBack && (dy > 96 || velocity > 480)) {
      onClose();
    }
  };

  const active = isOpen && artist && cert ? { artist, cert, heroCoverUrl } : rendered;
  const activeCert = active?.cert;

  return (
    <div
      role="dialog"
      aria-modal={isOpen ? "true" : undefined}
      aria-hidden={!isOpen}
      aria-label={active ? `${active.artist} 收藏殿堂` : "艺人收藏殿堂"}
      className={`pop-sheet-backdrop ${isOpen ? "is-open" : ""}`}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="pop-sheet-panel" ref={panelRef}>
        <div
          className="pop-sheet-grab-zone"
          onPointerDown={handleGrabDown}
          onPointerMove={handleGrabMove}
          onPointerUp={(e) => handleGrabEnd(e, false)}
          onPointerCancel={(e) => handleGrabEnd(e, true)}
        >
          <div className="pop-sheet-grabber" aria-hidden="true" />
        </div>

        {active && activeCert && (
          <div className="pop-sheet-scroll">
            {/* 暗调黑白 / 暖金双色调艺人头图 */}
            <div
              className={`pop-artist-hero ${
                activeCert.studioComplete ? "is-complete" : ""
              } ${celebrating ? "is-sweeping" : ""}`}
            >
              {active.heroCoverUrl && (
                <div
                  className="pop-artist-hero-bg"
                  style={{ backgroundImage: `url("${active.heroCoverUrl}")` }}
                  aria-hidden="true"
                />
              )}
              <div className="pop-artist-hero-scrim" aria-hidden="true" />

              <div className="pop-artist-hero-content">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <h3
                      className={`text-2xl font-semibold tracking-tight flex flex-wrap items-center gap-2 ${
                        activeCert.studioComplete
                          ? "text-[#DFC28C]"
                          : "text-[#F4F5F8]"
                      }`}
                    >
                      <span className="break-words">{active.artist}</span>
                      <PopArtistBadges cert={activeCert} />
                    </h3>
                    <p className="mt-1.5 text-xs text-[#CBD2DF] pop-tabular">
                      {activeCert.hasDiscographyCatalog &&
                      activeCert.totalStudioCount !== null
                        ? `录音室专辑进度：${activeCert.ownedStudioCount} / ${activeCert.totalStudioCount}`
                        : `当前账本已收 ${activeCert.ownedStudioCount} 张`}
                    </p>
                  </div>

                  <button
                    ref={closeBtnRef}
                    type="button"
                    onClick={onClose}
                    aria-label="关闭艺人收藏殿堂"
                    className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-white/15 bg-[#12141A]/80 text-[#F4F5F8] transition-transform duration-150 active:scale-95 focus-visible:outline-2 focus-visible:outline-[#F4F5F8]"
                  >
                    <X className="h-4 w-4" aria-hidden="true" />
                  </button>
                </div>

                {(activeCert.studioComplete ||
                  activeCert.vinylComplete ||
                  activeCert.losslessVerified) && (
                  <div className="mt-3 flex flex-wrap gap-2">
                    {activeCert.studioComplete && (
                      <span className="pop-hero-chip is-gold">录音室全集</span>
                    )}
                    {activeCert.vinylComplete && (
                      <span className="pop-hero-chip is-amber">黑胶全集</span>
                    )}
                    {activeCert.losslessVerified && (
                      <span className="pop-hero-chip is-silver">
                        数字无损全校验
                      </span>
                    )}
                  </div>
                )}
              </div>
            </div>

            {/* 录音室总目列表（仅在有权威/合成总目时展示） */}
            {activeCert.hasDiscographyCatalog &&
              activeCert.studioEntries.length > 0 && (
                <section aria-label="录音室专辑目录">
                  <h4 className="pop-section-title">录音室专辑</h4>
                  <div className="flex flex-col gap-2.5">
                    {activeCert.studioEntries.map((entry) => {
                      const wishKey = makeArtistAlbumKey(
                        active.artist,
                        entry.title
                      );
                      const wished =
                        Boolean(wishlist[wishKey]) ||
                        Boolean(
                          activeCert.wishlistItems?.some(
                            (wl) =>
                              wl.work_title.trim().toLowerCase() ===
                              entry.title.trim().toLowerCase()
                          )
                        );

                      if (entry.owned) {
                        return (
                          <button
                            key={wishKey}
                            type="button"
                            className="pop-discog-row is-owned"
                            onClick={() => {
                              if (entry.albumId) {
                                onClose();
                                onJumpToAlbum(entry.albumId);
                              }
                            }}
                          >
                            <div className="min-w-0 flex-1 text-left">
                              <div className="text-sm font-medium text-[#F4F5F8] truncate">
                                {entry.title}
                              </div>
                              <div className="mt-0.5 text-xs text-[#9CA4B6] pop-tabular">
                                {entry.year !== undefined
                                  ? `${entry.year} · 已收藏`
                                  : "已收藏"}
                              </div>
                            </div>
                            {entry.albumId && (
                              <ChevronRight
                                className="h-4 w-4 shrink-0 text-[#7A8296]"
                                aria-hidden="true"
                              />
                            )}
                          </button>
                        );
                      }

                      return (
                        <div key={wishKey} className="pop-discog-row">
                          <div className="min-w-0 flex-1">
                            <div className="text-sm text-[#CBD2DF] truncate">
                              {entry.title}
                            </div>
                            <div className="mt-0.5 text-xs text-[#7A8296] pop-tabular">
                              {entry.year !== undefined
                                ? `${entry.year} · 未收藏`
                                : "未收藏"}
                            </div>
                          </div>

                          <div className="flex shrink-0 items-center gap-2">
                            <button
                              type="button"
                              className={`pop-hall-chip-btn ${
                                wished ? "is-wished" : ""
                              }`}
                              aria-pressed={wished}
                              onClick={() =>
                                onToggleWishlist(active.artist, entry.title)
                              }
                            >
                              {wished ? "已想收" : "+ 想收"}
                            </button>
                            {!isLiveMode && (
                              <button
                                type="button"
                                className="pop-hall-chip-btn is-gold"
                                onClick={() =>
                                  onCompleteSyntheticAlbum(
                                    active.artist,
                                    entry.title
                                  )
                                }
                              >
                                补齐
                              </button>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </section>
              )}

            {/* 其他在藏专辑（live 模式全部已收 / synthetic 非录音室现场等） */}
            {activeCert.otherOwnedAlbums.length > 0 && (
              <section
                aria-label={
                  activeCert.hasDiscographyCatalog
                    ? "其他在藏记录"
                    : "已收藏专辑"
                }
              >
                <h4 className="pop-section-title">
                  {activeCert.hasDiscographyCatalog
                    ? "其他在藏记录（不计入录音室全集）"
                    : "已收藏专辑"}
                </h4>
                <div className="flex flex-col gap-2.5">
                  {activeCert.otherOwnedAlbums.map((alb: PopAlbum) => (
                    <button
                      key={alb.id}
                      type="button"
                      className="pop-discog-row is-owned"
                      onClick={() => {
                        onClose();
                        onJumpToAlbum(alb.id);
                      }}
                    >
                      <div className="min-w-0 flex-1 text-left">
                        <div className="text-sm font-medium text-[#F4F5F8] truncate">
                          {alb.title}
                        </div>
                        {alb.year !== undefined && (
                          <div className="mt-0.5 text-xs text-[#9CA4B6] pop-tabular">
                            {alb.year}
                          </div>
                        )}
                      </div>
                      <ChevronRight
                        className="h-4 w-4 shrink-0 text-[#7A8296]"
                        aria-hidden="true"
                      />
                    </button>
                  ))}
                </div>
              </section>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
