import { useEffect, useRef, useState } from "react";
import type {
  ClassicalRecording,
  ClassicalRecordingRelease,
  ClassicalWorkDetailResponse,
} from "./api-types.ts";
import {
  EMPTY_COMPARE_STATE,
  extractDecades,
  filterRecordingsByDecade,
  formatAudioChannel,
  formatBoxSetHint,
  formatCatalogue,
  formatPerformersText,
  formatWorkFormLabel,
  handleCompareToggle,
  isCompactRecordingMode,
  isCompareOptionDisabled,
  swapCompareRecording,
  toggleCompareSelection,
  toggleExpandedId,
  type CompareState,
} from "./classicalModel.ts";

export interface ClassicalWorkViewProps {
  data: ClassicalWorkDetailResponse | null;
  isMock: boolean;
  initialExpandRecordingId?: string;
  highlightReleaseId?: string;
  highlightNonce?: number;
  onOpenComposer: (artistId: string) => void;
}

function ReleaseCover({ rel }: { rel: ClassicalRecordingRelease }) {
  const [failed, setFailed] = useState(false);

  if (!rel.cover_url || failed) {
    return (
      <div className="ch-release-cover--empty" aria-label="无封面空态">
        <div className="ch-release-cover-mark" aria-hidden="true" />
        <span>无封面</span>
      </div>
    );
  }

  return (
    <img
      className="ch-release-cover"
      src={rel.cover_url}
      alt={rel.title}
      width={96}
      height={96}
      loading="lazy"
      decoding="async"
      onError={() => setFailed(true)}
    />
  );
}

function RecordingBadges({ rec }: { rec: ClassicalRecording }) {
  return (
    <>
      {rec.is_live && <span className="ch-badge ch-badge--live">Live 现场</span>}
      {rec.is_excerpt && (
        <span className="ch-badge ch-badge--excerpt">
          Excerpts 节选{rec.excerpt_note ? ` · ${rec.excerpt_note}` : ""}
        </span>
      )}
    </>
  );
}

function formatRecordingMeta(rec: ClassicalRecording): string {
  const parts: string[] = [];
  if (rec.recording_date_text) parts.push(rec.recording_date_text);
  else if (rec.recording_year_start !== null) parts.push(String(rec.recording_year_start));
  if (rec.recording_venue) parts.push(rec.recording_venue);
  parts.push(formatAudioChannel(rec.audio_channel));
  parts.push(rec.is_excerpt ? "选段" : "完整");
  return parts.join(" · ");
}

function formatReleaseMeta(rel: ClassicalRecordingRelease): string {
  return [
    rel.format,
    rel.release_year !== null ? String(rel.release_year) : null,
    rel.label,
    rel.catalog_number,
    rel.country,
  ]
    .filter(Boolean)
    .join(" · ");
}

