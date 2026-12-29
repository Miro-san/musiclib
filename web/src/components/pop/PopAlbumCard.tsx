import { useEffect, useRef, useState } from "react";
import { Check, ChevronRight, Disc3, FileText } from "lucide-react";
import type {
  PopAlbum,
  PopArtistCertification,
  PopFormatCategory,
  PopTodayCardMeta,
} from "../../lib/popGalleryAdapter";
import type { Track } from "../../types/collection";
import { PopArtistBadges } from "./PopArtistBadges";
import { PopDustVeil } from "./PopDustVeil";
import { useCoverParallax } from "./useCoverParallax";

export type PopAlbumCardProps = {
  album: PopAlbum;
  index: number;
  priority: boolean;
  parallaxEnabled: boolean;
  editorial?: PopTodayCardMeta;
  artistCert?: PopArtistCertification;
  dustCleared?: boolean;
  soundEnabled: boolean;
  onClearDust?: (albumId: string) => void;
  onOpenArtist: (artist: string) => void;
  onOpenZoom: (
    album: PopAlbum,
    initialFormat: PopFormatCategory | null,
    sourceRect: DOMRect | null
  ) => void;
  onOpenRelease: (album: PopAlbum) => void;
  onOpenLyrics?: (album: PopAlbum, track: Track) => void;
  registerSwipeTarget: (albumId: string, el: HTMLDivElement | null) => void;
  registerCoverEl: (albumId: string, el: HTMLElement | null) => void;
};

/**
 * 流行馆单页单卡：
 * - 单一暗色封面卡片，无多层套盒阴影、无自动卷边、无说明文案
 * - 点击封面原位 3D 翻转查看曲目表（reduced-motion 降级为淡入淡出）
 * - 点击介质胶囊直接原位 Zoom 展开个人收藏层并自动展开对应介质
 * - 点击专辑名弹出客观「制作与发行档案」Sheet
 */
