import { useEffect, useMemo, useRef, useState, type ChangeEvent } from "react";
import type {
  ApiPopAlbum,
  ClassicalComposerSummary,
  ClassicalWorkSummaryDTO,
  DataSourceMode,
  IntakePullPreviewItem,
  IntakePullPreviewResponse,
  IntakeSearchCandidate,
  MobileViewId,
  NavEntryType,
  SearchHitDTO,
  SearchResponseDTO,
} from "../types";
import { mobileApi } from "../api";
import { ERA_LABELS } from "../palettes";
import { toCoverThumbUrl } from "../../lib/coverThumb";
import { BottomSheet } from "./BottomSheet";
import {
  buildIntakeSearchParams,
  formatCatalogueCode,
  resolveSearchHitTarget,
} from "../navigation";
import {
  MAX_INTAKE_FILE_BYTES,
  countIntakeTextRecords,
  formatCloudPullCommitSummary,
  formatCloudPullPreviewSummary,
  resolveDefaultIntakeTab,
  summarizeIntakePreview,
  type IntakePreviewSummary,
  type IntakeTabId,
} from "../intakeHelpers";
import { getArtistInitialChar } from "./shared";
import { formatSearchHitSubtitle, resolveDisplayName } from "../artistFallback";

interface BottomDockProps {
  mode: DataSourceMode;
  view: MobileViewId;
  showNavigatorOrb: boolean;
  intakeEnabled: boolean;
  intakeQueueConfigured: boolean;
  popAlbums: ApiPopAlbum[];
  classicalWorks: ClassicalWorkSummaryDTO[];
  classicalComposers: ClassicalComposerSummary[];
  currentPopIdx: number;
  currentClassicalIdx: number;
  onSelectView: (view: MobileViewId) => void;
  onJumpPopIdx: (idx: number) => void;
  onJumpClassicalIdx: (idx: number) => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
  onToast: (msg: string) => void;
  onIntakeCommitted: () => void;
}

const MAX_NAVI_HITS = 12;
const QUICK_SEARCH_HINTS = [
  { query: "巴赫", tag: "古典作曲家" },
  { query: "BWV", tag: "作品编号" },
  { query: "Lamp", tag: "流行艺人" },
  { query: "OK Computer", tag: "流行专辑" },
  { query: "Gould", tag: "演绎者" },
] as const;

