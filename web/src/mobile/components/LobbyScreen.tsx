import { useRef } from "react";
import { Disc3, Music2, Sparkles, Sun, Moon, ChevronRight } from "lucide-react";
import type {
  ApiPopAlbum,
  ClassicalWorkSummaryDTO,
  MobileTheme,
  NavEntryType,
  TodayCurationCard,
} from "../types";
import { formatCatalogueCode } from "../navigation";
import { toCoverThumbUrl } from "../../lib/coverThumb";

interface LobbyScreenProps {
  theme: MobileTheme;
  onToggleTheme: () => void;
  dataSourceLabel: string;
  todayCards: TodayCurationCard[];
  todayIdx: number;
  onTodayIdxChange: (idx: number) => void;
  popTotal: number;
  classicalWorksTotal: number;
  classicalRecordingsTotal: number;
  recentPop: ApiPopAlbum[];
  recentClassical: ClassicalWorkSummaryDTO[];
  onEnterPop: () => void;
  onEnterClassical: () => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
}

export function LobbyScreen({
  theme,
  onToggleTheme,
  dataSourceLabel,
  todayCards,
  todayIdx,
  onTodayIdxChange,
  popTotal,
  classicalWorksTotal,
  classicalRecordingsTotal,
  recentPop,
  recentClassical,
  onEnterPop,
  onEnterClassical,
  onOpenDetail,
}: LobbyScreenProps) {
  const carouselRef = useRef<HTMLDivElement>(null);

  const handleScroll = () => {
    const el = carouselRef.current;
    if (!el || todayCards.length === 0) return;
    const width = el.clientWidth || 1;
    const nextIdx = Math.max(
      0,
      Math.min(todayCards.length - 1, Math.round(el.scrollLeft / width))
    );
    if (nextIdx !== todayIdx) {
      onTodayIdxChange(nextIdx);
    }
  };

  return (
    <div className="px-4 pt-1 pb-6 space-y-6">
      {/* Minimal Header */}
      <header className="ml-topbar !px-0">
        <div>
          <div className="ml-serif text-xl font-semibold tracking-tight">MusicLib</div>
          <div className="text-[11px] opacity-60">{dataSourceLabel}</div>
        </div>
        <button
          type="button"
          onClick={onToggleTheme}
          className="ml-glass ml-pill-btn"
          aria-label="切换日间与夜间主题"
        >
          {theme === "day" ? <Moon size={14} /> : <Sun size={14} />}
          <span>{theme === "day" ? "夜间" : "日间"}</span>
        </button>
      </header>

      {/* Today Curation Carousel */}
      <section aria-label="今日展陈">
        <div className="mb-2.5 flex items-center justify-between px-1">
          <div className="flex items-center gap-1.5 text-xs font-medium opacity-70">
            <Sparkles size={13} />
            <span>今日展陈</span>
          </div>
          {todayCards.length > 1 && (
            <div className="flex items-center gap-1.5">
              {todayCards.map((c, idx) => (
                <span
                  key={c.id}
                  className="block h-1.5 rounded-full transition-all"
                  style={{
                    width: idx === todayIdx ? 16 : 6,
                    background: idx === todayIdx ? "var(--accent)" : "var(--glass-border-hi)",
                  }}
                />
              ))}
            </div>
          )}
        </div>

        {todayCards.length === 0 ? (
          <div className="ml-glass-hero rounded-[var(--r-lg)] p-6 text-center text-sm opacity-70">
            暂无今日展陈记录，从下方进入双馆浏览藏品。
          </div>
        ) : (
          <div
            ref={carouselRef}
            onScroll={handleScroll}
            className="ml-snap-row -mx-4 px-4 gap-3"
          >
            {todayCards.map((card) => (
              <button
                key={card.id}
                type="button"
                onClick={() => onOpenDetail(card.targetType, card.targetId)}
                className="ml-glass-hero shrink-0 w-full snap-center rounded-[var(--r-lg)] p-4 text-left flex items-center gap-4 active:scale-[0.985] transition-transform"
              >
                <div className="ml-cover w-24 h-24 shrink-0 flex items-center justify-center">
                  {card.coverUrl ? (
                    <img src={card.coverUrl} alt={card.title} loading="lazy" />
                  ) : (
                    <span className="ml-serif text-lg opacity-50 px-2 text-center line-clamp-2">
                      {card.title.slice(0, 6)}
                    </span>
                  )}
                </div>
                <div className="min-w-0 flex-1 space-y-1.5">
                  <div
                    className="inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                    style={{
                      background: "var(--accent-bg)",
                      color: "var(--accent)",
                    }}
                  >
                    {card.tag}
                  </div>
                  <div className="ml-serif text-lg font-semibold leading-snug line-clamp-2">
                    {card.title}
                  </div>
                  <div className="text-xs opacity-70 truncate">{card.subtitle}</div>
                  {card.meta && (
                    <div className="ml-mono text-[11px] opacity-50 truncate">{card.meta}</div>
                  )}
                </div>
              </button>
            ))}
          </div>
        )}
      </section>

      {/* Unframed Dual-Hall Doors */}
      <section aria-label="双馆入口" className="grid grid-cols-2 gap-3">
        <button
          type="button"
          onClick={onEnterPop}
          className="ml-glass-strong rounded-[var(--r-lg)] p-4 text-left flex flex-col justify-between min-h-[124px] active:scale-[0.97] transition-transform"
        >
          <div className="flex items-center justify-between">
            <span
              className="w-9 h-9 rounded-full flex items-center justify-center"
              style={{ background: "var(--accent-bg)", color: "var(--accent)" }}
            >
              <Disc3 size={18} />
            </span>
            <ChevronRight size={16} className="opacity-45" />
          </div>
          <div className="mt-4">
            <div className="ml-serif text-base font-semibold">流行唱片馆</div>
            <div className="ml-mono text-xs opacity-60 mt-0.5">{popTotal} 张专辑</div>
          </div>
        </button>

        <button
          type="button"
          onClick={onEnterClassical}
          className="ml-glass-strong rounded-[var(--r-lg)] p-4 text-left flex flex-col justify-between min-h-[124px] active:scale-[0.97] transition-transform"
        >
          <div className="flex items-center justify-between">
            <span
              className="w-9 h-9 rounded-full flex items-center justify-center"
              style={{
                background: "rgba(30,93,74,0.14)",
                color: "var(--cl-accent)",
              }}
            >
              <Music2 size={18} />
            </span>
            <ChevronRight size={16} className="opacity-45" />
          </div>
          <div className="mt-4">
            <div className="ml-serif text-base font-semibold">古典音乐馆</div>
            <div className="ml-mono text-xs opacity-60 mt-0.5">
              {classicalWorksTotal} 作品 · {classicalRecordingsTotal} 录音
            </div>
          </div>
        </button>
      </section>

      {/* Recent Rail */}
      {(recentPop.length > 0 || recentClassical.length > 0) && (
        <section aria-label="近期翻阅">
          <div className="mb-2.5 flex items-center justify-between px-1">
            <h2 className="text-xs font-medium opacity-70">近期与精选</h2>
          </div>
          <div className="ml-snap-row -mx-4 px-4 gap-3">
            {recentPop.slice(0, 6).map((album) => (
              <button
                key={`pop-${album.id}`}
                type="button"
                onClick={() => onOpenDetail("pop-album", album.id)}
                className="shrink-0 w-28 text-left snap-start active:scale-[0.97] transition-transform"
              >
                <div className="ml-cover w-28 h-28 flex items-center justify-center">
                  {album.cover_url ? (
                    <img src={toCoverThumbUrl(album.cover_url, 300) ?? undefined} alt={album.title} loading="lazy" />
                  ) : (
                    <span className="ml-serif text-xs opacity-50 px-2 text-center line-clamp-2">
                      {album.title}
                    </span>
                  )}
                </div>
                <div className="mt-2 text-xs font-medium truncate">{album.title}</div>
                <div className="text-[11px] opacity-60 truncate">{album.artist_display}</div>
              </button>
            ))}

            {recentClassical.slice(0, 4).map((work) => (
              <button
                key={`cl-${work.work_id}`}
                type="button"
                onClick={() => onOpenDetail("classical-work", work.work_id)}
                className="shrink-0 w-28 text-left snap-start active:scale-[0.97] transition-transform"
              >
                <div className="ml-cover w-28 h-28 flex items-center justify-center">
                  {work.cover_url ? (
                    <img src={toCoverThumbUrl(work.cover_url, 300) ?? undefined} alt={work.title} loading="lazy" />
                  ) : (
                    <div className="px-2 text-center">
                      <div className="ml-mono text-[10px] opacity-60">
                        {formatCatalogueCode(work.catalogue_system, work.catalogue_number) || "古典"}
                      </div>
                      <div className="ml-serif text-xs mt-1 line-clamp-2 opacity-80">
                        {work.title}
                      </div>
                    </div>
                  )}
                </div>
                <div className="mt-2 text-xs font-medium truncate">{work.title}</div>
                <div className="text-[11px] opacity-60 truncate">{work.composer_display_name}</div>
              </button>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
