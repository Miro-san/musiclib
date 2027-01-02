import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type {
  ClassicalComposerSummary,
  ClassicalPerformerSummaryDTO,
  ClassicalTabIndex,
  ClassicalUncataloguedReleaseDTO,
  ClassicalWorkSummaryDTO,
  MobileTheme,
  NavEntryType,
} from "../types";
import { ERA_LABELS, ROLE_LABELS } from "../palettes";
import { formatCatalogueCode, getWindowedIndices } from "../navigation";
import { formatUncataloguedMeta } from "../artistDetail";
import { toCoverThumbUrl } from "../../lib/coverThumb";
import { ThemeToggleIcon } from "./shared";
import { resolveDisplayName } from "../artistFallback";

function UncataloguedClassicalSection({
  items,
}: {
  items: ReadonlyArray<ClassicalUncataloguedReleaseDTO>;
}) {
  if (items.length === 0) return null;
  return (
    <section className="ml-cl-uncat-section" aria-label="待编目古典唱片">
      <div className="ml-cl-uncat-head">
        <span className="ml-cl-uncat-title">待编目古典唱片</span>
        <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)" }}>
          {items.length} 张
        </span>
      </div>
      <div>
        {items.map((item) => {
          const meta = formatUncataloguedMeta(item);
          return (
            <div key={item.release_id} className="ml-cl-uncat-row">
              <div className="ml-cl-uncat-cover">
                {item.cover_url ? (
                  <img
                    src={toCoverThumbUrl(item.cover_url, 300) ?? undefined}
                    alt={item.title}
                    loading="lazy"
                  />
                ) : (
                  <div className="ml-vinyl-empty" style={{ padding: 6 }} />
                )}
              </div>
              <div className="ml-cl-uncat-info">
                <div className="ml-cl-uncat-name ml-serif">{item.title}</div>
                {item.artist_display && (
                  <div className="ml-cl-uncat-artist">{item.artist_display}</div>
                )}
                {meta && <div className="ml-cl-uncat-meta">{meta}</div>}
              </div>
              <div className="ml-cl-uncat-tags">
                {!item.has_digital && (
                  <span className="ml-copy-status-pill is-pending">待抓轨</span>
                )}
                {item.copy_count > 1 && (
                  <span className="ml-mono" style={{ fontSize: 10.5, color: "var(--text-3)" }}>
                    ×{item.copy_count}
                  </span>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}

interface ClassicalHallScreenProps {
  isActive?: boolean;
  theme: MobileTheme;
  onToggleTheme: () => void;
  activeTab: ClassicalTabIndex;
  onTabChange: (tab: ClassicalTabIndex) => void;
  works: ClassicalWorkSummaryDTO[];
  composers: ClassicalComposerSummary[];
  performers: ClassicalPerformerSummaryDTO[];
  uncataloguedReleases?: ClassicalUncataloguedReleaseDTO[];
  currentWorkIdx: number;
  jumpToken?: number;
  onCurrentWorkIdxChange: (idx: number) => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
}

const CLASSICAL_TABS = ["作品", "作曲家", "演绎者", "近期"] as const;
const CANDIDATE_ROLES = ["conductor", "soloist", "orchestra", "ensemble", "vocalist"] as const;

export function ClassicalHallScreen({
  isActive = true,
  theme,
  onToggleTheme,
  activeTab,
  onTabChange,
  works,
  composers,
  performers,
  uncataloguedReleases = [],
  currentWorkIdx,
  jumpToken = 0,
  onCurrentWorkIdxChange,
  onOpenDetail,
}: ClassicalHallScreenProps) {
  const [selectedEra, setSelectedEra] = useState<string>("all");
  const [selectedRole, setSelectedRole] = useState<string>("all");
  const [flippedWorkId, setFlippedWorkId] = useState<string | null>(null);

  const pagerRef = useRef<HTMLDivElement>(null);
  const stageScrollRef = useRef<HTMLDivElement>(null);
  const pagerLockUntil = useRef<number>(0);
  const stageRestoredRef = useRef(false);
  const lastJumpTokenRef = useRef(jumpToken);

  const safeIdx =
    works.length > 0 ? Math.max(0, Math.min(works.length - 1, currentWorkIdx)) : 0;
  const windowedSet = useMemo(
    () => new Set(getWindowedIndices(safeIdx, works.length, 1)),
    [safeIdx, works.length]
  );

  // Silent synchronous restore on mount & when kept-alive hall becomes active
  useLayoutEffect(() => {
    if (!isActive) return;
    const pager = pagerRef.current;
    if (pager) {
      const target = pager.children[activeTab] as HTMLElement | undefined;
      if (target && Math.abs(pager.scrollLeft - target.offsetLeft) > 8) {
        pager.scrollLeft = target.offsetLeft;
      }
    }
    const sc = stageScrollRef.current;
    if (!sc || works.length === 0 || stageRestoredRef.current) return;
    const h = sc.clientHeight || 1;
    sc.scrollTop = safeIdx * h;
    stageRestoredRef.current = true;
  }, [isActive, works.length, safeIdx, activeTab]);

  // Sync horizontal pager when activeTab changes
  useEffect(() => {
    if (!isActive) return;
    const pager = pagerRef.current;
    if (!pager) return;
    const target = pager.children[activeTab] as HTMLElement | undefined;
    if (!target) return;
    if (Math.abs(pager.scrollLeft - target.offsetLeft) > 8) {
      pagerLockUntil.current = Date.now() + 380;
      pager.scrollTo({ left: target.offsetLeft, behavior: "smooth" });
    }
  }, [isActive, activeTab]);

  // Smooth vertical stage scroll ONLY when triggered explicitly via Quick Navigator jumpToken
  useEffect(() => {
    if (jumpToken === lastJumpTokenRef.current) return;
    lastJumpTokenRef.current = jumpToken;
    const sc = stageScrollRef.current;
    if (!sc || works.length === 0) return;
    const h = sc.clientHeight || 1;
    sc.scrollTo({ top: safeIdx * h, behavior: "smooth" });
  }, [jumpToken, safeIdx, works.length]);

  useEffect(() => {
    setFlippedWorkId(null);
  }, [safeIdx]);

  const handlePagerScroll = () => {
    if (!isActive) return;
    const pager = pagerRef.current;
    if (!pager || Date.now() < pagerLockUntil.current) return;
    const w = pager.offsetWidth || 1;
    const idx = Math.max(
      0,
      Math.min(CLASSICAL_TABS.length - 1, Math.round(pager.scrollLeft / w))
    ) as ClassicalTabIndex;
    if (idx !== activeTab) {
      onTabChange(idx);
    }
  };

  const handleStageScroll = () => {
    if (!isActive) return;
    const sc = stageScrollRef.current;
    if (!sc || works.length === 0) return;
    const h = sc.clientHeight || 1;
    const idx = Math.max(0, Math.min(works.length - 1, Math.round(sc.scrollTop / h)));
    if (idx !== safeIdx) {
      onCurrentWorkIdxChange(idx);
    }
  };

  const handleTabClick = (idx: ClassicalTabIndex) => {
    if (idx === activeTab) {
      if (idx === 0) {
        if (safeIdx > 0) {
          onCurrentWorkIdxChange(0);
          stageScrollRef.current?.scrollTo({ top: 0, behavior: "smooth" });
        } else if (flippedWorkId) {
          setFlippedWorkId(null);
        }
      }
      return;
    }
    pagerLockUntil.current = Date.now() + 380;
    const pager = pagerRef.current;
    const target = pager?.children[idx] as HTMLElement | undefined;
    if (pager && target) {
      pager.scrollTo({ left: target.offsetLeft, behavior: "smooth" });
    }
    onTabChange(idx);
  };

  const availableEras = useMemo(() => {
    const set = new Set<string>();
    for (const c of composers) {
      set.add(c.era ?? "other");
    }
    return [...set];
  }, [composers]);

  const composerCoverMap = useMemo(() => {
    const m = new Map<string, string | null>();
    for (const w of works) {
      if (!m.has(w.composer_artist_id) && w.cover_url) {
        m.set(w.composer_artist_id, w.cover_url);
      }
    }
    return m;
  }, [works]);

  const filteredComposers = useMemo(() => {
    if (selectedEra === "all") return composers;
    return composers.filter((c) => (c.era ?? "other") === selectedEra);
  }, [composers, selectedEra]);

  // Only show role pills that actually have performers (matches V5.3.2 spec)
  const visibleRoles = useMemo(() => {
    return CANDIDATE_ROLES.filter((role) =>
      performers.some((p) => p.roles.includes(role))
    );
  }, [performers]);

  const filteredPerformers = useMemo(() => {
    if (selectedRole === "all") return performers;
    return performers.filter((p) => p.roles.includes(selectedRole));
  }, [performers, selectedRole]);

  const recentWorks = useMemo(() => {
    return [...works].sort((a, b) => {
      if (b.recording_count !== a.recording_count) {
        return b.recording_count - a.recording_count;
      }
      const ya = a.representative_recording?.recording_year_start ?? 0;
      const yb = b.representative_recording?.recording_year_start ?? 0;
      return yb - ya;
    });
  }, [works]);

  return (
    <div style={{ position: "relative", width: "100%", height: "100%" }}>
      <div className="ml-top-scrim" aria-hidden="true" />
      <header className="ml-top-chrome">
        <nav className="ml-pop-top-tabs" role="tablist" aria-label="古典馆子视图">
          {CLASSICAL_TABS.map((label, idx) => (
            <button
              key={label}
              type="button"
              role="tab"
              aria-selected={activeTab === idx}
              className={`ml-pop-tab-btn is-serif ${activeTab === idx ? "active" : ""}`}
              onClick={() => handleTabClick(idx as ClassicalTabIndex)}
            >
              {label}
            </button>
          ))}
        </nav>
        <ThemeToggleIcon theme={theme} onToggle={onToggleTheme} />
      </header>

      <div ref={pagerRef} onScroll={handlePagerScroll} className="ml-pager" id="ml-cl-pager">
        {/* Pane 0: Vertical Snap Frameless Classical Works Stage */}
        <div className="ml-pane" data-cl-pane="works">
          {works.length === 0 ? (
            uncataloguedReleases.length > 0 ? (
              <div className="ml-scroll-page" aria-label="待编目古典唱片">
                <UncataloguedClassicalSection items={uncataloguedReleases} />
              </div>
            ) : (
              <div className="ml-empty-stage">
                <div className="ml-empty-rule" />
                <div className="ml-empty-title">暂无古典作品</div>
                <div className="ml-empty-sub">
                  古典馆按「作品 → 录音 → 版本」组织收藏。通过入库登记或导入古典目录后将在此呈现。
                </div>
              </div>
            )
          ) : (
            <div
              ref={stageScrollRef}
              onScroll={handleStageScroll}
              className="ml-stage-scroll"
              id="ml-cl-stage-scroll"
              aria-label="古典作品舞台"
            >
              {works.map((work, idx) => {
                if (!windowedSet.has(idx)) {
                  return (
                    <article
                      key={work.work_id}
                      className="ml-album-slide"
                      aria-hidden="true"
                    />
                  );
                }

                const cat = formatCatalogueCode(work.catalogue_system, work.catalogue_number);
                const eraText = work.era ? ERA_LABELS[work.era] ?? work.era : "";
                const identityLine = [cat, work.composition_year_text, eraText]
                  .filter(Boolean)
                  .join(" · ");
                const rep = work.representative_recording;
                const repPerformers = rep?.performers.map((p) => p.name).join(" · ") ?? "";
                const repSummary = rep
                  ? [
                      repPerformers || "未署名演绎",
                      rep.recording_year_start ? String(rep.recording_year_start) : "",
                      rep.label || "",
                    ]
                      .filter(Boolean)
                      .join(" · ")
                  : "";
                const isFlipped = flippedWorkId === work.work_id;

                return (
                  <article key={work.work_id} className="ml-album-slide">
                    <div className="ml-flip-stage">
                      <div
                        className={`ml-flip-inner ${isFlipped ? "is-flipped" : ""}`}
                        onClick={() =>
                          setFlippedWorkId(isFlipped ? null : work.work_id)
                        }
                      >
                        <div className="ml-cover-face ml-cover-front">
                          {work.cover_url ? (
                            <img
                              src={toCoverThumbUrl(work.cover_url, 600) ?? undefined}
                              alt={work.title}
                              loading="lazy"
                            />
                          ) : (
                            <div className="ml-vinyl-empty" style={{ padding: 24 }}>
                              <div className="ml-vinyl-empty-label">
                                {cat && (
                                  <div className="ml-mono" style={{ fontSize: 11, color: "var(--cl-accent)", letterSpacing: "0.08em" }}>
                                    {cat}
                                  </div>
                                )}
                                <div className="ml-serif" style={{ fontSize: 24, fontWeight: 720, color: "var(--text)", lineHeight: 1.25 }}>
                                  {work.title}
                                </div>
                                <div style={{ fontSize: 13, color: "var(--text-2)" }}>
                                  {[
                                    resolveDisplayName(work.composer_display_name, work.composer_canonical_name, "作曲家"),
                                    work.composition_year_text,
                                  ]
                                    .filter(Boolean)
                                    .join(" · ")}
                                </div>
                              </div>
                            </div>
                          )}
                          <div className="ml-specular-sheen" aria-hidden="true" />
                        </div>

                        {isFlipped && (
                          <div className="ml-cover-face ml-cover-back">
                            <div className="ml-back-head">
                              <span>作品速览</span>
                              <span className="ml-mono">{work.recording_count} 录音</span>
                            </div>
                            <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: 10, justifyContent: "center", fontSize: 13, color: "var(--text-2)", lineHeight: 1.6 }}>
                              <div className="ml-serif" style={{ fontSize: 18, fontWeight: 680, color: "var(--text)" }}>
                                {work.title}
                              </div>
                              {work.original_title && (
                                <div style={{ fontSize: 12, fontStyle: "italic", color: "var(--text-3)" }}>
                                  {work.original_title}
                                </div>
                              )}
                              {(cat || work.key_signature || work.work_form) && (
                                <div className="ml-mono" style={{ fontSize: 11.5, color: "var(--cl-accent)" }}>
                                  {[cat, work.key_signature, work.work_form].filter(Boolean).join(" · ")}
                                </div>
                              )}
                              {repSummary && (
                                <div style={{ fontSize: 12.5, color: "var(--text-2)", borderTop: "1px solid var(--hairline)", paddingTop: 10 }}>
                                  代表录音：{repSummary}
                                </div>
                              )}
                            </div>
                            <div className="ml-cover-back-foot">
                              <span>轻点翻回</span>
                              <button
                                type="button"
                                className="ml-back-detail-link"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onOpenDetail("classical-work", work.work_id);
                                }}
                              >
                                展开全部 {work.recording_count} 录音 ›
                              </button>
                            </div>
                          </div>
                        )}
                      </div>
                    </div>

                    <div className="ml-slide-info-frameless">
                      <button
                        type="button"
                        className="ml-title-btn ml-today-title-2 ml-serif"
                        onClick={() => onOpenDetail("classical-work", work.work_id)}
                      >
                        {work.title}
                      </button>
                      <button
                        type="button"
                        className="ml-artist-trigger ml-today-artist-line"
                        onClick={() => onOpenDetail("classical-composer", work.composer_artist_id)}
                      >
                        <span>{resolveDisplayName(work.composer_display_name, work.composer_canonical_name, "作曲家")}</span>
                        <span style={{ opacity: 0.5 }}>›</span>
                      </button>
                      {identityLine && (
                        <div className="ml-today-identity-line">{identityLine}</div>
                      )}
                      <div className="ml-today-edition-row">
                        <span className="ml-today-edition-left">
                          {work.recording_count} 录音
                          {work.has_live ? " · 含现场" : ""}
                          {work.has_excerpt_only ? " · 节选" : ""}
                        </span>
                        {work.key_signature && (
                          <span className="ml-today-ownership-right">{work.key_signature}</span>
                        )}
                      </div>
                      {repSummary && (
                        <div
                          className="ml-today-note-block"
                          onClick={() => onOpenDetail("classical-work", work.work_id)}
                        >
                          <div className="ml-t-story-2">代表录音：{repSummary}</div>
                        </div>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </div>

        {/* Pane 1: Frameless 2-Column Composers Grid */}
        <div className="ml-pane" data-cl-pane="composers">
          <div className="ml-scroll-page" aria-label="作曲家列表">
            {composers.length === 0 ? (
              uncataloguedReleases.length > 0 ? (
                <UncataloguedClassicalSection items={uncataloguedReleases} />
              ) : (
                <div className="ml-empty-stage">
                  <div className="ml-empty-rule" />
                  <div className="ml-empty-title">暂无作曲家记录</div>
                </div>
              )
            ) : (
              <>
                {availableEras.length > 1 && (
                  <div className="ml-cl-role-pills" role="tablist" aria-label="时期筛选">
                    <button
                      type="button"
                      className={`ml-cl-role-pill ${selectedEra === "all" ? "active" : ""}`}
                      onClick={() => setSelectedEra("all")}
                    >
                      全部
                    </button>
                    {availableEras.map((era) => (
                      <button
                        key={era}
                        type="button"
                        className={`ml-cl-role-pill ${selectedEra === era ? "active" : ""}`}
                        onClick={() => setSelectedEra(era)}
                      >
                        {ERA_LABELS[era] ?? era}
                      </button>
                    ))}
                  </div>
                )}

                <div className="ml-pop-grid-2">
                  {filteredComposers.map((c) => {
                    const composerName = resolveDisplayName(c.display_name, c.canonical_name, "作曲家");
                    const coverUrl = c.hero_image_url ?? composerCoverMap.get(c.artist_id) ?? null;
                    const eraText = c.era ? ERA_LABELS[c.era] ?? c.era : "古典";
                    return (
                      <button
                        key={c.artist_id}
                        type="button"
                        className="ml-pop-tile"
                        onClick={() => onOpenDetail("classical-composer", c.artist_id)}
                      >
                        <div className="ml-pop-tile-cover">
                          {coverUrl ? (
                            <img
                              src={toCoverThumbUrl(coverUrl, 300) ?? undefined}
                              alt={composerName}
                              loading="lazy"
                            />
                          ) : (
                            <div className="ml-vinyl-empty" style={{ padding: 12 }}>
                              <div className="ml-vinyl-empty-label">
                                <div className="ml-serif" style={{ fontSize: 18, fontWeight: 700, color: "var(--text)" }}>
                                  {composerName}
                                </div>
                                <div className="ml-mono" style={{ fontSize: 10, color: "var(--cl-accent)" }}>
                                  {eraText}
                                </div>
                              </div>
                            </div>
                          )}
                        </div>
                        <div className="ml-pop-tile-title ml-serif">{composerName}</div>
                        {c.canonical_name && c.canonical_name !== composerName && (
                          <div className="ml-pop-tile-sub">{c.canonical_name}</div>
                        )}
                        <div className="ml-pop-tile-meta" style={{ justifyContent: "space-between" }}>
                          <span>{eraText}</span>
                          <span>
                            {c.work_count} 作品 · {c.recording_count} 录音
                          </span>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </>
            )}
          </div>
        </div>

        {/* Pane 2: Performers (演绎者) with Hairline Rows & Deduplicated Counts */}
        <div className="ml-pane" data-cl-pane="performers">
          <div className="ml-scroll-page" aria-label="演绎者列表">
            {performers.length === 0 ? (
              <div className="ml-empty-stage">
                <div className="ml-empty-rule" />
                <div className="ml-empty-title">暂无演绎者记录</div>
              </div>
            ) : (
              <>
                <div className="ml-cl-role-pills" role="tablist" aria-label="演绎者角色筛选">
                  <button
                    type="button"
                    className={`ml-cl-role-pill ${selectedRole === "all" ? "active" : ""}`}
                    onClick={() => setSelectedRole("all")}
                  >
                    全部
                  </button>
                  {visibleRoles.map((role) => (
                    <button
                      key={role}
                      type="button"
                      className={`ml-cl-role-pill ${selectedRole === role ? "active" : ""}`}
                      onClick={() => setSelectedRole(role)}
                    >
                      {ROLE_LABELS[role] ?? role}
                    </button>
                  ))}
                </div>

                <div>
                  {filteredPerformers.map((p) => {
                    const primaryRole = p.roles[0] ? ROLE_LABELS[p.roles[0]] ?? p.roles[0] : "演奏";
                    const avatarChar = p.name.trim().slice(0, 1);
                    const boxNote = p.box_set_count > 0 ? ` · 含 ${p.box_set_count} 套装` : "";
                    return (
                      <button
                        key={p.performer_key}
                        type="button"
                        className="ml-cl-perf-card"
                        onClick={() => onOpenDetail("classical-performer", p.performer_key)}
                      >
                        <div style={{ display: "flex", alignItems: "center", gap: 12, minWidth: 0 }}>
                          <div className="ml-cl-perf-avatar">{avatarChar}</div>
                          <div style={{ minWidth: 0 }}>
                            <div style={{ display: "flex", alignItems: "center", gap: 7 }}>
                              <span
                                className="ml-serif"
                                style={{
                                  fontSize: 15.5,
                                  fontWeight: 700,
                                  color: "var(--text)",
                                  whiteSpace: "nowrap",
                                  overflow: "hidden",
                                  textOverflow: "ellipsis",
                                }}
                              >
                                {p.name}
                              </span>
                              <span className="ml-cl-role-tag">{primaryRole}</span>
                            </div>
                            {p.roles.length > 1 && (
                              <div style={{ fontSize: 11.5, color: "var(--text-3)", marginTop: 2 }}>
                                {p.roles.map((r) => ROLE_LABELS[r] ?? r).join(" · ")}
                              </div>
                            )}
                          </div>
                        </div>
                        <div style={{ textAlign: "right", flexShrink: 0 }}>
                          <div className="ml-mono" style={{ fontSize: 12, fontWeight: 650, color: "var(--text)" }}>
                            {p.recording_count} 录音
                          </div>
                          <div className="ml-mono" style={{ fontSize: 10.5, color: "var(--text-3)", marginTop: 2 }}>
                            {p.release_count} 发行版{boxNote}
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </>
            )}
          </div>
        </div>

        {/* Pane 3: Recent / Multi-Recording Classical Works */}
        <div className="ml-pane" data-cl-pane="recent">
          <div className="ml-scroll-page" aria-label="近期与多版本作品">
            <UncataloguedClassicalSection items={uncataloguedReleases} />
            {recentWorks.length === 0 ? (
              uncataloguedReleases.length === 0 ? (
                <div className="ml-empty-stage">
                  <div className="ml-empty-rule" />
                  <div className="ml-empty-title">暂无古典作品记录</div>
                </div>
              ) : null
            ) : (
              <>
                <div className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)", marginBottom: 8 }}>
                  按录音版本数与代表录音年份排序 · 共 {recentWorks.length} 部
                </div>
                <div>
                  {recentWorks.map((w) => {
                    const cat = formatCatalogueCode(w.catalogue_system, w.catalogue_number);
                    const rep = w.representative_recording;
                    const repPerfs = rep?.performers.map((p) => p.name).join(" · ") ?? "";
                    return (
                      <button
                        key={w.work_id}
                        type="button"
                        className="ml-cl-rec-row-card"
                        onClick={() => onOpenDetail("classical-work", w.work_id)}
                      >
                        <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", gap: 8 }}>
                          <div className="ml-serif" style={{ fontSize: 15.5, fontWeight: 700, color: "var(--text)", minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                            {resolveDisplayName(w.composer_display_name, w.composer_canonical_name, "作曲家")} · {w.title}
                          </div>
                          <span className="ml-mono" style={{ fontSize: 11, color: "var(--cl-accent)", flexShrink: 0 }}>
                            {w.recording_count} 录音
                          </span>
                        </div>
                        {(cat || repPerfs) && (
                          <div style={{ fontSize: 12.5, color: "var(--text-2)", marginTop: 3, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                            {[cat, repPerfs].filter(Boolean).join(" · ")}
                          </div>
                        )}
                        {rep && (
                          <div className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)", marginTop: 4 }}>
                            {[
                              rep.recording_year_start ? String(rep.recording_year_start) : "",
                              rep.label || "",
                              rep.is_live ? "Live" : "",
                            ]
                              .filter(Boolean)
                              .join(" · ")}
                          </div>
                        )}
                      </button>
                    );
                  })}
                </div>
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