export function BottomOverlays({
  mode,
  view,
  showNavigatorOrb,
  intakeEnabled,
  intakeQueueConfigured,
  popAlbums,
  classicalWorks,
  classicalComposers,
  currentPopIdx,
  currentClassicalIdx,
  onSelectView,
  onJumpPopIdx,
  onJumpClassicalIdx,
  onOpenDetail,
  onToast,
  onIntakeCommitted,
}: BottomDockProps) {
  const [hallPopoverOpen, setHallPopoverOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [searchFocused, setSearchFocused] = useState(false);
  const [searchResult, setSearchResult] = useState<SearchResponseDTO | null>(null);
  const [searching, setSearching] = useState(false);
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({});
  const [navSheetOpen, setNavSheetOpen] = useState(false);
  const [intakeSheetOpen, setIntakeSheetOpen] = useState(false);

  // Quick Navigator state
  const [naviFilter, setNaviFilter] = useState("");
  const [naviActiveLetter, setNaviActiveLetter] = useState<string | null>(null);
  const [scrubIdx, setScrubIdx] = useState(0);

  // Intake form state
  const [intakeTab, setIntakeTab] = useState<IntakeTabId>(() =>
    resolveDefaultIntakeTab(intakeQueueConfigured)
  );
  const [cloudPreview, setCloudPreview] = useState<IntakePullPreviewResponse | null>(null);
  const [barcode, setBarcode] = useState("");
  const [artist, setArtist] = useState("");
  const [title, setTitle] = useState("");
  const [catno, setCatno] = useState("");
  const [label, setLabel] = useState("");
  const [matchedCandidate, setMatchedCandidate] = useState<IntakeSearchCandidate | null>(null);
  const [ndjsonText, setNdjsonText] = useState("");
  const [ndjsonFileName, setNdjsonFileName] = useState<string | null>(null);
  const [ndjsonPreview, setNdjsonPreview] = useState<IntakePreviewSummary | null>(null);
  const [intakeBusy, setIntakeBusy] = useState(false);
  const [intakeFeedback, setIntakeFeedback] = useState<string | null>(null);

  const ndjsonFileInputRef = useRef<HTMLInputElement>(null);
  const ndjsonFallbackInputRef = useRef<HTMLInputElement>(null);
  const pressTimer = useRef<number | null>(null);
  const longPressed = useRef(false);
  const searchInputRef = useRef<HTMLInputElement>(null);

  const canWriteIntake = mode === "live" && intakeEnabled;

  // Reset default intake tab when opening the sheet
  useEffect(() => {
    if (!intakeSheetOpen) return;
    setIntakeTab(resolveDefaultIntakeTab(intakeQueueConfigured));
    setIntakeFeedback(null);
  }, [intakeSheetOpen, intakeQueueConfigured]);

  // Sync navigator scrubber when opening
  useEffect(() => {
    if (!navSheetOpen) return;
    setNaviFilter("");
    setNaviActiveLetter(null);
    setScrubIdx(view === "classical" ? currentClassicalIdx : currentPopIdx);
  }, [navSheetOpen, view, currentPopIdx, currentClassicalIdx]);

  // Debounced (180ms) backend FTS5 search
  useEffect(() => {
    const q = searchQuery.trim();
    if (!q) {
      setSearchResult(null);
      setSearching(false);
      return;
    }
    let cancelled = false;
    setSearching(true);
    const timer = window.setTimeout(() => {
      mobileApi
        .search(mode, q, 20)
        .then((res) => {
          if (!cancelled) {
            setSearchResult(res);
            setExpandedGroups({});
          }
        })
        .catch(() => {
          if (!cancelled) setSearchResult(null);
        })
        .finally(() => {
          if (!cancelled) setSearching(false);
        });
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [mode, searchQuery]);

  const handleHomePointerDown = () => {
    longPressed.current = false;
    pressTimer.current = window.setTimeout(() => {
      longPressed.current = true;
      setHallPopoverOpen((v) => !v);
    }, 320);
  };

  const handleHomePointerUp = () => {
    if (pressTimer.current !== null) {
      window.clearTimeout(pressTimer.current);
      pressTimer.current = null;
    }
    if (!longPressed.current) {
      if (hallPopoverOpen) {
        setHallPopoverOpen(false);
      } else if (view === "lobby") {
        document.getElementById("ml-home-scroll")?.scrollTo({ top: 0, behavior: "smooth" });
      } else {
        onSelectView("lobby");
      }
    }
  };

  const closeSearch = () => {
    setSearchFocused(false);
    setSearchQuery("");
    searchInputRef.current?.blur();
  };

  const handleSelectHit = (hit: SearchHitDTO) => {
    closeSearch();
    const target = resolveSearchHitTarget(hit);
    if (target) {
      onOpenDetail(target.type, target.id);
    }
  };

  const handleCloudPullPreview = async () => {
    if (mode === "synthetic") {
      setIntakeFeedback("当前为合成样本只读模式，连接真实账本服务后可拉取云端队列。");
      return;
    }
    if (!intakeEnabled) {
      setIntakeFeedback("当前服务器以只读模式运行，请使用 --enable-intake 启动后再拉取云端队列。");
      return;
    }
    if (!intakeQueueConfigured) {
      setIntakeFeedback("尚未配置云端队列地址或密钥（MUSICLIB_INTAKE_QUEUE_URL / MUSICLIB_INTAKE_QUEUE_TOKEN）。");
      return;
    }
    setIntakeBusy(true);
    setIntakeFeedback(null);
    setCloudPreview(null);
    try {
      const res = await mobileApi.intakePullPreview(mode);
      setCloudPreview(res);
      setIntakeFeedback(formatCloudPullPreviewSummary(res));
    } catch (err) {
      setIntakeFeedback(`拉取失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setIntakeBusy(false);
    }
  };

  const handleCloudPullCommit = async () => {
    if (!canWriteIntake) {
      setIntakeFeedback(
        mode === "synthetic"
          ? "当前为合成样本只读模式，无法写入真实账本。"
          : "当前服务器未开启 --enable-intake，无法写入真实账本。"
      );
      return;
    }
    if (!intakeQueueConfigured) {
      setIntakeFeedback("尚未配置云端队列地址或密钥（MUSICLIB_INTAKE_QUEUE_URL / MUSICLIB_INTAKE_QUEUE_TOKEN）。");
      return;
    }
    setIntakeBusy(true);
    setIntakeFeedback(null);
    try {
      const res = await mobileApi.intakePullCommit(mode);
      const summary = formatCloudPullCommitSummary(res);
      setIntakeFeedback(summary);
      setCloudPreview(null);
      onToast(summary);
      onIntakeCommitted();
    } catch (err) {
      setIntakeFeedback(`云端同步受阻：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setIntakeBusy(false);
    }
  };

  const handleIntakeLookupAndPreview = async () => {
    if (!canWriteIntake) {
      setIntakeFeedback(
        mode === "synthetic"
          ? "当前为合成样本只读模式，请连接真实账本并开启 --enable-intake。"
          : "当前服务器以只读模式运行，请使用 --enable-intake 启动后再提交入库。"
      );
      return;
    }
    const built = buildIntakeSearchParams({ barcode, catno, label, artist, title });
    if (built.error || !built.params) {
      setIntakeFeedback(built.error ?? "请填写有效的检索条件。");
      return;
    }
    setIntakeBusy(true);
    setIntakeFeedback(null);
    try {
      const res = await mobileApi.intakeSearch(built.params);
      const list = res.candidates ?? [];
      if (list.length === 0) {
        setMatchedCandidate(null);
        setIntakeFeedback("外部目录未命中候选，可直接切换至 JSON/NDJSON 或补全艺人/标题后入库。");
      } else {
        const top = list[0];
        setMatchedCandidate(top);
        setArtist(top.artist || artist);
        setTitle(top.title || title);
        setCatno(top.catalog_no || catno);
        setLabel(top.label || label);
        if (top.barcode && !barcode.trim()) {
          setBarcode(top.barcode);
        }
        const metaBits = [top.label, top.catalog_no, top.release_year ? String(top.release_year) : ""]
          .filter(Boolean)
          .join(" · ");
        setIntakeFeedback(
          `已匹配到 ${list.length} 条候选，首选：${top.artist}《${top.title}》${metaBits ? `（${metaBits}）` : ""}`
        );
      }
    } catch (err) {
      setIntakeFeedback(`检索失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setIntakeBusy(false);
    }
  };

  const ndjsonStats = useMemo(() => countIntakeTextRecords(ndjsonText), [ndjsonText]);

  const handleNdjsonFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    if (file.size > MAX_INTAKE_FILE_BYTES) {
      setIntakeFeedback(`文件过大（${(file.size / 1024 / 1024).toFixed(1)} MiB），上限为 15 MiB。`);
      return;
    }
    try {
      const text = await file.text();
      setNdjsonText(text);
      setNdjsonFileName(file.name);
      setNdjsonPreview(null);
      const stats = countIntakeTextRecords(text);
      if (stats.recordCount === 0) {
        setIntakeFeedback(`已读取 ${file.name}，但未检测到有效记录内容。`);
      } else {
        setIntakeFeedback(`已载入 ${file.name}：检测到 ${stats.lineCount} 行 / ${stats.recordCount} 条记录，建议先预览再提交。`);
      }
    } catch (err) {
      setIntakeFeedback(`读取文件失败：${err instanceof Error ? err.message : String(err)}`);
    }
  };

  const handleNdjsonPreview = async () => {
    if (!canWriteIntake) {
      setIntakeFeedback(
        mode === "synthetic"
          ? "当前为合成样本只读模式，无法预览真实入库。"
          : "当前服务器以只读模式运行，请使用 --enable-intake 启动后再预览入库。"
      );
      return;
    }
    const raw = ndjsonText.trim();
    if (!raw) {
      setIntakeFeedback("请先选择 .ndjson / .json 文件或粘贴内容。");
      return;
    }
    setIntakeBusy(true);
    setIntakeFeedback(null);
    setNdjsonPreview(null);
    try {
      const res = await mobileApi.intakePreview(raw);
      const summary = summarizeIntakePreview(res);
      setNdjsonPreview(summary);
      setIntakeFeedback(summary.text);
    } catch (err) {
      setIntakeFeedback(`预览失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setIntakeBusy(false);
    }
  };

  const handleIntakeCommit = async () => {
    if (!canWriteIntake) {
      setIntakeFeedback(
        mode === "synthetic"
          ? "当前为合成样本只读模式，无法写入真实账本。"
          : "当前服务器未开启 --enable-intake，无法写入真实账本。"
      );
      return;
    }
    if (intakeTab === "lookup" && (!artist.trim() || !title.trim())) {
      setIntakeFeedback("提交入库前请至少填写艺人（Artist）与专辑标题（Title）。");
      return;
    }
    setIntakeBusy(true);
    setIntakeFeedback(null);
    try {
      const payload =
        intakeTab === "ndjson"
          ? ndjsonText.trim()
          : {
              schema: "intake_item/v1",
              idempotency_key: `mobile-v5-${Date.now()}`,
              artist: artist.trim(),
              title: title.trim(),
              barcode: barcode.trim() || undefined,
              catalog_no: catno.trim() || undefined,
              label: label.trim() || undefined,
              release_year: matchedCandidate?.release_year ?? undefined,
              country: matchedCandidate?.country || undefined,
              format: matchedCandidate?.format || "CD",
              discogs_release_id: matchedCandidate?.discogs_release_id ?? undefined,
              discogs_master_id: matchedCandidate?.discogs_master_id ?? undefined,
              mbid: matchedCandidate?.mbid || undefined,
              discogs_cover_url: matchedCandidate?.discogs_cover_url || undefined,
            };
      if (!payload || (typeof payload === "string" && !payload)) {
        setIntakeFeedback("请先粘贴 intake_item/v1 JSON 或 NDJSON 内容。");
        setIntakeBusy(false);
        return;
      }
      const res = await mobileApi.intakeCommit(payload);
      const replayedCount = typeof res.replayed === "number" ? res.replayed : 0;
      const summary =
        res.committed !== undefined
          ? `批量入库完成：新增 ${res.committed}，重放 ${replayedCount}，阻断 ${res.blocked ?? 0}`
          : res.replayed
          ? "该幂等键已入库（安全重放）。"
          : "已正式写入收藏账本。";
      setIntakeFeedback(summary);
      onToast(summary);
      onIntakeCommitted();
    } catch (err) {
      setIntakeFeedback(`入库受阻：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setIntakeBusy(false);
    }
  };

  // Quick Navigator computed data
  const popDecadeCounts = useMemo(() => {
    const m = new Map<string, number>();
    for (const a of popAlbums) {
      if (!a.first_release_year) continue;
      const dec = `${Math.floor(a.first_release_year / 10) * 10}s`;
      m.set(dec, (m.get(dec) ?? 0) + 1);
    }
    return [...m.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [popAlbums]);

  const popByLetter = useMemo(() => {
    const m = new Map<string, Array<{ album: ApiPopAlbum; idx: number }>>();
    popAlbums.forEach((album, idx) => {
      const key = getArtistInitialChar(album.artist_display);
      const list = m.get(key) ?? [];
      list.push({ album, idx });
      m.set(key, list);
    });
    return m;
  }, [popAlbums]);

  const classicalEraCounts = useMemo(() => {
    const m = new Map<string, number>();
    for (const w of classicalWorks) {
      const era = w.era ?? "other";
      m.set(era, (m.get(era) ?? 0) + 1);
    }
    return [...m.entries()];
  }, [classicalWorks]);

  const naviHits = useMemo(() => {
    const q = naviFilter.trim().toLowerCase();
    if (view === "pop") {
      if (q) {
        if (q.startsWith("#")) {
          const n = parseInt(q.slice(1), 10);
          if (!Number.isNaN(n) && n >= 1 && n <= popAlbums.length) {
            return [{ idx: n - 1, title: popAlbums[n - 1].title, sub: popAlbums[n - 1].artist_display, meta: `#${n} · ${popAlbums[n - 1].first_release_year ?? ""}` }];
          }
          return [];
        }
        return popAlbums
          .map((a, idx) => ({ a, idx }))
          .filter(({ a }) =>
            `${a.title} ${a.artist_display} ${a.first_release_year ?? ""}`.toLowerCase().includes(q)
          )
          .map(({ a, idx }) => ({ idx, title: a.title, sub: a.artist_display, meta: `#${idx + 1} · ${a.first_release_year ?? ""}` }));
      }
      if (naviActiveLetter) {
        return (popByLetter.get(naviActiveLetter) ?? []).map(({ album, idx }) => ({
          idx,
          title: album.title,
          sub: album.artist_display,
          meta: `#${idx + 1} · ${album.first_release_year ?? ""}`,
        }));
      }
      return [];
    }

    if (!q) return [];
    if (q.startsWith("#")) {
      const n = parseInt(q.slice(1), 10);
      if (!Number.isNaN(n) && n >= 1 && n <= classicalWorks.length) {
        const w = classicalWorks[n - 1];
        return [{ idx: n - 1, title: w.title, sub: resolveDisplayName(w.composer_display_name, w.composer_canonical_name, "作曲家"), meta: formatCatalogueCode(w.catalogue_system, w.catalogue_number) || `#${n}` }];
      }
      return [];
    }
    return classicalWorks
      .map((w, idx) => ({ w, idx }))
      .filter(({ w }) =>
        `${w.title} ${resolveDisplayName(w.composer_display_name, w.composer_canonical_name, "")} ${w.composer_canonical_name} ${w.catalogue_system ?? ""} ${w.catalogue_number ?? ""}`.toLowerCase().includes(q)
      )
      .map(({ w, idx }) => ({
        idx,
        title: w.title,
        sub: resolveDisplayName(w.composer_display_name, w.composer_canonical_name, "作曲家"),
        meta: formatCatalogueCode(w.catalogue_system, w.catalogue_number) || `#${idx + 1}`,
      }));
  }, [naviFilter, naviActiveLetter, view, popAlbums, popByLetter, classicalWorks]);

  const searchGroups: Array<{
    key: keyof Pick<SearchResponseDTO, "works" | "albums" | "people" | "catalogs">;
    label: string;
  }> = [
    { key: "works", label: "古典 · 作品" },
    { key: "albums", label: "专辑 / 发行" },
    { key: "people", label: "人物 · 艺人 / 作曲家 / 演绎者" },
    { key: "catalogs", label: "厂牌 · 目录号" },
  ];

  const totalHits = searchResult
    ? searchResult.works.length +
      searchResult.albums.length +
      searchResult.people.length +
      searchResult.catalogs.length
    : 0;

  const naviTotal = view === "classical" ? classicalWorks.length : popAlbums.length;
  const safeScrub = Math.max(0, Math.min(Math.max(0, naviTotal - 1), scrubIdx));
  const activeScrubPop = view === "pop" ? popAlbums[safeScrub] : undefined;
  const activeScrubCl = view === "classical" ? classicalWorks[safeScrub] : undefined;

  return (
    <>
      {/* Long-press Hall Popover (above Left Home Orb) */}
      {hallPopoverOpen && (
        <div
          className="ml-home-hold-backdrop"
          onClick={() => setHallPopoverOpen(false)}
        >
          <div className="ml-home-hold-menu" onClick={(e) => e.stopPropagation()}>
            {[
              { id: "lobby" as const, label: "大堂 · 今日策展" },
              { id: "pop" as const, label: "流行馆" },
              { id: "classical" as const, label: "古典馆" },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                className={`ml-hold-item ${view === item.id ? "active" : ""}`}
                onClick={() => {
                  setHallPopoverOpen(false);
                  onSelectView(item.id);
                }}
              >
                <span>{item.label}</span>
                {view === item.id && <span className="ml-hold-dot-ind" />}
              </button>
            ))}
          </div>
        </div>
      )}

      {/* Upward Smoked-Glass Search Results Sheet */}
      {searchFocused && (
        <div className="ml-search-up-backdrop" onClick={closeSearch}>
          <div
            className="ml-search-up-sheet"
            role="region"
            aria-label="全馆检索结果"
            onClick={(e) => e.stopPropagation()}
          >
            {!searchQuery.trim() ? (
              <>
                <div className="ml-cmdk-group-title">快捷直达</div>
                {QUICK_SEARCH_HINTS.map((h) => (
                  <button
                    key={h.query}
                    type="button"
                    className="ml-cmdk-hit"
                    onClick={() => {
                      setSearchQuery(h.query);
                      searchInputRef.current?.focus();
                    }}
                  >
                    <span>{h.query}</span>
                    <span className="ml-cmdk-tag">{h.tag}</span>
                  </button>
                ))}
              </>
            ) : searching ? (
              <div style={{ padding: "20px 0", textAlign: "center", fontSize: 13, color: "var(--text-3)" }}>
                检索中…
              </div>
            ) : totalHits === 0 ? (
              <div style={{ padding: "20px 0", textAlign: "center", fontSize: 13, color: "var(--text-3)" }}>
                未找到「{searchQuery}」
              </div>
            ) : (
              searchResult &&
              searchGroups.map(({ key, label }) => {
                const list = searchResult[key];
                if (!list || list.length === 0) return null;
                const isExp = Boolean(expandedGroups[key]);
                const shown = isExp ? list : list.slice(0, 5);
                return (
                  <div key={key}>
                    <div className="ml-cmdk-group-title">
                      {label} ({list.length})
                    </div>
                    {shown.map((hit, hitIdx) => (
                      <button
                        key={`${hit.group}-${hit.id || hit.title}-${hitIdx}`}
                        type="button"
                        className="ml-cmdk-hit"
                        onClick={() => handleSelectHit(hit)}
                      >
                        <div style={{ display: "flex", alignItems: "center", gap: 10, minWidth: 0 }}>
                          {hit.cover_url && (
                            <div
                              style={{
                                width: 34,
                                height: 34,
                                borderRadius: 5,
                                overflow: "hidden",
                                flexShrink: 0,
                                background: "var(--hero-grad)",
                              }}
                            >
                              <img
                                src={toCoverThumbUrl(hit.cover_url, 300) ?? undefined}
                                alt=""
                                loading="lazy"
                                style={{ width: "100%", height: "100%", objectFit: "cover", display: "block" }}
                              />
                            </div>
                          )}
                          <div style={{ minWidth: 0 }}>
                            <div style={{ fontSize: 13.5, fontWeight: 560, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                              {hit.title}
                            </div>
                            {hit.subtitle && (
                              <div style={{ fontSize: 11, color: "var(--text-3)", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                                {formatSearchHitSubtitle(hit)}
                              </div>
                            )}
                          </div>
                        </div>
                        <span className="ml-cmdk-tag">
                          {hit.repertoire === "classical" ? "古典" : "流行"}
                        </span>
                      </button>
                    ))}
                    {!isExp && list.length > 5 && (
                      <button
                        type="button"
                        style={{
                          width: "100%",
                          border: "none",
                          background: "transparent",
                          color: "var(--accent)",
                          fontSize: 12,
                          fontWeight: 560,
                          padding: "6px 0",
                          cursor: "pointer",
                        }}
                        onClick={() =>
                          setExpandedGroups((prev) => ({ ...prev, [key]: true }))
                        }
                      >
                        展开全部 {list.length} 条
                      </button>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </div>
      )}

      {/* 52px 3-Part Liquid Glass Bottom Dock */}
      <div className="ml-bottom-scrim" aria-hidden="true" />
      <nav aria-label="主导航" className="ml-bottom-dock">
        {/* LEFT ORB: Tap = Home/ScrollTop, Long-press = Halls Popover */}
        <button
          type="button"
          className={`ml-dock-orb ${view === "lobby" ? "is-home-active" : ""}`}
          onPointerDown={handleHomePointerDown}
          onPointerUp={handleHomePointerUp}
          onPointerLeave={() => {
            if (pressTimer.current !== null) {
              window.clearTimeout(pressTimer.current);
              pressTimer.current = null;
            }
          }}
          aria-label="主页，长按切换分馆"
          title="轻触回大堂，长按切换分馆"
        >
          <svg
            width="20"
            height="20"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.95"
            strokeLinecap="round"
            strokeLinejoin="round"
          >
            <path d="M3 10.5L12 3l9 7.5" />
            <path d="M5.5 9.5V20a1 1 0 0 0 1 1h11a1 1 0 0 0 1-1V9.5" />
          </svg>
          <span className="ml-hold-dot" aria-hidden="true" />
        </button>

        {/* MIDDLE PILL: Inline Search Input */}
        <div className={`ml-dock-search-pill ${searchFocused ? "focused" : ""}`}>
          <svg
            width="16"
            height="16"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            style={{ color: "var(--text-3)", flexShrink: 0 }}
          >
            <circle cx="11" cy="11" r="7" />
            <path d="M20 20l-3.5-3.5" />
          </svg>
          <input
            ref={searchInputRef}
            id="ml-dock-search"
            name="q"
            type="text"
            value={searchQuery}
            onFocus={() => setSearchFocused(true)}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="搜索专辑、作品、艺人…"
            aria-label="全馆检索"
            autoComplete="off"
          />
          {searchQuery && (
            <button
              type="button"
              className="ml-dock-search-clear"
              onClick={closeSearch}
              aria-label="清除搜索"
            >
              ✕
            </button>
          )}
        </div>

        {/* RIGHT ORB: Quick Navigator (Stage) / Cloud Sync Intake (Elsewhere) */}
        <button
          type="button"
          className={`ml-dock-orb ${showNavigatorOrb ? "is-navi-mode" : ""}`}
          onClick={() => {
            if (showNavigatorOrb) setNavSheetOpen(true);
            else setIntakeSheetOpen(true);
          }}
          aria-label={showNavigatorOrb ? "快速导航" : "收碟入库与云端同步"}
          title={showNavigatorOrb ? "快速导航" : "收碟入库 / 云端同步"}
        >
          {showNavigatorOrb ? (
            <svg
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.95"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <circle cx="12" cy="12" r="9" />
              <polygon
                points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76"
                fill="currentColor"
                stroke="none"
              />
            </svg>
          ) : (
            <svg
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.9"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path d="M6.5 16.5a4 4 0 0 1-.4-7.98 5.5 5.5 0 0 1 10.6-1.36 3.75 3.75 0 0 1 .8 7.42" />
              <path d="M12 11.5v8" />
              <path d="M8.8 16.3L12 19.5l3.2-3.2" />
            </svg>
          )}
        </button>
      </nav>

      {/* V5.4 Quick Navigator Sheet (Scrubber + #编号 + Decade/Era + A-Z/Composers + Max-12 Hits) */}
      <BottomSheet
        open={navSheetOpen}
        onClose={() => setNavSheetOpen(false)}
        ariaLabel="快速导航"
      >
          <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
            <div>
              <div style={{ fontSize: 15.5, fontWeight: 720, color: "var(--text)" }}>
                {view === "classical" ? "古典快速导航" : "快速导航"}
              </div>
              <div className="ml-mono" style={{ fontSize: 10.5, color: "var(--text-3)", marginTop: 1 }}>
                {view === "classical" ? "编号直达 · 时期与作曲家" : "直达编号 · 时间轴速滑 · A–Z 矩阵"}
              </div>
            </div>
            <button type="button" className="ml-md-btn is-quiet" onClick={() => setNavSheetOpen(false)}>
              ✕
            </button>
          </div>

          <div className="ml-navi-filter-wrap">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" style={{ color: "var(--text-3)", flexShrink: 0 }}>
              <circle cx="11" cy="11" r="7" />
              <path d="M20 20l-3.5-3.5" />
            </svg>
            <input
              id="ml-navi-filter"
              name="navi_filter"
              type="text"
              value={naviFilter}
              onChange={(e) => {
                setNaviFilter(e.target.value);
                setNaviActiveLetter(null);
              }}
              placeholder={view === "classical" ? "筛选作品、作曲家或 #编号…" : "筛选艺人/专辑，或输入 #编号 直达…"}
              aria-label="快速导览筛选"
              autoComplete="off"
            />
          </div>

          {naviTotal > 0 && (
            <div className="ml-navi-scrub-box">
              <button
                type="button"
                className="ml-navi-scrub-preview"
                onClick={() => {
                  if (view === "classical") onJumpClassicalIdx(safeScrub);
                  else onJumpPopIdx(safeScrub);
                  setNavSheetOpen(false);
                }}
              >
                <span className="ml-navi-scrub-title">
                  {activeScrubCl
                    ? `${activeScrubCl.title} · ${resolveDisplayName(activeScrubCl.composer_display_name, activeScrubCl.composer_canonical_name, "作曲家")}`
                    : activeScrubPop
                    ? `${activeScrubPop.title} · ${activeScrubPop.artist_display}`
                    : ""}
                </span>
                <span className="ml-navi-scrub-meta">
                  #{safeScrub + 1}
                  {activeScrubPop?.first_release_year ? ` · ${activeScrubPop.first_release_year}` : ""}
                </span>
              </button>
              <input
                id="ml-navi-scrub"
                name="navi_index"
                type="range"
                className="ml-navi-range"
                min={0}
                max={Math.max(0, naviTotal - 1)}
                value={safeScrub}
                onChange={(e) => setScrubIdx(Number(e.target.value))}
                onMouseUp={() => {
                  if (view === "classical") onJumpClassicalIdx(safeScrub);
                  else onJumpPopIdx(safeScrub);
                  setNavSheetOpen(false);
                }}
                onTouchEnd={() => {
                  if (view === "classical") onJumpClassicalIdx(safeScrub);
                  else onJumpPopIdx(safeScrub);
                  setNavSheetOpen(false);
                }}
                aria-label="馆藏位置速滑条"
              />
            </div>
          )}

          {view === "pop" ? (
            <>
              <div>
                <div className="ml-navi-sec-label">
                  <span>按年代跳转</span>
                  <span>年代分布</span>
                </div>
                <div className="ml-navi-chips">
                  {popDecadeCounts.map(([dec, cnt]) => (
                    <button
                      key={dec}
                      type="button"
                      className="ml-navi-chip"
                      onClick={() => {
                        const yr = parseInt(dec.slice(0, 4), 10);
                        const idx = popAlbums.findIndex(
                          (a) => a.first_release_year !== null && a.first_release_year >= yr && a.first_release_year <= yr + 9
                        );
                        if (idx >= 0) {
                          onJumpPopIdx(idx);
                          setNavSheetOpen(false);
                        }
                      }}
                    >
                      {dec}
                      <span className="ml-cnt">{cnt}</span>
                    </button>
                  ))}
                </div>
              </div>

              <div>
                <div className="ml-navi-sec-label">
                  <span>按艺人首字母</span>
                  <span>点亮字母即有馆藏</span>
                </div>
                <div className="ml-navi-az-matrix">
                  {"ABCDEFGHIJKLMNOPQRSTUVWXYZ#".split("").map((ch) => {
                    const list = popByLetter.get(ch);
                    const has = Boolean(list && list.length > 0);
                    return (
                      <button
                        key={ch}
                        type="button"
                        className={`ml-navi-az-key ${has ? "" : "empty"} ${naviActiveLetter === ch ? "active" : ""}`}
                        onClick={() => {
                          if (!has || !list) return;
                          if (list.length === 1) {
                            onJumpPopIdx(list[0].idx);
                            setNavSheetOpen(false);
                          } else {
                            setNaviFilter("");
                            setNaviActiveLetter(ch);
                          }
                        }}
                      >
                        {ch}
                      </button>
                    );
                  })}
                </div>
              </div>
            </>
          ) : (
            <>
              <div>
                <div className="ml-navi-sec-label">
                  <span>按时期跳转</span>
                  <span>作品分布</span>
                </div>
                <div className="ml-navi-chips">
                  {classicalEraCounts.map(([era, cnt]) => (
                    <button
                      key={era}
                      type="button"
                      className="ml-navi-chip"
                      onClick={() => {
                        const idx = classicalWorks.findIndex((w) => (w.era ?? "other") === era);
                        if (idx >= 0) {
                          onJumpClassicalIdx(idx);
                          setNavSheetOpen(false);
                        }
                      }}
                    >
                      {ERA_LABELS[era] ?? era}
                      <span className="ml-cnt">{cnt}</span>
                    </button>
                  ))}
                </div>
              </div>
              <div>
                <div className="ml-navi-sec-label">
                  <span>按作曲家直达</span>
                  <span>点选定位首部作品</span>
                </div>
                <div className="ml-navi-chips">
                  {classicalComposers.slice(0, 12).map((c) => (
                    <button
                      key={c.artist_id}
                      type="button"
                      className="ml-navi-chip"
                      onClick={() => {
                        const idx = classicalWorks.findIndex((w) => w.composer_artist_id === c.artist_id);
                        if (idx >= 0) {
                          onJumpClassicalIdx(idx);
                          setNavSheetOpen(false);
                        }
                      }}
                    >
                      {resolveDisplayName(c.display_name, c.canonical_name, "作曲家")}
                      <span className="ml-cnt">{c.work_count}</span>
                    </button>
                  ))}
                </div>
              </div>
            </>
          )}

          {naviHits.length > 0 && (
            <div className="ml-navi-hits-box">
              {naviHits.slice(0, MAX_NAVI_HITS).map((h) => (
                <button
                  key={`${h.idx}-${h.title}`}
                  type="button"
                  className="ml-navi-mini-item"
                  onClick={() => {
                    if (view === "classical") onJumpClassicalIdx(h.idx);
                    else onJumpPopIdx(h.idx);
                    setNavSheetOpen(false);
                  }}
                >
                  <span style={{ minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    <strong style={{ fontWeight: 640 }}>{h.title}</strong>
                    <span style={{ color: "var(--text-3)", fontSize: 11.5 }}> · {h.sub}</span>
                  </span>
                  <span className="ml-mono" style={{ fontSize: 11, color: "var(--text-3)", flexShrink: 0 }}>
                    {h.meta}
                  </span>
                </button>
              ))}
              {naviHits.length > MAX_NAVI_HITS && (
                <div style={{ padding: "6px 4px 2px", fontSize: 11, color: "var(--text-3)", textAlign: "center" }}>
                  已显示前 {MAX_NAVI_HITS} / {naviHits.length} 条，可输入更精确关键词
                </div>
              )}
            </div>
          )}

          <div className="ml-navi-footer">
            <button
              type="button"
              className="ml-md-btn is-quiet"
              onClick={() => {
                if (naviTotal <= 1) return;
                const cur = view === "classical" ? currentClassicalIdx : currentPopIdx;
                let next = cur;
                while (next === cur) next = Math.floor(Math.random() * naviTotal);
                if (view === "classical") onJumpClassicalIdx(next);
                else onJumpPopIdx(next);
                setNavSheetOpen(false);
              }}
            >
              {view === "classical" ? "随机抽一部" : "随机抽一张"}
            </button>
            <span className="ml-mono" style={{ fontSize: 13.5, fontWeight: 700, color: "var(--text)" }}>
              {safeScrub + 1} / {naviTotal}
            </span>
          </div>
      </BottomSheet>

      {/* Physical Intake Sheet (/api/v1/intake/*) */}
      <BottomSheet
        open={intakeSheetOpen}
        onClose={() => setIntakeSheetOpen(false)}
        ariaLabel="实体唱片入库"
      >
          <div style={{ display: "flex", alignItems: "flex-start", justifyContent: "space-between", gap: 10 }}>
            <div>
              <div style={{ fontSize: 16.5, fontWeight: 700 }}>收碟入库 / 云端同步</div>
              <div style={{ fontSize: 11, color: "var(--text-3)", marginTop: 2 }}>
                {mode === "synthetic"
                  ? "合成样本只读模式（连接本地服务后可正式入库）"
                  : intakeEnabled
                  ? intakeQueueConfigured
                    ? "已连接入库接口与云端待入库队列"
                    : "已开启 /api/v1/intake/*（未配置云端队列）"
                  : "当前服务为只读模式（需 --enable-intake 开启写入）"}
              </div>
            </div>
            <button type="button" className="ml-md-btn is-quiet" onClick={() => setIntakeSheetOpen(false)}>
              ✕
            </button>
          </div>

          <div className="ml-intake-tabs" role="tablist" aria-label="入库方式">
            <button
              type="button"
              role="tab"
              aria-selected={intakeTab === "cloud"}
              className={`ml-md-btn ml-intake-tab-btn ${intakeTab === "cloud" ? "is-active" : "is-quiet"}`}
              onClick={() => setIntakeTab("cloud")}
            >
              云端同步
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={intakeTab === "lookup"}
              className={`ml-md-btn ml-intake-tab-btn ${intakeTab === "lookup" ? "is-active" : "is-quiet"}`}
              onClick={() => setIntakeTab("lookup")}
            >
              条码检索
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={intakeTab === "ndjson"}
              className={`ml-md-btn ml-intake-tab-btn ${intakeTab === "ndjson" ? "is-active" : "is-quiet"}`}
              onClick={() => setIntakeTab("ndjson")}
            >
              JSON 导入
            </button>
          </div>

          {intakeTab === "cloud" ? (
            <div style={{ display: "flex", flexDirection: "column", gap: 9 }}>
              {!intakeQueueConfigured && (
                <div className="ml-cloud-config-note">
                  尚未配置云端队列。请在启动 <code>musiclib serve</code> 时设置{" "}
                  <code>MUSICLIB_INTAKE_QUEUE_URL</code> 与{" "}
                  <code>MUSICLIB_INTAKE_QUEUE_TOKEN</code>（或传 <code>--queue-url</code> /{" "}
                  <code>--queue-token</code>）。
                </div>
              )}
              {cloudPreview && (
                <div className={`ml-ndjson-preview-box ${cloudPreview.blocked + cloudPreview.failed > 0 ? "has-blocked" : ""}`}>
                  <div className="ml-ndjson-preview-counts">
                    <span>共 <strong>{cloudPreview.total}</strong> 条</span>
                    <span>将新增 <strong>{cloudPreview.will_add}</strong></span>
                    <span>重放 <strong>{cloudPreview.replayed}</strong></span>
                    <span>阻断 <strong>{cloudPreview.blocked + cloudPreview.failed}</strong></span>
                  </div>
                  {(cloudPreview.linked_existing_work ?? 0) > 0 && (
                    <div className="ml-ndjson-preview-note">
                      其中 {cloudPreview.linked_existing_work} 条将自动关联已有专辑
                    </div>
                  )}
                </div>
              )}
              {cloudPreview && cloudPreview.items.length > 0 && (
                <div className="ml-cloud-preview-list" role="list" aria-label="云端待入库唱片预览">
                  {cloudPreview.items.map((item) => {
                    const badge = resolveCloudPreviewBadge(item);
                    const metaBits = [
                      item.format,
                      item.release_year ? String(item.release_year) : "",
                      item.label,
                      item.catalog_no,
                    ]
                      .filter(Boolean)
                      .join(" · ");
                    return (
                      <div key={`${item.index}-${item.idempotency_key ?? item.title ?? ""}`} className="ml-cloud-preview-row" role="listitem">
                        <div className="ml-cloud-preview-main">
                          <div className="ml-cloud-preview-title">
                            {item.artist ? `${item.artist} — ` : ""}
                            {item.title || "（未命名唱片）"}
                          </div>
                          {metaBits && <div className="ml-cloud-preview-meta ml-mono">{metaBits}</div>}
                          {item.error?.message && (
                            <div className="ml-cloud-preview-err">{item.error.message}</div>
                          )}
                        </div>
                        <span className={`ml-cloud-status-tag ${badge.tone}`}>{badge.label}</span>
                      </div>
                    );
                  })}
                </div>
              )}
              <div style={{ display: "flex", gap: 8, paddingTop: 2 }}>
                <button
                  type="button"
                  className="ml-md-btn is-quiet"
                  style={{ flex: 1, height: 40 }}
                  disabled={intakeBusy || !canWriteIntake || !intakeQueueConfigured}
                  onClick={handleCloudPullPreview}
                >
                  拉取云端待入库
                </button>
                <button
                  type="button"
                  className="ml-md-btn is-active"
                  style={{ flex: 1.15, height: 40 }}
                  disabled={
                    intakeBusy ||
                    !canWriteIntake ||
                    !intakeQueueConfigured ||
                    (cloudPreview !== null && cloudPreview.will_add + cloudPreview.replayed === 0)
                  }
                  onClick={handleCloudPullCommit}
                >
                  确认同步入账
                </button>
              </div>
              <div style={{ fontSize: 11, color: "var(--text-3)", lineHeight: 1.45 }}>
                预检零写入、不出队；仅在确认同步且落账或幂等重放成功后才通知云端出队，阻断项会保留在队列中。
              </div>
            </div>
          ) : intakeTab === "lookup" ? (
            <div style={{ display: "flex", flexDirection: "column", gap: 9 }}>
              <div style={{ fontSize: 11, color: "var(--text-3)" }}>
                检索时请三选一：条码、艺人+标题，或厂牌+目录编号。
              </div>
              <input
                id="ml-intake-barcode"
                name="barcode"
                type="text"
                className="ml-input"
                value={barcode}
                onChange={(e) => {
                  setBarcode(e.target.value);
                  setMatchedCandidate(null);
                }}
                placeholder="条码 Barcode（单独检索）"
                aria-label="条码 Barcode"
              />
              <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
                <input
                  id="ml-intake-artist"
                  name="artist"
                  type="text"
                  className="ml-input"
                  value={artist}
                  onChange={(e) => {
                    setArtist(e.target.value);
                    setMatchedCandidate(null);
                  }}
                  placeholder="艺人 / 作曲家"
                  aria-label="艺人或作曲家"
                />
                <input
                  id="ml-intake-title"
                  name="title"
                  type="text"
                  className="ml-input"
                  value={title}
                  onChange={(e) => {
                    setTitle(e.target.value);
                    setMatchedCandidate(null);
                  }}
                  placeholder="专辑 / 作品标题"
                  aria-label="专辑或作品标题"
                />
              </div>
              <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
                <input
                  id="ml-intake-label"
                  name="label"
                  type="text"
                  className="ml-input"
                  value={label}
                  onChange={(e) => {
                    setLabel(e.target.value);
                    setMatchedCandidate(null);
                  }}
                  placeholder="厂牌 Label"
                  aria-label="厂牌 Label"
                />
                <input
                  id="ml-intake-catno"
                  name="catno"
                  type="text"
                  className="ml-input"
                  value={catno}
                  onChange={(e) => {
                    setCatno(e.target.value);
                    setMatchedCandidate(null);
                  }}
                  placeholder="目录编号 CatNo"
                  aria-label="目录编号 CatNo"
                />
              </div>
              <div style={{ display: "flex", gap: 8, paddingTop: 4 }}>
                <button
                  type="button"
                  className="ml-md-btn is-quiet"
                  style={{ flex: 1, height: 40 }}
                  disabled={intakeBusy}
                  onClick={handleIntakeLookupAndPreview}
                >
                  检索候选
                </button>
                <button
                  type="button"
                  className="ml-md-btn is-active"
                  style={{ flex: 1, height: 40 }}
                  disabled={intakeBusy || !canWriteIntake}
                  onClick={handleIntakeCommit}
                >
                  确认入库
                </button>
              </div>
            </div>
          ) : (
            <div style={{ display: "flex", flexDirection: "column", gap: 9 }}>
              <input
                ref={ndjsonFileInputRef}
                type="file"
                accept=".ndjson,.json,application/x-ndjson,application/json,text/plain"
                onChange={handleNdjsonFileChange}
                style={{ display: "none" }}
                aria-label="选择 NDJSON 或 JSON 文件"
              />
              <input
                ref={ndjsonFallbackInputRef}
                type="file"
                onChange={handleNdjsonFileChange}
                style={{ display: "none" }}
                aria-label="选择任意本地文件作为 NDJSON 导入"
              />
              <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                <button
                  type="button"
                  className="ml-md-btn is-quiet"
                  disabled={intakeBusy}
                  onClick={() => ndjsonFileInputRef.current?.click()}
                >
                  选择 .ndjson / .json 文件
                </button>
                <button
                  type="button"
                  className="ml-ndjson-fallback-link"
                  disabled={intakeBusy}
                  onClick={() => ndjsonFallbackInputRef.current?.click()}
                >
                  iPhone 如灰显文件，点此选任意文件
                </button>
              </div>
              {ndjsonStats.recordCount > 0 && (
                <div className="ml-ndjson-detect-bar ml-mono">
                  <span>
                    {ndjsonFileName ? `${ndjsonFileName} · ` : ""}检测到 {ndjsonStats.lineCount} 行 / {ndjsonStats.recordCount} 条记录
                  </span>
                </div>
              )}
              <textarea
                id="ml-intake-ndjson"
                name="intake_ndjson"
                rows={5}
                className="ml-input ml-mono"
                value={ndjsonText}
                onChange={(e) => {
                  setNdjsonText(e.target.value);
                  setNdjsonPreview(null);
                }}
                placeholder="粘贴 intake_item/v1 单条 JSON 或多行 NDJSON…"
                aria-label="导入 JSON 或 NDJSON"
              />
              {ndjsonPreview && (
                <div className={`ml-ndjson-preview-box ${ndjsonPreview.blocked > 0 ? "has-blocked" : ""}`}>
                  <div className="ml-ndjson-preview-counts">
                    <span>将新增 <strong>{ndjsonPreview.willAdd}</strong></span>
                    <span>重复重放 <strong>{ndjsonPreview.replayed}</strong></span>
                    <span>阻断 <strong>{ndjsonPreview.blocked}</strong></span>
                  </div>
                  {ndjsonPreview.linkedExistingWork > 0 && (
                    <div className="ml-ndjson-preview-note">
                      其中 {ndjsonPreview.linkedExistingWork} 条将自动关联已有专辑
                    </div>
                  )}
                  {ndjsonPreview.reasons.length > 0 && (
                    <div className="ml-ndjson-preview-note">
                      阻断提示：{ndjsonPreview.reasons.join("；")}
                    </div>
                  )}
                </div>
              )}
              <div style={{ display: "flex", gap: 8, paddingTop: 2 }}>
                <button
                  type="button"
                  className="ml-md-btn is-quiet"
                  style={{ flex: 1, height: 40 }}
                  disabled={intakeBusy || !canWriteIntake || !ndjsonText.trim()}
                  onClick={handleNdjsonPreview}
                >
                  先预览
                </button>
                <button
                  type="button"
                  className="ml-md-btn is-active"
                  style={{ flex: 1.4, height: 40 }}
                  disabled={intakeBusy || !canWriteIntake || !ndjsonText.trim()}
                  onClick={handleIntakeCommit}
                >
                  提交导入账本
                </button>
              </div>
            </div>
          )}

          {intakeFeedback && (
            <div
              style={{
                padding: "10px 12px",
                borderRadius: "var(--r-md)",
                background: "var(--glass-soft)",
                fontSize: 12,
                lineHeight: 1.55,
                color: "var(--text)",
              }}
            >
              {intakeFeedback}
            </div>
          )}
      </BottomSheet>
    </>
  );
}

function resolveCloudPreviewBadge(item: IntakePullPreviewItem): {
  label: string;
  tone: "is-add" | "is-replay" | "is-block";
} {
  if (item.replayed || item.status === "replayed" || item.preview?.replayed) {
    return { label: "重复重放", tone: "is-replay" };
  }
  if (item.status === "error" || item.error) {
    return { label: "阻断", tone: "is-block" };
  }
  if (item.preview?.conflict_kind === "existing_work_match") {
    return { label: "关联已有", tone: "is-add" };
  }
  if (item.status === "needs_decision" || item.preview?.status === "needs_decision") {
    return { label: "需确认", tone: "is-block" };
  }
  return { label: "将新增", tone: "is-add" };
}
