import { useEffect, useRef } from "react";
import type {
  ApiPopAlbum,
  ClassicalWorkSummaryDTO,
  MobileTheme,
  NavEntryType,
  TodayCurationCard,
} from "../types";
import { formatCatalogueCode } from "../navigation";
import { toCoverThumbUrl } from "../../lib/coverThumb";
import { resolveDisplayName } from "../artistFallback";
import {
  AudioStatusDot,
  formatAcquiredYM,
  getAlbumAcquiredRaw,
  HallArrowIcon,
  ThemeToggleIcon,
} from "./shared";

interface LobbyScreenProps {
  isActive?: boolean;
  theme: MobileTheme;
  onToggleTheme: () => void;
  dataSourceLabel: string;
  isSynthetic: boolean;
  onRetryBackend?: () => void;
  todayCards: TodayCurationCard[];
  todayIdx: number;
  onTodayIdxChange: (idx: number) => void;
  popTotal: number;
  popArtistsTotal: number;
  classicalWorksTotal: number;
  classicalRecordingsTotal: number;
  recentPop: ApiPopAlbum[];
  recentClassical: ClassicalWorkSummaryDTO[];
  onEnterPop: () => void;
  onEnterPopRecent: () => void;
  onEnterClassical: () => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
  onToast: (msg: string) => void;
}

