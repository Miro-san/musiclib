import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import type { PopAlbum } from "../../lib/popGalleryAdapter";

export type PopReleaseSheetProps = {
  album: PopAlbum | null;
  onClose: () => void;
};

/**
 * 客观「制作与发行档案（Release & Credits）」底部 Sheet：
 * 严格按三级优雅降级展示（editorial / credits / minimal），缺失字段静默隐藏，绝不显示「暂无」空壳。
 * 支持抓手区跟手下拉收起、点击遮罩、关闭按钮与 Escape 键。
 */
export function PopReleaseSheet({ album, onClose }: PopReleaseSheetProps) {
  const isOpen = album !== null;
  const [renderedAlbum, setRenderedAlbum] = useState<PopAlbum | null>(album);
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
    if (album) setRenderedAlbum(album);
  }, [album]);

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
    const panel = panelRef.current;
    if (!panel) return;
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
      // ignore if capture unavailable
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

  const display = album ?? renderedAlbum;
  const archive = display?.releaseArchive;

  return (
    <div
      role="dialog"
      aria-modal={isOpen ? "true" : undefined}
      aria-hidden={!isOpen}
      aria-label={display ? `${display.title} 制作与发行档案` : "制作与发行档案"}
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
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0">
              <h3 className="text-xl font-semibold tracking-tight text-[#F4F5F8] break-words">
                {display?.title}
              </h3>
              {(display?.artist || display?.year !== undefined) && (
                <p className="mt-1 text-sm text-[#9CA4B6] break-words">
                  {[
                    display?.artist,
                    display?.year !== undefined ? String(display.year) : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              )}
              {archive?.isPendingOnly && (
                <span className="mt-2 inline-flex items-center rounded-full border border-white/15 px-2.5 py-0.5 text-[11px] text-[#CBD2DF]">
                  版次待确认
                </span>
              )}
            </div>

            <button
              ref={closeBtnRef}
              type="button"
              onClick={onClose}
              aria-label="关闭制作与发行档案"
              className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-white/10 bg-[#12141A] text-[#CBD2DF] transition-transform duration-150 active:scale-95 focus-visible:outline-2 focus-visible:outline-[#F4F5F8]"
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          </div>
        </div>

        {display && archive && (
          <div className="pop-sheet-scroll">
            {/* 第一级：editorial 长篇导读 */}
            {archive.tier === "editorial" && archive.linerNotes && (
              <section aria-label="发行导读">
                <p className="text-sm leading-7 text-[#DCE1EE] break-words">
                  {archive.linerNotes}
                </p>
              </section>
            )}

            {/* 第二级：facts / credits（缺失字段静默隐藏） */}
            {archive.primaryFacts.length > 0 && (
              <section aria-label="发行信息">
                <h4 className="pop-section-title">制作与发行档案</h4>
                <dl className="pop-fact-list">
                  {archive.primaryFacts.map((fact) => (
                    <div key={fact.key} className="pop-fact-row">
                      <dt>{fact.label}</dt>
                      <dd className={fact.key === "catalogNo" || fact.key === "barcode" || fact.key === "year" ? "pop-tabular" : ""}>
                        {fact.value}
                      </dd>
                    </div>
                  ))}
                </dl>
              </section>
            )}

            {archive.credits.length > 0 && (
              <section aria-label="制作阵容">
                <h4 className="pop-section-title">制作阵容</h4>
                <dl className="pop-fact-list">
                  {archive.credits.map((credit, idx) => (
                    <div
                      key={`${credit.role}-${credit.name}-${idx}`}
                      className="pop-fact-row"
                    >
                      <dt>{credit.role}</dt>
                      <dd>{credit.name}</dd>
                    </div>
                  ))}
                </dl>
              </section>
            )}

            {/* 多发行版本明细（仅在超过一个版本且有非空信息时展示） */}
            {archive.releases.length > 1 && (
              <section aria-label="关联发行版本">
                <h4 className="pop-section-title">
                  已收录发行版本（
                  <span className="pop-tabular">{archive.releases.length}</span>
                  ）
                </h4>
                <div className="flex flex-col gap-2.5">
                  {archive.releases.map((rel) => {
                    const details = [
                      rel.format,
                      rel.label,
                      rel.catalogNo,
                      rel.releaseYear !== undefined
                        ? String(rel.releaseYear)
                        : "",
                      rel.country,
                    ]
                      .filter(Boolean)
                      .join(" · ");

                    if (!details && !rel.editionDetail) return null;

                    return (
                      <div
                        key={rel.id}
                        className="rounded-[14px] border border-white/10 bg-[#12141A] px-4 py-3 text-xs"
                      >
                        {details && (
                          <div className="pop-tabular font-medium text-[#F4F5F8] break-words">
                            {details}
                          </div>
                        )}
                        {rel.editionDetail && (
                          <p className="mt-1 leading-relaxed text-[#9CA4B6] break-words">
                            {rel.editionDetail}
                          </p>
                        )}
                      </div>
                    );
                  })}
                </div>
              </section>
            )}

            {/* 第三级：minimal 降级时仅静默保留头部已知标题/艺人/年份，不渲染「暂无」占位 */}
          </div>
        )}
      </div>
    </div>
  );
}
