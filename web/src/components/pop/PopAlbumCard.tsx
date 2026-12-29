import { useEffect, useRef, useState } from "react";
import { Check, Disc3 } from "lucide-react";
import type { PopAlbum, PopFormatCategory } from "../../lib/popGalleryAdapter";
import { useCoverParallax } from "./useCoverParallax";

export type PopAlbumCardProps = {
  album: PopAlbum;
  index: number;
  priority: boolean;
  parallaxEnabled: boolean;
  onOpenZoom: (
    album: PopAlbum,
    initialFormat: PopFormatCategory | null,
    sourceRect: DOMRect | null
  ) => void;
  onOpenRelease: (album: PopAlbum) => void;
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
  onOpenZoom,
  onOpenRelease,
  registerSwipeTarget,
  registerCoverEl,
}: PopAlbumCardProps) {
  const [flipped, setFlipped] = useState(false);
  const [imgFailed, setImgFailed] = useState(false);
  const coverFaceRef = useRef<HTMLDivElement | null>(null);
  const tiltRef = useRef<HTMLDivElement | null>(null);
  const sheenRef = useRef<HTMLDivElement | null>(null);

  useCoverParallax({
    enabled: parallaxEnabled && !flipped,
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
        {/* 封面舞台 */}
        <div className="pop-cover-slot">
          <div
            className="pop-swipe-target"
            ref={(el) => registerSwipeTarget(album.id, el)}
          >
            <div className="pop-tilt-wrap" ref={tiltRef}>
              <div className="pop-flip-stage">
                <button
                  type="button"
                  className={`pop-flip-inner ${flipped ? "is-flipped" : ""}`}
                  aria-pressed={flipped}
                  aria-label={
                    flipped
                      ? `翻转回《${album.title}》封面`
                      : `查看《${album.title}》曲目表`
                  }
                  onClick={() => setFlipped((prev) => !prev)}
                >
                  {/* 正面：专辑封面 */}
                  <div className="pop-flip-face pop-flip-front" ref={coverFaceRef}>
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
                        {album.tracks.map((track) => (
                          <li
                            key={`${album.id}-track-${track.no}-${track.title}`}
                            className="pop-track-row"
                          >
                            <span className="pop-tabular text-[11px] text-[#7A8296]">
                              {String(track.no).padStart(2, "0")}
                            </span>
                            <span className="text-[#E6E9F0] truncate">
                              {track.title}
                            </span>
                            <span className="pop-tabular text-[11px] text-[#7A8296]">
                              {track.duration}
                            </span>
                          </li>
                        ))}
                      </ol>
                    ) : (
                      <div className="flex flex-1 items-center justify-center text-center text-sm text-[#9CA4B6]">
                        当前账本未收录曲目表
                      </div>
                    )}
                  </div>
                </button>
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
            <p className="pop-artist-line truncate">{album.artist}</p>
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
