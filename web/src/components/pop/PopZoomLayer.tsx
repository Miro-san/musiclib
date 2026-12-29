import { useEffect, useRef, useState } from "react";
import {
  Check,
  ChevronDown,
  ChevronUp,
  CircleDashed,
  Disc3,
  ShieldCheck,
} from "lucide-react";
import type {
  PopAlbum,
  PopCopyItem,
  PopFormatCategory,
  RgbTuple,
} from "../../lib/popGalleryAdapter";

export type PopZoomLayerProps = {
  album: PopAlbum | null;
  initialFormat: PopFormatCategory | null;
  sourceRect: DOMRect | null;
  ambientRgb: RgbTuple;
  onClose: () => void;
};

function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) return false;
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function getInitialExpandedIds(
  album: PopAlbum | null,
  initialFormat: PopFormatCategory | null
): Set<string> {
  if (!album || album.copies.length === 0) return new Set();
  if (initialFormat) {
    const matched = album.copies
      .filter((cp) => cp.formatCategory === initialFormat)
      .map((cp) => cp.id);
    if (matched.length > 0) return new Set(matched);
  }
  return new Set([album.copies[0].id]);
}

function formatVerifiedDate(raw: string | null | undefined): string | undefined {
  if (!raw) return undefined;
  return raw.slice(0, 10);
}

/**
 * 原位 Zoom 展开层（个人收藏层）：
 * - 展示「我的收藏版本」（可展开多份版本；点介质胶囊直达并自动展开对应介质）
 * - 展示「我的唱片故事 / 个人手记」
 * - 支持右滑跟手收起（TRACK 阶段直写 DOM transform/opacity，RELEASE 按距离/速度裁决）
 */