export function LobbyScreen({
  isActive = true,
  theme,
  onToggleTheme,
  dataSourceLabel,
  isSynthetic,
  onRetryBackend,
  todayCards,
  todayIdx,
  onTodayIdxChange,
  popTotal,
  popArtistsTotal,
  classicalWorksTotal,
  classicalRecordingsTotal,
  recentPop,
  recentClassical,
  onEnterPop,
  onEnterPopRecent,
  onEnterClassical,
  onOpenDetail,
  onToast,
}: LobbyScreenProps) {
  const carouselRef = useRef<HTMLDivElement>(null);
  const now = new Date();
  const dateStr = `${now.getMonth() + 1}月${now.getDate()}日`;
  const pad2 = (n: number) => String(n).padStart(2, "0");

  // Restore scroll position to current todayIdx when returning to Lobby
  useEffect(() => {
    if (!isActive) return;
    const el = carouselRef.current;
    if (!el || todayIdx <= 0) return;
    const child = el.children[todayIdx] as HTMLElement | undefined;
    if (child && Math.abs(el.scrollLeft - child.offsetLeft) > 8) {
      el.scrollLeft = child.offsetLeft;
    }
  }, [isActive, todayIdx, todayCards.length]);

  const handleScroll = () => {
    if (!isActive) return;
    const el = carouselRef.current;
    if (!el || todayCards.length === 0) return;
    const first = el.children[0] as HTMLElement | undefined;
    const step = first?.offsetWidth || el.clientWidth || 1;
    const nextIdx = Math.max(
      0,
      Math.min(todayCards.length - 1, Math.round(el.scrollLeft / Math.max(1, step)))
    );
    if (nextIdx !== todayIdx) {
      onTodayIdxChange(nextIdx);
    }
  };

  const activePickId = todayCards[todayIdx]?.targetId;
  const recentPopFiltered =
    recentPop.length > 1
      ? recentPop.filter((a) => a.id !== activePickId).slice(0, 6)
      : recentPop.slice(0, 1);
  const recentClassicalFiltered = recentClassical
    .filter((w) => w.work_id !== activePickId)
    .slice(0, 4);
  const hasRecent = recentPopFiltered.length > 0 || recentClassicalFiltered.length > 0;

  return (
    <div style={{ position: "relative", width: "100%", height: "100%" }}>
      <div className="ml-top-scrim" aria-hidden="true" />
      <header className="ml-top-chrome">
        <div />
        <ThemeToggleIcon theme={theme} onToggle={onToggleTheme} />
      </header>

      <div className="ml-home-scroll" id="ml-home-scroll">
        {/* FIRST FOLD: Today Curation Stage + Hairline Dual-Hall Doors */}
        <div className="ml-home-first-fold">
          <div className="ml-curation-stage-wrap">
            {todayCards.length === 0 ? (
              <div className="ml-today-hero" style={{ paddingTop: 64, paddingBottom: 40, textAlign: "center" }}>
                <div className="ml-empty-rule" style={{ margin: "0 auto 10px" }} />
                <div className="ml-empty-title">私人唱片馆已就绪</div>
                <div className="ml-empty-sub" style={{ marginTop: 6 }}>
                  当前账本暂无展陈条目，可从下方双馆查看或通过底部右侧入库登记。
                </div>
              </div>
            ) : (
              <div
                ref={carouselRef}
                onScroll={handleScroll}
                className="ml-today-carousel"
                aria-label="今日策展"
              >
                {todayCards.map((card, i) => {
                  const identityLine = [card.year, card.label].filter(Boolean).join(" · ");
                  const hasEditionRow =
                    Boolean(card.formatSummary) ||
                    Boolean(card.acquiredText) ||
                    (card.digitalStatus && card.digitalStatus !== "none");
                  return (
                    <article key={card.id} className="ml-today-hero">
                      <div className="ml-today-head">
                        <span className="ml-today-label">
                          <span className="ml-dot" />
                          {dateStr} · 今日策展 · {card.tag}
                        </span>
                        <span className="ml-today-pager">
                          {pad2(i + 1)} / {pad2(todayCards.length)}
                        </span>
                      </div>

                      <div
                        className="ml-today-cover-wrap"
                        role="button"
                        tabIndex={0}
                        onClick={() => onOpenDetail(card.targetType, card.targetId)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            onOpenDetail(card.targetType, card.targetId);
                          }
                        }}
                      >
                        {card.coverUrl ? (
                          <img
                            src={toCoverThumbUrl(card.coverUrl, 600) ?? undefined}
                            alt={card.title}
                          />
                        ) : card.hall === "classical" ? (
                          <div className="ml-vinyl-empty">
                            <div className="ml-vinyl-empty-label">
                              {card.meta && (
                                <div className="ml-mono" style={{ fontSize: 11, color: "var(--cl-accent)", letterSpacing: "0.08em" }}>
                                  {card.meta}
                                </div>
                              )}
                              <div className="ml-serif" style={{ fontSize: 22, fontWeight: 700, lineHeight: 1.25 }}>
                                {card.title}
                              </div>
                              <div style={{ fontSize: 13, color: "var(--text-2)" }}>
                                {card.subtitle}
                              </div>
                            </div>
                          </div>
                        ) : (
                          <div className="ml-pop-cover-empty">
                            {card.year && (
                              <div className="ml-mono" style={{ fontSize: 11, color: "var(--accent)", letterSpacing: "0.08em" }}>
                                {card.year}
                              </div>
                            )}
                            <div className="ml-serif" style={{ fontSize: 24, fontWeight: 700, lineHeight: 1.22 }}>
                              {card.title}
                            </div>
                            <div style={{ fontSize: 13, color: "var(--text-2)" }}>
                              {card.subtitle}
                            </div>
                          </div>
                        )}
                      </div>

                      <button
                        type="button"
                        className="ml-today-info-below"
                        onClick={() => onOpenDetail(card.targetType, card.targetId)}
                      >
                        <div className={`ml-today-title-2${card.hall === "classical" ? " ml-serif" : ""}`}>
                          {card.title}
                        </div>
                        <div className="ml-today-artist-line">{card.subtitle}</div>
                        {identityLine && (
                          <div className="ml-today-identity-line">{identityLine}</div>
                        )}
                        {hasEditionRow && (
                          <div className="ml-today-edition-row">
                            <span className="ml-today-edition-left">
                              {card.formatSummary || card.meta || ""}
                            </span>
                            <span className="ml-today-ownership-right">
                              {card.acquiredText && <span>入藏 {card.acquiredText}</span>}
                              <AudioStatusDot status={card.digitalStatus} onToast={onToast} />
                            </span>
                          </div>
                        )}
                      </button>

                      {card.blurb && (
                        <div
                          className="ml-today-note-block"
                          onClick={() => onOpenDetail(card.targetType, card.targetId)}
                        >
                          <div className="ml-t-story-2">{card.blurb}</div>
                        </div>
                      )}
                    </article>
                  );
                })}
              </div>
            )}
          </div>

          {/* Frameless Hairline Dual-Hall Entrances */}
          <section className="ml-hall-section" aria-label="馆藏入口">
            <div className="ml-hall-entrances">
              <button type="button" className="ml-hall-door" onClick={onEnterPop}>
                <div className="ml-hall-door-title">
                  <span>流行馆</span>
                  <HallArrowIcon />
                </div>
                <div className="ml-hall-door-meta">
                  {popTotal} 专辑 · {popArtistsTotal} 艺人
                </div>
              </button>
              <button type="button" className="ml-hall-door is-cl" onClick={onEnterClassical}>
                <div className="ml-hall-door-title">
                  <span>古典馆</span>
                  <HallArrowIcon />
                </div>
                <div className="ml-hall-door-meta">
                  {classicalWorksTotal} 作品 · {classicalRecordingsTotal} 录音
                </div>
              </button>
            </div>
          </section>
        </div>

        {/* BELOW THE FOLD: Recent Collection Frameless Horizontal Rail */}
        {hasRecent && (
          <section className="ml-recent-section" aria-label="最近入藏">
            <div className="ml-home-section-head">
              <button
                type="button"
                className="ml-home-section-title"
                onClick={onEnterPopRecent}
              >
                最近入藏 <span style={{ opacity: 0.55 }}>›</span>
              </button>
            </div>
            <div className="ml-recent-rail">
              {recentPopFiltered.map((album) => {
                const acq = formatAcquiredYM(getAlbumAcquiredRaw(album));
                return (
                  <button
                    key={`pop-${album.id}`}
                    type="button"
                    className="ml-recent-card"
                    onClick={() => onOpenDetail("pop-album", album.id)}
                  >
                    <div className="ml-recent-cover">
                      {album.cover_url ? (
                        <img
                          src={toCoverThumbUrl(album.cover_url, 300) ?? undefined}
                          alt={album.title}
                          loading="lazy"
                        />
                      ) : (
                        <div className="ml-pop-cover-empty" style={{ padding: 10 }}>
                          <div className="ml-serif" style={{ fontSize: 13, fontWeight: 650, lineHeight: 1.25 }}>
                            {album.title}
                          </div>
                        </div>
                      )}
                    </div>
                    <div className="ml-recent-title">{album.title}</div>
                    <div className="ml-recent-sub">
                      {[album.artist_display, acq || (album.first_release_year ? String(album.first_release_year) : "")]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  </button>
                );
              })}

              {recentClassicalFiltered.map((work) => {
                const cat = formatCatalogueCode(work.catalogue_system, work.catalogue_number);
                return (
                  <button
                    key={`cl-${work.work_id}`}
                    type="button"
                    className="ml-recent-card"
                    onClick={() => onOpenDetail("classical-work", work.work_id)}
                  >
                    <div className="ml-recent-cover">
                      {work.cover_url ? (
                        <img
                          src={toCoverThumbUrl(work.cover_url, 300) ?? undefined}
                          alt={work.title}
                          loading="lazy"
                        />
                      ) : (
                        <div className="ml-vinyl-empty" style={{ padding: 10 }}>
                          <div className="ml-vinyl-empty-label" style={{ padding: "5px 8px" }}>
                            {cat && (
                              <div className="ml-mono" style={{ fontSize: 9.5, color: "var(--cl-accent)" }}>
                                {cat}
                              </div>
                            )}
                            <div className="ml-serif" style={{ fontSize: 12, fontWeight: 650, lineHeight: 1.25 }}>
                              {work.title}
                            </div>
                          </div>
                        </div>
                      )}
                    </div>
                    <div className="ml-recent-title ml-serif">{work.title}</div>
                    <div className="ml-recent-sub">
                      {resolveDisplayName(work.composer_display_name, work.composer_canonical_name, "作曲家")}
                    </div>
                  </button>
                );
              })}
            </div>
          </section>
        )}

        {/* Quiet non-intrusive mode note strictly below first fold */}
        {isSynthetic && (
          <div className="ml-subtle-mode-note">
            <span>{dataSourceLabel}</span>
            {onRetryBackend && (
              <button
                type="button"
                onClick={onRetryBackend}
                style={{
                  marginLeft: 10,
                  border: "none",
                  background: "transparent",
                  color: "var(--accent)",
                  fontSize: "inherit",
                  fontWeight: 600,
                  textDecoration: "underline",
                  cursor: "pointer",
                  padding: 0,
                }}
              >
                重试连接真实账本
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
