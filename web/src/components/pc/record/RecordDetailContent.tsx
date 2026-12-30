import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
} from "react";
import { ChevronLeft, ChevronRight, FileText } from "lucide-react";
import type { DataSourceMode } from "../../../types/collection.ts";
import { resolvePcTrackLyrics, type PcResolvedLyrics } from "../adapter/pcLyrics.ts";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import type {
  PcRecordAlbum,
  PcRecordCopy,
  PcRecordTrack,
} from "../types.ts";
import { CoverVisual } from "./CoverVisual.tsx";
import { RecordCopiesList } from "./RecordCopiesList.tsx";

type DetailTabId = "copies" | "tracks" | "archive";

export type RecordDetailContentProps = {
  album: PcRecordAlbum;
  dataSource: DataSourceMode;
  highlightCopyId?: string;
  revealRipCopyId?: string;
  revealRipNonce?: number;
  activeLyricTrack: PcRecordTrack | null;
  onSelectLyricTrack: (track: PcRecordTrack | null) => void;
  onOpenArtist: (album: PcRecordAlbum) => void;
  onOpenLabel: (labelName: string) => void;
  /** Optional scroll container ref (right column inside overlay). */
  rightColumnRef?: RefObject<HTMLDivElement>;
};

function trackIdentity(t: PcRecordTrack): string {
  return `${t.releaseId}:${t.discNumber}:${t.trackNumber}`;
}

function trackSignature(tracks: readonly PcRecordTrack[]): string {
  return tracks
    .map((t) => `${t.discNumber}:${t.trackNumber}:${t.title}:${t.duration ?? ""}`)
    .join("|");
}

function formatTrackNumber(n: number): string {
  return String(n).padStart(2, "0");
}