export function PopAlbumCard({
  album,
  index,
  priority,
  parallaxEnabled,
  editorial,
  artistCert,
  dustCleared = false,
  soundEnabled,
  onClearDust,
  onOpenArtist,
  onOpenZoom,
  onOpenRelease,
  onOpenLyrics,
  registerSwipeTarget,
  registerCoverEl,
}: PopAlbumCardProps) {
  const [flipped, setFlipped] = useState(false);
  const [imgFailed, setImgFailed] = useState(false);
  const coverFaceRef = useRef<HTMLDivElement | null>(null);
  const tiltRef = useRef<HTMLDivElement | null>(null);
  const sheenRef = useRef<HTMLDivElement | null>(null);

  const isDusty =
    editorial?.type === "long_unplayed" &&
    !dustCleared &&
    editorial.unplayedDays !== undefined;
  const isGoldCard =
    editorial?.type === "set_completed" || Boolean(artistCert?.studioComplete);

  useCoverParallax({
    enabled: parallaxEnabled && !flipped && !isDusty,
    tiltRef,
    sheenRef,
  });

  useEffect(() => {
    setImgFailed(false);
  }, [album.coverUrl]);

  useEffect(() => {
    registerCoverEl(album.id, coverFaceRef.current);
    return () => registerCoverEl(album.id, null);
  }, [album.id, registerCoverEl]);

  const showCoverImg = Boolean(album.coverUrl) && !imgFailed;

  const handleOpenZoomWithFormat = (format: PopFormatCategory) => {
    const rect = coverFaceRef.current?.getBoundingClientRect() ?? null;
    onOpenZoom(album, format, rect);
  };

  return (
    <article
      className="pop-album-slide"
      data-album-id={album.id}
      data-slide-index={index}
      aria-label={album.artist ? `${album.title} — ${album.artist}` : album.title}
    >
      <div className="pop-slide-inner">
        {editorial && (
          <div className="pop-editorial-strip">
            <div
              className={`pop-editorial-badge ${
                editorial.type === "set_completed" ? "is-gold" : ""
              }`}
            >
              <span className="pop-editorial-dot" aria-hidden="true" />
              <span>{editorial.badgeLabel}</span>
            </div>
            <p className="pop-editorial-headline">{editorial.headline}</p>
          </div>
        )}

        {/* 封面舞台 */}
        <div className="pop-cover-slot">
          <div
            className="pop-swipe-target"
            ref={(el) => registerSwipeTarget(album.id, el)}
          >
            <div className="pop-tilt-wrap" ref={tiltRef}>
              <div className="pop-flip-stage">
                <div
                  role="button"
                  tabIndex={0}
                  className={`pop-flip-inner ${flipped ? "is-flipped" : ""}`}
                  aria-pressed={flipped}
                  aria-label={
                    flipped
                      ? `翻转回《${album.title}》封面`
                      : `查看《${album.title}》曲目表`
                  }
                  onClick={(e) => {
                    if ((e.target as HTMLElement).closest(".pop-track-lyric-btn")) {
                      return;
                    }
                    setFlipped((prev) => !prev);
                  }}
                  onKeyDown={(e) => {
                    if ((e.target as HTMLElement).closest(".pop-track-lyric-btn")) {
                      return;
                    }
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      setFlipped((prev) => !prev);
                    }
                  }}
                >
                  {/* 正面：专辑封面 */}
                  <div
                    className={`pop-flip-face pop-flip-front ${
                      isGoldCard ? "is-gold-aura" : ""
                    }`}
                    ref={coverFaceRef}
                  >
                    {showCoverImg ? (
                      <img
                        src={album.coverUrl}
                        alt={
                          album.artist
                            ? `${album.artist} — ${album.title}`
                            : album.title
                        }
                        width={500}
                        height={500}
                        loading={priority ? "eager" : "lazy"}
                        fetchPriority={priority ? "high" : "auto"}
                        decoding="async"
                        onError={() => setImgFailed(true)}
                        draggable={false}
                      />
                    ) : (
                      <div className="pop-cover-fallback">
                        <div className="min-w-0">
                          <p className="text-xl font-semibold leading-snug tracking-tight text-[#F4F5F8] line-clamp-3 break-words">
                            {album.title}
                          </p>
                          {album.artist && (
                            <p className="mt-2 text-sm text-[#9CA4B6] line-clamp-2 break-words">
                              {album.artist}
                            </p>
                          )}
                        </div>
                        <div className="flex items-center justify-between text-[#7A8296]">
                          <Disc3 className="h-5 w-5" aria-hidden="true" />
                          {album.year !== undefined && (
                            <span className="pop-tabular text-xs">{album.year}</span>
                          )}
                        </div>
                      </div>
                    )}
                    <div
                      className="pop-specular-sheen"
                      ref={sheenRef}
                      aria-hidden="true"
                    />
                    {isDusty && onClearDust && editorial.unplayedDays !== undefined && (
                      <PopDustVeil
                        albumId={album.id}
                        coverUrl={showCoverImg ? album.coverUrl : undefined}
                        days={editorial.unplayedDays}
                        soundEnabled={soundEnabled}
                        onCleared={onClearDust}
                      />
                    )}
                  </div>

                  {/* 背面：曲目表 */}
                  <div
                    className="pop-flip-face pop-flip-back"
                    aria-hidden={!flipped}
                  >
                    <div className="pop-back-header">
                      <span className="text-xs font-semibold tracking-wide text-[#F4F5F8]">
                        曲目表
                      </span>
                      {album.tracks.length > 0 && (
                        <span className="pop-tabular text-[11px] text-[#7A8296]">
                          {album.tracks.length} 首
                        </span>
                      )}
                    </div>

                    {album.tracks.length > 0 ? (
                      <ol className="pop-track-list">
                        {album.tracks.map((track) => {
                          const canOpenLyrics = Boolean(track.hasLyrics && onOpenLyrics);
                          return (
                            <li
                              key={`${album.id}-track-${track.disc ?? 1}-${track.no}-${track.title}`}
                              className={`pop-track-row ${canOpenLyrics ? "has-lyrics" : ""}`}
                            >
                              {canOpenLyrics ? (
                                <button
                                  type="button"
                                  className="pop-track-lyric-btn"
                                  aria-label={`查看《${track.title}》歌词`}
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    onOpenLyrics?.(album, track);
                                  }}
                                >
                                  <span className="pop-tabular text-[11px] text-[#7A8296]">
                                    {String(track.no).padStart(2, "0")}
                                  </span>
                                  <span className="text-[#E6E9F0] truncate text-left">
                                    {track.title}
                                  </span>
                                  <span className="pop-track-meta-right">
                                    <FileText
                                      className="pop-lyric-badge-icon"
                                      aria-hidden="true"
                                    />
                                    {track.duration && (
                                      <span className="pop-tabular text-[11px] text-[#7A8296]">
                                        {track.duration}
                                      </span>
                                    )}
                                  </span>
                                </button>
                              ) : (
                                <>
                                  <span className="pop-tabular text-[11px] text-[#7A8296]">
                                    {String(track.no).padStart(2, "0")}
                                  </span>
                                  <span className="text-[#E6E9F0] truncate">
                                    {track.title}
                                  </span>
                                  <span className="pop-tabular text-[11px] text-[#7A8296]">
                                    {track.duration}
                                  </span>
                                </>
                              )}
                            </li>
                          );
                        })}
                      </ol>
                    ) : (
                      <div className="flex flex-1 items-center justify-center text-center text-sm text-[#9CA4B6]">
                        当前账本未收录曲目表
                      </div>
                    )}
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        {/* 底部极简信息 */}
        <div className="pop-meta">
          <button
            type="button"
            className="pop-title-btn"
            onClick={() => onOpenRelease(album)}
          >
            <span className="line-clamp-2 break-words">{album.title}</span>
          </button>

          {album.artist && (
            <button
              type="button"
              className={`pop-artist-btn ${
                artistCert?.studioComplete ? "is-studio-complete" : ""
              }`}
              onClick={() => onOpenArtist(album.artist)}
            >
              <span className="truncate">{album.artist}</span>
              <PopArtistBadges cert={artistCert} />
              <ChevronRight
                className="h-3.5 w-3.5 shrink-0 opacity-60"
                aria-hidden="true"
              />
            </button>
          )}

          <div className="pop-meta-footer">
            <div className="pop-fmt-row">
              {album.mergedFormats.map((fmt) => (
                <button
                  key={fmt.format}
                  type="button"
                  className="pop-fmt-pill"
                  data-fmt={fmt.format}
                  onClick={() => handleOpenZoomWithFormat(fmt.format)}
                >
                  {fmt.label}
                </button>
              ))}
            </div>

            {album.playbackStatus === "playable" ? (
              <span
                className="pop-dig-playable"
                role="img"
                aria-label="已校验可播放数字文件"
              >
                <Check className="h-3 w-3" strokeWidth={3} aria-hidden="true" />
              </span>
            ) : album.playbackStatus === "unverified" ? (
              <span
                className="pop-dig-unverified"
                role="img"
                aria-label="存在未校验数字文件"
              />
            ) : null}
          </div>
        </div>
      </div>
    </article>
  );
}