export function PopZoomLayer({
  album,
  initialFormat,
  sourceRect,
  ambientRgb,
  onClose,
}: PopZoomLayerProps) {
  const isOpen = album !== null;
  const layerRef = useRef<HTMLDivElement | null>(null);
  const thumbRef = useRef<HTMLDivElement | null>(null);
  const closeBtnRef = useRef<HTMLButtonElement | null>(null);
  const firstMatchedRef = useRef<HTMLDivElement | null>(null);

  const [expandedIds, setExpandedIds] = useState<Set<string>>(() =>
    getInitialExpandedIds(album, initialFormat)
  );
  const [renderedAlbum, setRenderedAlbum] = useState<PopAlbum | null>(album);
  const [thumbFailed, setThumbFailed] = useState(false);

  const gestureRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    dragging: boolean;
    lastX: number;
    lastTime: number;
    velocityX: number;
  } | null>(null);

  useEffect(() => {
    if (album) {
      setRenderedAlbum(album);
      setThumbFailed(false);
      setExpandedIds(getInitialExpandedIds(album, initialFormat));
    }
  }, [album, initialFormat]);

  // FLIP 封面缩略图变形（尊重 prefers-reduced-motion）
  useEffect(() => {
    if (!isOpen || !sourceRect || !thumbRef.current || prefersReducedMotion()) {
      return;
    }
    const thumb = thumbRef.current;
    const tRect = thumb.getBoundingClientRect();
    if (tRect.width === 0 || tRect.height === 0) return;

    const dx = sourceRect.left - tRect.left;
    const dy = sourceRect.top - tRect.top;
    const sx = sourceRect.width / tRect.width;
    const sy = sourceRect.height / tRect.height;

    thumb.style.transition = "none";
    thumb.style.transformOrigin = "top left";
    thumb.style.transform = `translate3d(${dx}px, ${dy}px, 0) scale(${sx}, ${sy})`;

    const raf = requestAnimationFrame(() => {
      thumb.style.transition = "transform 380ms cubic-bezier(0.23, 1, 0.32, 1)";
      thumb.style.transform = "translate3d(0, 0, 0) scale(1, 1)";
    });

    return () => cancelAnimationFrame(raf);
  }, [isOpen, album, sourceRect]);

  // 聚焦关闭按钮 + Escape 快捷键 + 自动滚动到匹配介质版本
  useEffect(() => {
    if (!isOpen) return;
    closeBtnRef.current?.focus({ preventScroll: true });

    if (initialFormat && firstMatchedRef.current) {
      const target = firstMatchedRef.current;
      requestAnimationFrame(() => {
        target.scrollIntoView({
          behavior: prefersReducedMotion() ? "auto" : "smooth",
          block: "nearest",
        });
      });
    }

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        onClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isOpen, initialFormat, onClose]);

  const resetLayerStyle = () => {
    const el = layerRef.current;
    if (!el) return;
    el.style.transition = "";
    el.style.transform = "";
    el.style.opacity = "";
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!isOpen) return;
    if ((e.target as HTMLElement).closest("button, a")) return;
    gestureRef.current = {
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      dragging: false,
      lastX: e.clientX,
      lastTime: performance.now(),
      velocityX: 0,
    };
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = gestureRef.current;
    const el = layerRef.current;
    if (!g || !el || g.pointerId !== e.pointerId) return;

    const dx = e.clientX - g.startX;
    const dy = e.clientY - g.startY;

    if (!g.dragging) {
      if (dx > 14 && Math.abs(dx) > Math.abs(dy) * 1.3) {
        g.dragging = true;
        try {
          el.setPointerCapture(e.pointerId);
        } catch {
          // ignore if capture unavailable
        }
      } else if (Math.abs(dy) > 14 && Math.abs(dy) > Math.abs(dx)) {
        gestureRef.current = null;
        return;
      } else {
        return;
      }
    }

    const now = performance.now();
    const dt = Math.max(now - g.lastTime, 8);
    if (e.clientX !== g.lastX) {
      g.velocityX = ((e.clientX - g.lastX) / dt) * 1000;
      g.lastX = e.clientX;
      g.lastTime = now;
    }

    const clampedDx = Math.max(0, dx);
    const prog = Math.min(1, clampedDx / 260);
    el.style.transition = "none";
    el.style.transform = `translate3d(${clampedDx}px, 0, 0) scale(${(
      1 -
      prog * 0.05
    ).toFixed(4)})`;
    el.style.opacity = String((1 - prog * 0.45).toFixed(3));
  };

  const handlePointerFinish = (
    e: React.PointerEvent<HTMLDivElement>,
    cancelled: boolean
  ) => {
    const g = gestureRef.current;
    if (!g || g.pointerId !== e.pointerId) return;
    gestureRef.current = null;

    if (!g.dragging) return;
    const dx = e.clientX - g.startX;
    const rested = performance.now() - g.lastTime > 50;
    const velocity = cancelled || rested ? 0 : g.velocityX;
    const flickedBack = velocity < -180;

    resetLayerStyle();

    if (!cancelled && !flickedBack && (dx > 72 || velocity > 420)) {
      onClose();
    }
  };

  const toggleCopy = (id: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const displayAlbum = album ?? renderedAlbum;
  const [r, g, b] = ambientRgb;

  const firstMatchedId =
    displayAlbum && initialFormat
      ? displayAlbum.copies.find((cp) => cp.formatCategory === initialFormat)
          ?.id
      : undefined;

  return (
    <div
      ref={layerRef}
      role="dialog"
      aria-modal={isOpen ? "true" : undefined}
      aria-hidden={!isOpen}
      aria-label={displayAlbum ? `${displayAlbum.title} 个人收藏` : "个人收藏"}
      className={`pop-zoom-layer ${isOpen ? "is-open" : ""}`}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={(e) => handlePointerFinish(e, false)}
      onPointerCancel={(e) => handlePointerFinish(e, true)}
    >
      <div
        className="pop-zoom-ambient"
        style={{
          background: `radial-gradient(65% 42% at 50% 0%, rgba(${r}, ${g}, ${b}, 0.28) 0%, rgba(8, 9, 12, 0) 75%)`,
        }}
      />

      {displayAlbum && (
        <div className="pop-zoom-inner">
          <header className="pop-zoom-header">
            <div className="pop-zoom-thumb" ref={thumbRef}>
              {displayAlbum.coverUrl && !thumbFailed ? (
                <img
                  src={displayAlbum.coverUrl}
                  alt={displayAlbum.title}
                  width={68}
                  height={68}
                  onError={() => setThumbFailed(true)}
                />
              ) : (
                <div className="flex h-full w-full items-center justify-center border border-white/10 text-[#7A8296]">
                  <Disc3 className="h-6 w-6" aria-hidden="true" />
                </div>
              )}
            </div>

            <div className="min-w-0 flex-1">
              <h2 className="text-lg font-semibold leading-snug tracking-tight text-[#F4F5F8] truncate">
                {displayAlbum.title}
              </h2>
              {(displayAlbum.artist || displayAlbum.year !== undefined) && (
                <p className="mt-0.5 text-xs text-[#9CA4B6] truncate">
                  {[
                    displayAlbum.artist,
                    displayAlbum.year !== undefined
                      ? String(displayAlbum.year)
                      : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              )}
            </div>

            <button
              ref={closeBtnRef}
              type="button"
              className="pop-zoom-close"
              onClick={onClose}
            >
              收起
            </button>
          </header>

          <div className="pop-zoom-scroll">
            {/* 我的收藏版本 */}
            <section aria-label="我的收藏版本">
              <h3 className="pop-section-title">
                我的收藏版本（
                <span className="pop-tabular">{displayAlbum.copies.length}</span>
                ）
              </h3>

              <div className="flex flex-col gap-3">
                {displayAlbum.copies.map((cp: PopCopyItem) => {
                  const isExpanded = expandedIds.has(cp.id);
                  const verifiedDate = formatVerifiedDate(cp.lastVerifiedAt);
                  const metaLine = [
                    cp.label,
                    cp.catalogNo,
                    cp.releaseYear !== undefined
                      ? String(cp.releaseYear)
                      : "",
                    cp.country,
                  ]
                    .filter(Boolean)
                    .join(" · ");

                  return (
                    <div
                      key={cp.id}
                      ref={cp.id === firstMatchedId ? firstMatchedRef : undefined}
                      className={`pop-copy-card ${
                        isExpanded ? "is-expanded" : ""
                      }`}
                    >
                      <button
                        type="button"
                        className="pop-copy-head"
                        aria-expanded={isExpanded}
                        onClick={() => toggleCopy(cp.id)}
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            {cp.formatCategory && (
                              <span
                                className="pop-fmt-pill"
                                data-fmt={cp.formatCategory}
                                style={{
                                  minHeight: "24px",
                                  padding: "0 9px",
                                  fontSize: "11px",
                                  cursor: "default",
                                }}
                              >
                                {cp.formatCategory}
                              </span>
                            )}
                            <span className="pop-tabular text-[11px] text-[#7A8296]">
                              {cp.inventoryNo}
                            </span>
                            {cp.releaseStatus === "pending_confirmation" && (
                              <span className="text-[11px] text-[#9CA4B6]">
                                版次待确认
                              </span>
                            )}
                          </div>
                          <div className="mt-1.5 text-sm font-medium text-[#F4F5F8] break-words">
                            {cp.editionLabel}
                          </div>
                          {cp.copyCue && (
                            <div className="mt-0.5 text-xs text-[#9CA4B6]">
                              {cp.copyCue}
                            </div>
                          )}
                        </div>
                        <span className="shrink-0 text-[#7A8296]">
                          {isExpanded ? (
                            <ChevronUp className="h-4 w-4" aria-hidden="true" />
                          ) : (
                            <ChevronDown
                              className="h-4 w-4"
                              aria-hidden="true"
                            />
                          )}
                        </span>
                      </button>

                      {isExpanded && (
                        <div className="pop-copy-body">
                          {metaLine && (
                            <p className="pop-tabular text-xs text-[#9CA4B6] break-words">
                              {metaLine}
                            </p>
                          )}

                          <div className="grid grid-cols-1 gap-1.5 text-xs text-[#CBD2DF]">
                            {cp.locationText && (
                              <div className="flex justify-between gap-4">
                                <span className="text-[#7A8296] shrink-0">
                                  存放位置
                                </span>
                                <span className="text-right break-words">
                                  {cp.locationText}
                                </span>
                              </div>
                            )}
                            {cp.conditionText && (
                              <div className="flex justify-between gap-4">
                                <span className="text-[#7A8296] shrink-0">
                                  品相记录
                                </span>
                                <span className="text-right break-words">
                                  {cp.conditionText}
                                </span>
                              </div>
                            )}
                            {(cp.acquiredAt || cp.source) && (
                              <div className="flex justify-between gap-4">
                                <span className="text-[#7A8296] shrink-0">
                                  入藏来源
                                </span>
                                <span className="text-right break-words">
                                  {[cp.acquiredAt, cp.source]
                                    .filter(Boolean)
                                    .join(" · ")}
                                </span>
                              </div>
                            )}
                            {cp.digitalCodec && (
                              <div className="flex justify-between gap-4">
                                <span className="text-[#7A8296] shrink-0">
                                  音频规格
                                </span>
                                <span className="pop-tabular text-right">
                                  {cp.digitalCodec}
                                </span>
                              </div>
                            )}
                            {verifiedDate && (
                              <div className="flex justify-between gap-4">
                                <span className="text-[#7A8296] shrink-0">
                                  上次验证
                                </span>
                                <span className="pop-tabular text-right">
                                  {verifiedDate}
                                </span>
                              </div>
                            )}
                          </div>

                          {/* 严格分离播放状态与备份状态 */}
                          <div className="flex flex-wrap gap-2 pt-1">
                            <span
                              className={`pop-status-chip ${
                                cp.playbackStatus === "playable"
                                  ? "is-positive"
                                  : ""
                              }`}
                            >
                              {cp.playbackStatus === "playable" ? (
                                <Check
                                  className="h-3 w-3"
                                  strokeWidth={2.5}
                                  aria-hidden="true"
                                />
                              ) : cp.playbackStatus === "unverified" ? (
                                <CircleDashed
                                  className="h-3 w-3"
                                  aria-hidden="true"
                                />
                              ) : null}
                              <span>播放：{cp.playbackDetailText}</span>
                            </span>

                            <span
                              className={`pop-status-chip ${
                                cp.backupStatus === "backed_up"
                                  ? "is-positive"
                                  : ""
                              }`}
                            >
                              {cp.backupStatus === "backed_up" && (
                                <ShieldCheck
                                  className="h-3 w-3"
                                  aria-hidden="true"
                                />
                              )}
                              <span>备份：{cp.backupDetailText}</span>
                            </span>
                          </div>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </section>

            {/* 我的唱片故事 / 个人手记 */}
            <section aria-label="我的唱片故事 / 个人手记">
              <h3 className="pop-section-title">我的唱片故事 / 个人手记</h3>

              {displayAlbum.personalNotes.length > 0 ? (
                <div className="flex flex-col gap-3">
                  {displayAlbum.personalNotes.map((item) => (
                    <article key={item.id} className="pop-note-card">
                      <div className="flex flex-wrap items-baseline justify-between gap-2 text-[11px] text-[#7A8296]">
                        <span className="truncate">{item.editionLabel}</span>
                        <span className="pop-tabular shrink-0">
                          {item.inventoryNo}
                        </span>
                      </div>
                      {item.inscription && (
                        <p className="text-sm font-medium leading-relaxed text-[#F4F5F8] break-words">
                          “{item.inscription}”
                        </p>
                      )}
                      {item.note && (
                        <p className="text-sm leading-relaxed text-[#CBD2DF] break-words">
                          {item.note}
                        </p>
                      )}
                    </article>
                  ))}
                </div>
              ) : (
                <p className="text-sm text-[#7A8296]">尚未记录个人手记</p>
              )}
            </section>
          </div>
        </div>
      )}
    </div>
  );
}