function ReleaseList({
  releases,
  activeHighlightReleaseId,
}: {
  releases: ClassicalRecordingRelease[];
  activeHighlightReleaseId: string | null;
}) {
  return (
    <div className="ch-release-list">
      {releases.map((rel) => {
        const boxHint = formatBoxSetHint(rel);
        const isHighlighted = activeHighlightReleaseId === rel.release_id;
        return (
          <div
            key={rel.content_id}
            id={`ch-rel-${rel.release_id}`}
            data-release-id={rel.release_id}
            className={`ch-release-row${isHighlighted ? " ch-release-row--highlight" : ""}`}
          >
            <ReleaseCover rel={rel} />
            <div className="ch-release-content">
              {/* Redline: plain text ONLY, no link to P4 */}
              <div className="ch-release-title">{rel.title}</div>
              <div className="ch-release-meta">{formatReleaseMeta(rel)}</div>
              {rel.notes && (
                <div className="ch-item-facts" style={{ marginTop: 4 }}>
                  {rel.notes}
                </div>
              )}
              {boxHint && <div className="ch-boxset-hint">{boxHint}</div>}
              <div className="ch-item-list">
                {rel.items.map((it) => {
                  const facts = [
                    it.kind === "physical" ? "实体" : "数字购买",
                    it.shelf_location,
                    it.condition,
                    it.acquired_on,
                  ]
                    .filter(Boolean)
                    .join(" · ");
                  return (
                    <div key={it.id} className="ch-item-row">
                      <div className="ch-item-top">
                        <span className="ch-item-role">
                          {it.kind === "physical" ? "实体藏品" : "数字藏品"}
                        </span>
                        <span className="ch-item-facts">{facts}</span>
                      </div>
                      {it.notes && <div className="ch-item-note">{it.notes}</div>}
                      {it.digital_copies.map((dc) => {
                        const statusText =
                          dc.verify_status === "verified"
                            ? "已校验"
                            : dc.verify_status === "failed"
                              ? "校验异常"
                              : "未校验";
                        const backupText = dc.has_backup ? " · 已独立备份" : "";
                        return (
                          <div key={dc.id} className="ch-rip-line">
                            <span className="ch-dot-playable" aria-hidden="true" />
                            <span>
                              附属抓轨（不另计份数） ·{" "}
                              {dc.format_summary ?? dc.provenance} · {statusText}
                              {backupText}
                            </span>
                          </div>
                        );
                      })}
                    </div>
                  );
                })}
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}

/**
 * P3 Work Page (chronological timeline).
 *
 * Key Contract §1.5 & PR-F1 invariants:
 *   - 1–4 recordings expand fully by default; 5+ collapse to summary rows.
 *   - Bugfix: once a summary row is expanded, ONLY clicking its header button
 *     collapses it; clicking inside the release area below NEVER collapses it.
 *   - Compare mode hides checkboxes at rest; clicking "并排对比演绎" enters
 *     picking mode (max 2); active side-by-side selects mutually disable each
 *     other's current recording ID.
 *   - Release titles and performer names are strictly plain text (no P4/P5 links).
 */
export function ClassicalWorkView({
  data,
  isMock,
  initialExpandRecordingId,
  highlightReleaseId,
  highlightNonce = 0,
  onOpenComposer,
}: ClassicalWorkViewProps) {
  const heroRef = useRef<HTMLDivElement | null>(null);
  const [stickyVisible, setStickyVisible] = useState(false);
  const [decadeFilter, setDecadeFilter] = useState("ALL");
  const [expandedIds, setExpandedIds] = useState<Set<string>>(() =>
    initialExpandRecordingId ? new Set([initialExpandRecordingId]) : new Set()
  );
  const [compareState, setCompareState] = useState<CompareState>(
    EMPTY_COMPARE_STATE
  );
  const [activeHighlightId, setActiveHighlightId] = useState<string | null>(
    null
  );

  // Reset transient state when switching works (or receiving a new ⌘K jump).
  const workId = data?.work.work_id ?? "";
  useEffect(() => {
    setDecadeFilter("ALL");
    setCompareState(EMPTY_COMPARE_STATE);
    setExpandedIds(
      initialExpandRecordingId ? new Set([initialExpandRecordingId]) : new Set()
    );
  }, [workId, initialExpandRecordingId, highlightNonce]);

  // Sticky compressed work header observer.
  useEffect(() => {
    if (!data || data.recordings.length === 0) {
      setStickyVisible(false);
      return;
    }
    const onScroll = () => {
      const hero = heroRef.current;
      if (!hero) {
        setStickyVisible(false);
        return;
      }
      setStickyVisible(hero.getBoundingClientRect().bottom < 64);
    };
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, [data]);

  // ⌘K release highlight: scroll into view and highlight <= 1.5s (1400ms).
  useEffect(() => {
    if (!highlightReleaseId || !data) return;

    // Ensure the recording containing this release is expanded.
    const containing = data.recordings.find((r) =>
      r.releases.some((rel) => rel.release_id === highlightReleaseId)
    );
    if (containing) {
      setExpandedIds((prev) => {
        if (prev.has(containing.recording_id)) return prev;
        const next = new Set(prev);
        next.add(containing.recording_id);
        return next;
      });
    }

    let timer: number | null = null;
    const raf = window.requestAnimationFrame(() => {
      const el = document.getElementById(`ch-rel-${highlightReleaseId}`);
      if (el) {
        const reduced = window.matchMedia(
          "(prefers-reduced-motion: reduce)"
        ).matches;
        el.scrollIntoView({
          behavior: reduced ? "auto" : "smooth",
          block: "center",
        });
      }
      setActiveHighlightId(highlightReleaseId);
      timer = window.setTimeout(() => {
        setActiveHighlightId((cur) =>
          cur === highlightReleaseId ? null : cur
        );
      }, 1400);
    });

    return () => {
      window.cancelAnimationFrame(raf);
      if (timer !== null) window.clearTimeout(timer);
    };
  }, [highlightReleaseId, highlightNonce, data]);

  if (!data) {
    return (
      <div className="ch-stage">
        <div className="ch-page-head">
          <div>
            <h1 className="ch-page-title">作品</h1>
          </div>
        </div>
        <div className="ch-empty-state">
          <div className="ch-empty-state-title">未找到该作品</div>
          <div>请点击左上角返回继续浏览古典馆。</div>
        </div>
      </div>
    );
  }

  const { work, recordings: allRecs } = data;
  const cat = formatCatalogue(work.catalogue_system, work.catalogue_number);
  const titleText = work.nickname
    ? `${work.title}「${work.nickname}」`
    : work.title;
  const formLabel = formatWorkFormLabel(work.work_form).split(" ")[0];

  const isCompact = isCompactRecordingMode(allRecs);
  const decades = ["ALL", ...extractDecades(allRecs)];
  const visibleRecs = filterRecordingsByDecade(allRecs, decadeFilter);

  const compareBtnLabel =
    compareState.step === "active"
      ? "退出并排对比"
      : compareState.step === "picking"
        ? "取消选择"
        : "并排对比演绎";

  const onToggleCompare = () => {
    setCompareState((cur) => handleCompareToggle(cur, allRecs));
  };

  return (
    <>
      {allRecs.length > 0 && (
        <div
          className={`ch-sticky-work-bar${stickyVisible ? " is-visible" : ""}`}
          aria-hidden={!stickyVisible}
        >
          <div className="ch-sticky-work-inner">
            <div>
              <span className="ch-sticky-work-title">{titleText}</span>
              <span className="ch-sticky-work-meta">
                {[cat, `${allRecs.length} 条录音`].filter(Boolean).join(" · ")}
              </span>
            </div>
            {allRecs.length >= 2 && (
              <button
                type="button"
                className="ch-glass-btn"
                tabIndex={stickyVisible ? 0 : -1}
                aria-pressed={compareState.step !== "off"}
                onClick={onToggleCompare}
              >
                {compareBtnLabel}
              </button>
            )}
          </div>
        </div>
      )}

      <div className="ch-stage">
        <div className="ch-work-header" id="chWorkHero" ref={heroRef}>
          <div>
            <div className="ch-work-eyebrow">
              <button
                type="button"
                className="ch-text-link"
                onClick={() => onOpenComposer(work.composer_artist_id)}
              >
                {(() => {
                  const disp = work.composer_display_name || work.composer_canonical_name || "作曲家";
                  return work.composer_canonical_name && work.composer_canonical_name !== disp
                    ? `${disp} ${work.composer_canonical_name}`
                    : disp;
                })()}
              </button>
              <span>·</span>
              <span>{formLabel}</span>
              {isMock && <span className="ch-mock-tag">示意数据</span>}
            </div>
            <h1 className="ch-work-title">{titleText}</h1>
            <p className="ch-work-orig">
              {work.original_title && <span>{work.original_title}</span>}
              {cat && <span className="ch-mono">{cat}</span>}
              {work.composition_year_text && (
                <span className="ch-mono">{work.composition_year_text}</span>
              )}
              <span
                className="ch-mono"
                style={{ color: "var(--ch-ink-primary)", fontWeight: 600 }}
              >
                {allRecs.length} 条录音
              </span>
            </p>
          </div>
          <div className="ch-work-actions">
            {allRecs.length >= 2 && (
              <button
                type="button"
                className="ch-glass-btn"
                aria-pressed={compareState.step !== "off"}
                onClick={onToggleCompare}
              >
                {compareBtnLabel}
              </button>
            )}
          </div>
        </div>

        {allRecs.length === 0 ? (
          <div className="ch-empty-state">
            <div className="ch-empty-state-title">示意数据未录入</div>
            <div>该作品的演绎与发行明细尚未录入本轮示意数据，可点左上角返回继续浏览。</div>
          </div>
        ) : compareState.step === "active" ? (
          <div className="ch-compare-grid">
            {([0, 1] as const).map((slot) => {
              const chosenId =
                compareState.ids[slot] ?? allRecs[slot]?.recording_id;
              const rec =
                allRecs.find((r) => r.recording_id === chosenId) ??
                allRecs[slot];
              if (!rec) return null;
              return (
                <article
                  key={`compare-slot-${slot}`}
                  className="ch-compare-col"
                >
                  <div className="ch-compare-col-bar">
                    <span className="ch-compare-col-tag">
                      演绎 {slot === 0 ? "A" : "B"}
                    </span>
                    <select
                      className="ch-compare-select"
                      aria-label={`替换对比演绎 ${slot === 0 ? "A" : "B"}`}
                      value={rec.recording_id}
                      onChange={(e) =>
                        setCompareState((cur) =>
                          swapCompareRecording(cur, slot, e.target.value)
                        )
                      }
                    >
                      {allRecs.map((opt) => {
                        const disabled = isCompareOptionDisabled(
                          compareState,
                          slot,
                          opt.recording_id
                        );
                        const perfShort = formatPerformersText(opt.performers);
                        const label = `${opt.recording_year_start ?? "—"} · ${
                          perfShort.length > 26
                            ? `${perfShort.slice(0, 26)}…`
                            : perfShort
                        }`;
                        return (
                          <option
                            key={opt.recording_id}
                            value={opt.recording_id}
                            disabled={disabled}
                          >
                            {label}
                          </option>
                        );
                      })}
                    </select>
                  </div>
                  <div className="ch-rec-head">
                    <div className="ch-rec-head-main">
                      <span className="ch-rec-year">
                        {rec.recording_year_start ?? "—"}
                      </span>
                      <div className="ch-rec-identity">
                        <div className="ch-rec-performers">
                          <span>{formatPerformersText(rec.performers)}</span>
                          <RecordingBadges rec={rec} />
                        </div>
                        <div className="ch-rec-submeta">
                          <span>{formatRecordingMeta(rec)}</span>
                        </div>
                      </div>
                    </div>
                  </div>
                  {rec.personal_note && (
                    <p className="ch-rec-note">{rec.personal_note}</p>
                  )}
                  <ReleaseList
                    releases={rec.releases}
                    activeHighlightReleaseId={activeHighlightId}
                  />
                </article>
              );
            })}
          </div>
        ) : (
          <>
            {compareState.step === "picking" && (
              <div className="ch-compare-banner">
                <span className="ch-compare-banner-text">
                  请选择 2 条演绎进行并排对比（已选 {compareState.ids.length} / 2）
                </span>
                <button
                  type="button"
                  className="ch-glass-btn"
                  onClick={() => setCompareState(EMPTY_COMPARE_STATE)}
                >
                  取消
                </button>
              </div>
            )}

            {isCompact && (
              <div className="ch-filter-bar">
                <div
                  className="ch-filter-chips"
                  role="group"
                  aria-label="按年代收束"
                >
                  {decades.map((d) => (
                    <button
                      key={d}
                      type="button"
                      className="ch-chip"
                      aria-pressed={decadeFilter === d}
                      onClick={() => setDecadeFilter(d)}
                    >
                      {d === "ALL" ? `全部年代 (${allRecs.length})` : d}
                    </button>
                  ))}
                </div>
                <span
                  className="ch-mono"
                  style={{ fontSize: 12, color: "var(--ch-ink-muted)" }}
                >
                  当前显示 {visibleRecs.length} 条演绎
                </span>
              </div>
            )}

            <div className="ch-timeline-list">
              {visibleRecs.map((rec) => {
                const isOpen =
                  !isCompact || expandedIds.has(rec.recording_id);
                const isPicking = compareState.step === "picking";
                const isPicked = compareState.ids.includes(rec.recording_id);
                const performersText = formatPerformersText(rec.performers);

                // Picking mode: entire row is keyboard-accessible selection button (no checkboxes at rest).
                if (isPicking) {
                  return (
                    <article
                      key={rec.recording_id}
                      data-recording-id={rec.recording_id}
                      role="button"
                      tabIndex={0}
                      aria-pressed={isPicked}
                      className={`ch-rec-block ch-rec-block--selectable${
                        isPicked ? " ch-rec-block--picked" : ""
                      }`}
                      onClick={() =>
                        setCompareState((cur) =>
                          toggleCompareSelection(cur, rec.recording_id)
                        )
                      }
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          setCompareState((cur) =>
                            toggleCompareSelection(cur, rec.recording_id)
                          );
                        }
                      }}
                    >
                      <div className="ch-rec-head">
                        <div className="ch-rec-head-main">
                          <span
                            className={`ch-select-pill${isPicked ? " is-picked" : ""}`}
                            aria-hidden="true"
                          >
                            {isPicked ? "✓" : ""}
                          </span>
                          <span className="ch-rec-year">
                            {rec.recording_year_start ?? "—"}
                          </span>
                          <div className="ch-rec-identity">
                            <div className="ch-rec-performers">
                              <span>{performersText}</span>
                              <RecordingBadges rec={rec} />
                            </div>
                            <div className="ch-rec-submeta">
                              <span>{formatRecordingMeta(rec)}</span>
                              {isCompact && (
                                <span>
                                  · {rec.releases.length} 个发行
                                  {rec.personal_note ? " · 有手记" : ""}
                                </span>
                              )}
                            </div>
                          </div>
                        </div>
                      </div>
                    </article>
                  );
                }

                // Compact mode (5+ recordings): ONLY clicking the header button toggles expand/collapse.
                if (isCompact) {
                  return (
                    <article
                      key={rec.recording_id}
                      data-recording-id={rec.recording_id}
                      className="ch-rec-block ch-rec-block--compact"
                    >
                      <button
                        type="button"
                        className="ch-rec-head-trigger"
                        data-recording-header-id={rec.recording_id}
                        aria-expanded={isOpen}
                        onClick={() =>
                          setExpandedIds((cur) =>
                            toggleExpandedId(cur, rec.recording_id)
                          )
                        }
                      >
                        <div className="ch-rec-head-main">
                          <span className="ch-rec-year">
                            {rec.recording_year_start ?? "—"}
                          </span>
                          <div className="ch-rec-identity">
                            <div className="ch-rec-performers">
                              <span>{performersText}</span>
                              <RecordingBadges rec={rec} />
                            </div>
                            <div className="ch-rec-submeta">
                              <span>{formatRecordingMeta(rec)}</span>
                              {!isOpen && (
                                <span>
                                  · {rec.releases.length} 个发行
                                  {rec.personal_note ? " · 有手记" : ""}
                                </span>
                              )}
                            </div>
                          </div>
                        </div>
                        <div className="ch-rec-head-right">
                          <span className="ch-expand-toggle" aria-hidden="true">
                            {isOpen ? "收起 ▴" : `${rec.releases.length} 个发行 ▾`}
                          </span>
                        </div>
                      </button>
                      {isOpen && (
                        <div className="ch-rec-body">
                          {rec.personal_note && (
                            <p className="ch-rec-note">{rec.personal_note}</p>
                          )}
                          <ReleaseList
                            releases={rec.releases}
                            activeHighlightReleaseId={activeHighlightId}
                          />
                        </div>
                      )}
                    </article>
                  );
                }

                // Default expanded mode (1–4 recordings): non-collapsible plain paper rows.
                return (
                  <article
                    key={rec.recording_id}
                    data-recording-id={rec.recording_id}
                    className="ch-rec-block"
                  >
                    <div className="ch-rec-head">
                      <div className="ch-rec-head-main">
                        <span className="ch-rec-year">
                          {rec.recording_year_start ?? "—"}
                        </span>
                        <div className="ch-rec-identity">
                          <div className="ch-rec-performers">
                            <span>{performersText}</span>
                            <RecordingBadges rec={rec} />
                          </div>
                          <div className="ch-rec-submeta">
                            <span>{formatRecordingMeta(rec)}</span>
                          </div>
                        </div>
                      </div>
                    </div>
                    {rec.personal_note && (
                      <p className="ch-rec-note">{rec.personal_note}</p>
                    )}
                    <ReleaseList
                      releases={rec.releases}
                      activeHighlightReleaseId={activeHighlightId}
                    />
                  </article>
                );
              })}
            </div>
          </>
        )}
      </div>
    </>
  );
}