function RecordCopyCompareGrid({
  copies,
  highlightCopyId,
}: {
  copies: PcRecordCopy[];
  highlightCopyId?: string;
}) {
  const [expandedPaths, setExpandedPaths] = useState<Record<string, boolean>>(
    {}
  );

  const togglePath = (copyId: string) => {
    setExpandedPaths((prev) => ({ ...prev, [copyId]: !prev[copyId] }));
  };

  const rows: Array<{
    key: string;
    label: string;
    isPresent: boolean;
    render: (c: PcRecordCopy) => ReactNode;
  }> = [
    {
      key: "medium",
      label: "介质 / 定位",
      isPresent: copies.some((c) => c.medium || c.rawFormat || c.role),
      render: (c: PcRecordCopy) =>
        [c.medium ?? c.rawFormat, c.role].filter(Boolean).join(" · ") || "—",
    },
    {
      key: "edition",
      label: "发行版本",
      isPresent: copies.some((c) => Boolean(c.edition)),
      render: (c: PcRecordCopy) => c.edition || "—",
    },
    {
      key: "labelCatalog",
      label: "厂牌 / 目录号",
      isPresent: copies.some((c) => Boolean(c.label || c.catalogCode)),
      render: (c: PcRecordCopy) =>
        [c.label, c.catalogCode].filter(Boolean).join(" · ") || "—",
    },
    {
      key: "dateCountry",
      label: "发行日 / 国家",
      isPresent: copies.some((c) =>
        Boolean(c.releaseDateText || c.releaseYear || c.country)
      ),
      render: (c: PcRecordCopy) =>
        [c.releaseDateText ?? (c.releaseYear ? String(c.releaseYear) : ""), c.country]
          .filter(Boolean)
          .join(" · ") || "—",
    },
    {
      key: "barcode",
      label: "条码",
      isPresent: copies.some((c) => Boolean(c.barcode)),
      render: (c: PcRecordCopy) => c.barcode || "—",
    },
    {
      key: "acquiredAt",
      label: "购入日期",
      isPresent: copies.some((c) => Boolean(c.acquiredAt)),
      render: (c: PcRecordCopy) => c.acquiredAt || "—",
    },
    {
      key: "acquisitionChannel",
      label: "购入渠道",
      isPresent: copies.some((c) => Boolean(c.acquisitionChannel)),
      render: (c: PcRecordCopy) => c.acquisitionChannel || "—",
    },
    {
      key: "condition",
      label: "品相",
      isPresent: copies.some((c) => Boolean(c.conditionText || c.selfDeclaredText)),
      render: (c: PcRecordCopy) => c.conditionText || c.selfDeclaredText || "—",
    },
    {
      key: "shelf",
      label: "柜位",
      isPresent: copies.some((c) => Boolean(c.shelfLocation)),
      render: (c: PcRecordCopy) => c.shelfLocation || "—",
    },
    {
      key: "asset",
      label: "抓轨与备份",
      isPresent: copies.some(
        (c) => Boolean(c.attachedRipLabel || c.scanStatusText || c.ripPaths.length > 0)
      ),
      render: (c: PcRecordCopy) => {
        const hasPaths = c.ripPaths.length > 0;
        const expanded = Boolean(expandedPaths[c.copyId]);
        if (!c.attachedRipLabel && !c.scanStatusText && !hasPaths) {
          return "—";
        }
        return (
          <div className="pc-compare-asset">
            {c.scanStatusText && (
              <span className="pc-scan-status">
                {c.playable && (
                  <span className="pc-status-dot" aria-hidden="true" />
                )}
                {c.scanStatusText}
              </span>
            )}
            {c.attachedRipLabel && <span>{c.attachedRipLabel}</span>}
            {hasPaths && (
              <button
                type="button"
                className="pc-copy-path-toggle"
                aria-expanded={expanded}
                onClick={() => togglePath(c.copyId)}
              >
                {expanded ? "收起路径" : "路径"}
              </button>
            )}
            {hasPaths && expanded && (
              <div className="pc-copy-rip-path">
                {c.ripPaths.map((p: string) => (
                  <div key={p}>{p}</div>
                ))}
              </div>
            )}
          </div>
        );
      },
    },
    {
      key: "note",
      label: "单份手记",
      isPresent: copies.some((c) => Boolean(c.note)),
      render: (c: PcRecordCopy) => c.note || "—",
    },
  ];
  const visibleRows = rows.filter((r) => r.isPresent);

  return (
    <div className="pc-detail-compare-wrap">
      <table className="pc-detail-compare-table">
        <thead>
          <tr>
            <th scope="col" className="pc-compare-label-col">
              对比项
            </th>
            {copies.map((c) => (
              <th
                key={c.copyId}
                scope="col"
                className={
                  highlightCopyId === c.copyId ? "is-highlighted-col" : undefined
                }
              >
                <span className="pc-compare-col-index">{c.indexLabel}</span>
                {c.medium ? ` ${c.medium}` : ""}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {visibleRows.map((row) => (
            <tr key={row.key}>
              <th scope="row" className="pc-compare-label-col">
                {row.label}
              </th>
              {copies.map((c) => (
                <td
                  key={c.copyId}
                  className={
                    highlightCopyId === c.copyId
                      ? "is-highlighted-col"
                      : undefined
                  }
                >
                  {row.render(c)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/**
 * Shared enriched album detail body used by both:
 *   - Desktop non-fullscreen `RecordDetailOverlay` (`>=1024px`)
 *   - Compact Plan B full-page `RecordDetailView` (`<1024px`)
 *
 * Strictly obeys R8 honesty: tabs, release switchers, credits, archive fields,
 * comparison rows, and lyric triggers appear ONLY when authoritative data exists.
 */
export function RecordDetailContent({
  album,
  dataSource,
  highlightCopyId,
  revealRipCopyId,
  revealRipNonce,
  activeLyricTrack,
  onSelectLyricTrack,
  onOpenArtist,
  onOpenLabel,
  rightColumnRef,
}: RecordDetailContentProps) {
  const summary = formatHoldingsSummary(album.copies);
  const [activeTab, setActiveTab] = useState<DetailTabId>("copies");
  const [copyViewMode, setCopyViewMode] = useState<"list" | "compare">("list");
  const [selectedTrackReleaseId, setSelectedTrackReleaseId] = useState<
    string | null
  >(null);
  const [lyricLoading, setLyricLoading] = useState(false);
  const [lyricError, setLyricError] = useState(false);
  const [lyricResult, setLyricResult] = useState<PcResolvedLyrics | null>(null);
  const tabRefs = useRef<Record<string, HTMLButtonElement | null>>({});

  const distinctTrackReleases = useMemo(() => {
    const withTracks = album.releases.filter((r) => r.tracks.length > 0);
    if (withTracks.length <= 1) return [];
    const seen = new Set<string>();
    const distinct = [];
    for (const r of withTracks) {
      const sig = trackSignature(r.tracks);
      if (seen.has(sig)) continue;
      seen.add(sig);
      distinct.push(r);
    }
    return distinct.length >= 2 ? distinct : [];
  }, [album.releases]);

  const activeTracks = useMemo(() => {
    if (selectedTrackReleaseId) {
      const match = album.releases.find(
        (r) => r.releaseId === selectedTrackReleaseId && r.tracks.length > 0
      );
      if (match) return match.tracks;
    }
    return album.tracks;
  }, [album.releases, album.tracks, selectedTrackReleaseId]);

  const hasArchiveInfo = useMemo(() => {
    if (album.credits.length > 0) return true;
    return album.releases.some(
      (r) =>
        Boolean(r.barcode) ||
        Boolean(r.releaseDateText) ||
        Boolean(r.country) ||
        Boolean(r.notes) ||
        Boolean(r.linerNotes && r.linerNotes !== album.albumNote)
    );
  }, [album.credits.length, album.releases, album.albumNote]);

  const availableTabs = useMemo<
    Array<{ id: DetailTabId; label: string }>
  >(() => {
    const tabs: Array<{ id: DetailTabId; label: string }> = [
      { id: "copies", label: `藏品 (${album.copies.length})` },
    ];
    if (album.tracks.length > 0) {
      tabs.push({ id: "tracks", label: `曲目 (${activeTracks.length})` });
    }
    if (hasArchiveInfo) {
      tabs.push({ id: "archive", label: "演职员与档案" });
    }
    return tabs;
  }, [album.copies.length, album.tracks.length, activeTracks.length, hasArchiveInfo]);

  // Reset per-album transient tab/mode when switching albums.
  useEffect(() => {
    setActiveTab("copies");
    setCopyViewMode("list");
  }, [album.id]);

  // Keep selectedTrackReleaseId valid when available tracklist releases change.
  useEffect(() => {
    setSelectedTrackReleaseId((prev) =>
      prev && distinctTrackReleases.some((r) => r.releaseId === prev)
        ? prev
        : distinctTrackReleases[0]?.releaseId ?? null
    );
  }, [distinctTrackReleases]);

  // Ensure copies tab is active when opening specifically to highlight/reveal a copy.
  useEffect(() => {
    if (highlightCopyId || revealRipCopyId) {
      setActiveTab("copies");
      onSelectLyricTrack(null);
    }
  }, [highlightCopyId, revealRipCopyId, revealRipNonce, onSelectLyricTrack]);

  // Keep activeTab valid when data shape changes.
  useEffect(() => {
    if (!availableTabs.some((t) => t.id === activeTab)) {
      setActiveTab("copies");
    }
  }, [availableTabs, activeTab]);

  // Lazy-load lyrics when a lyric-enabled track is selected.
  useEffect(() => {
    if (!activeLyricTrack) {
      setLyricLoading(false);
      setLyricError(false);
      setLyricResult(null);
      return;
    }
    let cancelled = false;
    setLyricLoading(true);
    setLyricError(false);
    setLyricResult(null);

    resolvePcTrackLyrics({
      dataSource,
      releaseId: activeLyricTrack.releaseId,
      discNumber: activeLyricTrack.discNumber,
      trackNumber: activeLyricTrack.trackNumber,
    })
      .then((res) => {
        if (cancelled) return;
        setLyricResult(res);
        setLyricLoading(false);
      })
      .catch(() => {
        if (cancelled) return;
        setLyricError(true);
        setLyricLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [activeLyricTrack, dataSource]);

  const discGroups = useMemo(() => {
    const map = new Map<number, PcRecordTrack[]>();
    for (const t of activeTracks) {
      const d = t.discNumber > 0 ? t.discNumber : 1;
      const list = map.get(d);
      if (list) list.push(t);
      else map.set(d, [t]);
    }
    return Array.from(map.entries()).sort((a, b) => a[0] - b[0]);
  }, [activeTracks]);

  const lyricTracks = useMemo(
    () => activeTracks.filter((t) => t.hasLyrics),
    [activeTracks]
  );

  const activeLyricIdx = useMemo(() => {
    if (!activeLyricTrack) return -1;
    const id = trackIdentity(activeLyricTrack);
    return lyricTracks.findIndex((t) => trackIdentity(t) === id);
  }, [activeLyricTrack, lyricTracks]);

  const prevLyricTrack = activeLyricIdx > 0 ? lyricTracks[activeLyricIdx - 1] : null;
  const nextLyricTrack =
    activeLyricIdx >= 0 && activeLyricIdx < lyricTracks.length - 1
      ? lyricTracks[activeLyricIdx + 1]
      : null;

  const primaryReleaseMeta = useMemo(() => {
    const primary =
      album.releases.find((r) => r.releaseStatus === "confirmed") ??
      album.releases[0];
    if (!primary) return [];
    const items: Array<{ label: string; value: string }> = [];
    if (primary.releaseDateText) {
      items.push({ label: "发行日期", value: primary.releaseDateText });
    }
    if (primary.country) {
      items.push({ label: "发行地区", value: primary.country });
    }
    if (primary.barcode) {
      items.push({ label: "条码", value: primary.barcode });
    }
    return items;
  }, [album.releases]);

  const archiveReleases = useMemo(
    () =>
      album.releases.filter(
        (r) =>
          Boolean(r.releaseDateText) ||
          Boolean(r.country) ||
          Boolean(r.barcode) ||
          Boolean(r.notes) ||
          Boolean(r.linerNotes && r.linerNotes !== album.albumNote)
      ),
    [album.releases, album.albumNote]
  );

  const handleTabKeyDown = (
    e: KeyboardEvent<HTMLButtonElement>,
    idx: number
  ) => {
    if (availableTabs.length <= 1) return;
    let nextIdx = -1;
    if (e.key === "ArrowRight") nextIdx = (idx + 1) % availableTabs.length;
    else if (e.key === "ArrowLeft")
      nextIdx = (idx - 1 + availableTabs.length) % availableTabs.length;
    else if (e.key === "Home") nextIdx = 0;
    else if (e.key === "End") nextIdx = availableTabs.length - 1;
    if (nextIdx >= 0) {
      e.preventDefault();
      const target = availableTabs[nextIdx];
      setActiveTab(target.id);
      if (target.id !== "tracks") onSelectLyricTrack(null);
      tabRefs.current[target.id]?.focus();
    }
  };

  const showTabBar = availableTabs.length > 1;
  const effectiveTab: DetailTabId =
    activeLyricTrack !== null ? "tracks" : activeTab;

  return (
    <div className="pc-detail-layout">
      <div className="pc-detail-left">
        <CoverVisual album={album} priority />
        <h2 className="pc-detail-title">{album.title}</h2>
        <div className="pc-detail-meta">
          {album.artist && (
            <>
              <button
                type="button"
                className="pc-entity-link"
                onClick={() => onOpenArtist(album)}
              >
                {album.artist}
              </button>
              <span aria-hidden="true">·</span>
            </>
          )}
          <span className="pc-meta-year">
            {album.year == null ? "年份未详" : album.year}
          </span>
          {album.label && (
            <>
              <span aria-hidden="true">·</span>
              <button
                type="button"
                className="pc-entity-link"
                onClick={() => onOpenLabel(album.label)}
              >
                {album.label}
              </button>
            </>
          )}
        </div>

        <div className="pc-detail-action-row">
          <span className="pc-holdings-summary">{summary.booth}</span>
        </div>

        {primaryReleaseMeta.length > 0 && (
          <dl className="pc-detail-fact-list">
            {primaryReleaseMeta.map((item) => (
              <div key={item.label} className="pc-detail-fact-item">
                <dt>{item.label}</dt>
                <dd>{item.value}</dd>
              </div>
            ))}
          </dl>
        )}
      </div>

      <div ref={rightColumnRef} className="pc-detail-right">
        {showTabBar && (
          <div className="pc-detail-tabs" role="tablist" aria-label="档案分段">
            {availableTabs.map((tab, idx) => {
              const selected = effectiveTab === tab.id;
              return (
                <button
                  key={tab.id}
                  ref={(el) => {
                    tabRefs.current[tab.id] = el;
                  }}
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  tabIndex={selected ? 0 : -1}
                  className={`pc-detail-tab${selected ? " is-active" : ""}`}
                  onClick={() => {
                    setActiveTab(tab.id);
                    if (tab.id !== "tracks") onSelectLyricTrack(null);
                  }}
                  onKeyDown={(e) => handleTabKeyDown(e, idx)}
                >
                  {tab.label}
                </button>
              );
            })}
          </div>
        )}

        {effectiveTab === "copies" && (
          <div role={showTabBar ? "tabpanel" : undefined}>
            <div className="pc-detail-section-head">
              <div className="pc-section-label">
                {showTabBar ? "收藏明细" : "藏品记录"}
              </div>
              {album.copies.length >= 2 && (
                <div
                  className="pc-compare-toggle"
                  role="group"
                  aria-label="藏品查看方式"
                >
                  <button
                    type="button"
                    className={`pc-compare-toggle-btn${copyViewMode === "list" ? " is-active" : ""}`}
                    aria-pressed={copyViewMode === "list"}
                    onClick={() => setCopyViewMode("list")}
                  >
                    列表
                  </button>
                  <button
                    type="button"
                    className={`pc-compare-toggle-btn${copyViewMode === "compare" ? " is-active" : ""}`}
                    aria-pressed={copyViewMode === "compare"}
                    onClick={() => setCopyViewMode("compare")}
                  >
                    并列对比
                  </button>
                </div>
              )}
            </div>

            {copyViewMode === "compare" && album.copies.length >= 2 ? (
              <>
                <RecordCopyCompareGrid
                  copies={album.copies}
                  highlightCopyId={highlightCopyId}
                />
                {album.albumNote && (
                  <section className="pc-album-notes-section">
                    <div className="pc-section-label">专辑手记</div>
                    <p className="pc-album-notes-body">{album.albumNote}</p>
                  </section>
                )}
              </>
            ) : (
              <RecordCopiesList
                album={album}
                highlightCopyId={highlightCopyId}
                revealRipCopyId={revealRipCopyId}
                revealRipNonce={revealRipNonce}
              />
            )}
          </div>
        )}

        {effectiveTab === "tracks" && (
          <div role="tabpanel">
            {activeLyricTrack ? (
              <div className="pc-lyric-panel">
                <div className="pc-lyric-header">
                  <button
                    type="button"
                    className="pc-lyric-back-btn"
                    onClick={() => onSelectLyricTrack(null)}
                  >
                    <ChevronLeft size={14} aria-hidden="true" />
                    <span>返回曲目表</span>
                  </button>
                  {lyricResult?.sourceLabel && (
                    <span className="pc-lyric-source">
                      {lyricResult.sourceLabel}
                    </span>
                  )}
                </div>

                <div className="pc-lyric-track-meta">
                  <span className="pc-meta-mono">
                    {discGroups.length >= 2
                      ? `Disc ${activeLyricTrack.discNumber} · `
                      : ""}
                    {formatTrackNumber(activeLyricTrack.trackNumber)}
                  </span>
                  <h3 className="pc-lyric-track-title">
                    {activeLyricTrack.title}
                  </h3>
                </div>

                <div className="pc-lyric-body">
                  {lyricLoading ? (
                    <p className="pc-meta-mono">正在读取歌词…</p>
                  ) : lyricError ? (
                    <p className="pc-meta-mono">歌词读取失败，请稍后重试。</p>
                  ) : !lyricResult ? (
                    <p className="pc-meta-mono">当前曲目暂无可显示歌词。</p>
                  ) : (
                    <div className="pc-lyric-text">{lyricResult.text}</div>
                  )}
                </div>

                {lyricTracks.length > 1 && (
                  <div className="pc-lyric-footer">
                    <button
                      type="button"
                      className="pc-lyric-nav-btn"
                      disabled={!prevLyricTrack}
                      onClick={() =>
                        prevLyricTrack && onSelectLyricTrack(prevLyricTrack)
                      }
                    >
                      <ChevronLeft size={14} aria-hidden="true" />
                      <span>
                        {prevLyricTrack ? prevLyricTrack.title : "上一首"}
                      </span>
                    </button>
                    <button
                      type="button"
                      className="pc-lyric-nav-btn is-next"
                      disabled={!nextLyricTrack}
                      onClick={() =>
                        nextLyricTrack && onSelectLyricTrack(nextLyricTrack)
                      }
                    >
                      <span>
                        {nextLyricTrack ? nextLyricTrack.title : "下一首"}
                      </span>
                      <ChevronRight size={14} aria-hidden="true" />
                    </button>
                  </div>
                )}
              </div>
            ) : (
              <div className="pc-tracklist">
                {distinctTrackReleases.length >= 2 && (
                  <div
                    className="pc-track-release-switcher"
                    role="group"
                    aria-label="选择曲目表版本"
                  >
                    {distinctTrackReleases.map((r) => {
                      const active = r.releaseId === selectedTrackReleaseId;
                      return (
                        <button
                          key={r.releaseId}
                          type="button"
                          className={`pc-track-release-pill${active ? " is-active" : ""}`}
                          aria-pressed={active}
                          onClick={() => setSelectedTrackReleaseId(r.releaseId)}
                        >
                          {r.edition}
                          {r.catalogCode ? ` · ${r.catalogCode}` : ""}
                        </button>
                      );
                    })}
                  </div>
                )}

                {discGroups.map(([discNo, tracks]) => (
                  <section key={discNo} className="pc-disc-group">
                    {discGroups.length >= 2 && (
                      <h3 className="pc-disc-heading">Disc {discNo}</h3>
                    )}
                    <ol className="pc-track-rows">
                      {tracks.map((t) => {
                        const key = trackIdentity(t);
                        if (t.hasLyrics) {
                          return (
                            <li key={key} className="pc-track-row is-interactive">
                              <button
                                type="button"
                                className="pc-track-lyric-btn"
                                onClick={() => onSelectLyricTrack(t)}
                              >
                                <span className="pc-track-no">
                                  {formatTrackNumber(t.trackNumber)}
                                </span>
                                <span className="pc-track-title">{t.title}</span>
                                <span className="pc-track-lyric-cue">
                                  <FileText size={12} aria-hidden="true" />
                                  <span>歌词</span>
                                </span>
                                <span className="pc-track-duration">
                                  {t.duration ?? ""}
                                </span>
                              </button>
                            </li>
                          );
                        }
                        return (
                          <li key={key} className="pc-track-row">
                            <span className="pc-track-no">
                              {formatTrackNumber(t.trackNumber)}
                            </span>
                            <span className="pc-track-title">{t.title}</span>
                            <span className="pc-track-duration">
                              {t.duration ?? ""}
                            </span>
                          </li>
                        );
                      })}
                    </ol>
                  </section>
                ))}
              </div>
            )}
          </div>
        )}

        {effectiveTab === "archive" && (
          <div role="tabpanel" className="pc-archive-panel">
            {album.credits.length > 0 && (
              <section className="pc-archive-section">
                <div className="pc-section-label">演职员</div>
                <dl className="pc-credits-list">
                  {album.credits.map((entry) => (
                    <div
                      key={`${entry.role}\0${entry.value}`}
                      className="pc-credit-row"
                    >
                      <dt className="pc-credit-role">{entry.role}</dt>
                      <dd className="pc-credit-value">{entry.value}</dd>
                    </div>
                  ))}
                </dl>
              </section>
            )}

            {archiveReleases.length > 0 && (
              <section className="pc-archive-section">
                <div className="pc-section-label">发行档案</div>
                <div className="pc-archive-releases">
                  {archiveReleases.map((rel) => (
                    <article
                      key={rel.releaseId}
                      className="pc-archive-release-block"
                    >
                      <div className="pc-archive-release-head">
                        <span>{rel.edition}</span>
                        {rel.catalogCode && (
                          <span className="pc-meta-mono">{rel.catalogCode}</span>
                        )}
                      </div>
                      <dl className="pc-archive-meta-grid">
                        {rel.releaseDateText && (
                          <div>
                            <dt>发行日期</dt>
                            <dd>{rel.releaseDateText}</dd>
                          </div>
                        )}
                        {rel.country && (
                          <div>
                            <dt>发行地区</dt>
                            <dd>{rel.country}</dd>
                          </div>
                        )}
                        {rel.barcode && (
                          <div>
                            <dt>条码</dt>
                            <dd>{rel.barcode}</dd>
                          </div>
                        )}
                      </dl>
                      {rel.notes && (
                        <p className="pc-archive-release-notes">{rel.notes}</p>
                      )}
                      {rel.linerNotes && rel.linerNotes !== album.albumNote && (
                        <p className="pc-archive-release-notes">
                          {rel.linerNotes}
                        </p>
                      )}
                    </article>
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
