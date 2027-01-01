import { useEffect, useRef, useState } from "react";
import {
  Camera,
  Compass,
  Disc3,
  Home,
  Layers,
  Music2,
  Search,
  X,
} from "lucide-react";
import type {
  ApiPopAlbum,
  ClassicalWorkSummaryDTO,
  DataSourceMode,
  MobileViewId,
  NavEntryType,
  SearchHitDTO,
  SearchResponseDTO,
} from "../types";
import { mobileApi } from "../api";
import { formatCatalogueCode } from "../navigation";

interface BottomDockProps {
  mode: DataSourceMode;
  view: MobileViewId;
  showNavigatorOrb: boolean;
  intakeEnabled: boolean;
  popAlbums: ApiPopAlbum[];
  classicalWorks: ClassicalWorkSummaryDTO[];
  currentPopIdx: number;
  currentClassicalIdx: number;
  onSelectView: (view: MobileViewId) => void;
  onJumpPopIdx: (idx: number) => void;
  onJumpClassicalIdx: (idx: number) => void;
  onOpenDetail: (type: NavEntryType, id: string) => void;
  onToast: (msg: string) => void;
  onIntakeCommitted: () => void;
}

export function BottomOverlays({
  mode,
  view,
  showNavigatorOrb,
  intakeEnabled,
  popAlbums,
  classicalWorks,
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

  // Intake form state
  const [intakeTab, setIntakeTab] = useState<"lookup" | "ndjson">("lookup");
  const [barcode, setBarcode] = useState("");
  const [artist, setArtist] = useState("");
  const [title, setTitle] = useState("");
  const [catno, setCatno] = useState("");
  const [ndjsonText, setNdjsonText] = useState("");
  const [intakeBusy, setIntakeBusy] = useState(false);
  const [intakeFeedback, setIntakeFeedback] = useState<string | null>(null);

  const pressTimer = useRef<number | null>(null);
  const longPressed = useRef(false);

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
    }, 360);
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
        setHallPopoverOpen(true);
      } else {
        onSelectView("lobby");
      }
    }
  };

  const handleSelectHit = (hit: SearchHitDTO) => {
    setSearchFocused(false);
    setSearchQuery("");
    if (hit.nav.work_id) {
      onOpenDetail("classical-work", hit.nav.work_id);
      return;
    }
    if (hit.nav.album_id) {
      onOpenDetail("pop-album", hit.nav.album_id);
      return;
    }
    if (hit.nav.composer_id) {
      onOpenDetail("classical-composer", hit.nav.composer_id);
      return;
    }
    if (hit.nav.performer_key) {
      onOpenDetail("classical-performer", hit.nav.performer_key);
      return;
    }
    if (hit.nav.artist_id) {
      onOpenDetail("pop-artist", hit.nav.artist_id);
      return;
    }
    if (hit.group === "works") onOpenDetail("classical-work", hit.id);
    else if (hit.group === "albums") onOpenDetail("pop-album", hit.id);
  };

  const handleIntakeLookupAndPreview = async () => {
    if (!intakeEnabled) {
      setIntakeFeedback("当前服务器以只读模式运行，请使用 --enable-intake 启动后再提交入库。");
      return;
    }
    if (!barcode.trim() && !catno.trim() && !artist.trim() && !title.trim()) {
      setIntakeFeedback("请至少填写条码、编号或艺人/专辑名之一。");
      return;
    }
    setIntakeBusy(true);
    setIntakeFeedback(null);
    try {
      const res = await mobileApi.intakeSearch({ barcode, catno, artist, title });
      const list = res.candidates ?? res.results ?? [];
      if (list.length === 0) {
        setIntakeFeedback("外部目录未命中候选，可直接切换至 JSON/NDJSON 或补全艺人/标题预览入库。");
      } else {
        const top = list[0];
        setArtist(top.artist || artist);
        setTitle(top.title || title);
        setCatno(top.catalog_number || catno);
        setIntakeFeedback(`已匹配到 ${list.length} 条候选，首选：${top.artist}《${top.title}》(${top.label ?? ""})`);
      }
    } catch (err) {
      setIntakeFeedback(`检索失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setIntakeBusy(false);
    }
  };

  const handleIntakeCommit = async () => {
    if (!intakeEnabled) {
      setIntakeFeedback("当前服务器未开启 --enable-intake，无法写入真实账本。");
      return;
    }
    setIntakeBusy(true);
    setIntakeFeedback(null);
    try {
      const payload =
        intakeTab === "ndjson"
          ? ndjsonText.trim()
          : {
              idempotency_key: `mobile-v5-${Date.now()}`,
              artist: artist.trim(),
              title: title.trim(),
              barcode: barcode.trim() || undefined,
              catalog_number: catno.trim() || undefined,
              format: "CD",
            };
      if (!payload || (typeof payload === "string" && !payload)) {
        setIntakeFeedback("请先粘贴 intake_item/v1 JSON 或 NDJSON 内容。");
        setIntakeBusy(false);
        return;
      }
      const res = await mobileApi.intakeCommit(payload);
      const summary =
        res.committed !== undefined
          ? `批量入库完成：新增 ${res.committed}，重放 ${res.replayed_count ?? 0}，阻断 ${res.blocked ?? 0}`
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

  const searchGroups: Array<{ key: keyof Pick<SearchResponseDTO, "works" | "albums" | "people" | "catalogs">; label: string }> = [
    { key: "works", label: "古典作品" },
    { key: "albums", label: "流行专辑" },
    { key: "people", label: "作曲家 / 艺人 / 演奏" },
    { key: "catalogs", label: "厂牌 / 编号" },
  ];

  const totalHits = searchResult
    ? searchResult.works.length +
      searchResult.albums.length +
      searchResult.people.length +
      searchResult.catalogs.length
    : 0;

  return (
    <>
      {/* Hall Popover (Long-press Left Home Orb or tap on Lobby) */}
      {hallPopoverOpen && (
        <div
          className="fixed inset-0 z-45"
          onClick={() => setHallPopoverOpen(false)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="ml-glass-strong fixed left-4 bottom-[76px] w-48 rounded-[var(--r-lg)] p-2 space-y-1 z-50"
            style={{ marginBottom: "env(safe-area-inset-bottom, 0px)" }}
          >
            {[
              { id: "lobby" as const, label: "大堂 Lobby", icon: Home },
              { id: "pop" as const, label: "流行唱片馆", icon: Disc3 },
              { id: "classical" as const, label: "古典音乐馆", icon: Music2 },
            ].map(({ id, label, icon: Icon }) => (
              <button
                key={id}
                type="button"
                onClick={() => {
                  setHallPopoverOpen(false);
                  onSelectView(id);
                }}
                className="w-full flex items-center gap-2.5 px-3 py-2.5 rounded-[var(--r-md)] text-xs font-medium text-left"
                style={{
                  background: view === id ? "var(--accent-bg)" : "transparent",
                  color: view === id ? "var(--accent)" : "var(--text)",
                }}
              >
                <Icon size={15} />
                <span>{label}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      {/* Upward Smoked-Glass Search Results Sheet */}
      {searchFocused && searchQuery.trim().length > 0 && (
        <div className="ml-search-sheet space-y-3" role="region" aria-label="搜索结果">
          <div className="flex items-center justify-between text-xs opacity-65">
            <span>{searching ? "检索中…" : `共 ${totalHits} 条匹配`}</span>
            <button
              type="button"
              onClick={() => {
                setSearchQuery("");
                setSearchFocused(false);
              }}
              className="opacity-70 hover:opacity-100"
            >
              关闭
            </button>
          </div>

          {!searching && totalHits === 0 && (
            <div className="py-6 text-center text-xs opacity-60">
              未找到匹配结果（支持中文、英文与无重音拼写，如 Dvorak / Bohm）。
            </div>
          )}

          {searchResult &&
            searchGroups.map(({ key, label }) => {
              const list = searchResult[key];
              if (!list || list.length === 0) return null;
              const isExp = !!expandedGroups[key];
              const shown = isExp ? list : list.slice(0, 5);
              return (
                <div key={key} className="space-y-1.5">
                  <div className="text-[11px] font-medium opacity-55 px-1">
                    {label} ({list.length})
                  </div>
                  {shown.map((hit) => (
                    <button
                      key={`${hit.group}-${hit.id}`}
                      type="button"
                      onClick={() => handleSelectHit(hit)}
                      className="w-full rounded-[var(--r-md)] px-2.5 py-2 text-left hover:bg-[var(--glass)] flex items-center justify-between gap-2"
                    >
                      <div className="min-w-0">
                        <div className="text-sm font-medium truncate">{hit.title}</div>
                        {hit.subtitle && (
                          <div className="text-xs opacity-60 truncate">{hit.subtitle}</div>
                        )}
                      </div>
                      <span className="ml-mono text-[10px] opacity-45 shrink-0">
                        {hit.repertoire === "classical" ? "古典" : "流行"}
                      </span>
                    </button>
                  ))}
                  {!isExp && list.length > 5 && (
                    <button
                      type="button"
                      onClick={() =>
                        setExpandedGroups((prev) => ({ ...prev, [key]: true }))
                      }
                      className="w-full py-1.5 text-center text-xs font-medium"
                      style={{ color: "var(--accent)" }}
                    >
                      展开全部 {list.length} 条
                    </button>
                  )}
                </div>
              );
            })}
        </div>
      )}

      {/* 3-Part Liquid Glass Bottom Dock */}
      <nav aria-label="底部液态玻璃导航栏" className="ml-bottom-dock">
        <button
          type="button"
          className="ml-dock-orb"
          onPointerDown={handleHomePointerDown}
          onPointerUp={handleHomePointerUp}
          onPointerLeave={() => {
            if (pressTimer.current !== null) {
              window.clearTimeout(pressTimer.current);
              pressTimer.current = null;
            }
          }}
          aria-label="回大堂或长按切换分馆"
          title="轻触回大堂，长按切换分馆"
        >
          {view === "lobby" ? <Layers size={19} /> : <Home size={19} />}
        </button>

        <div className="ml-dock-search">
          <Search size={16} className="shrink-0 opacity-60" />
          <input
            type="search"
            value={searchQuery}
            onFocus={() => setSearchFocused(true)}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="搜索作品、专辑、艺人、编号…"
            aria-label="全馆检索"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery("")}
              aria-label="清空搜索"
              className="opacity-60"
            >
              <X size={15} />
            </button>
          )}
        </div>

        <button
          type="button"
          className="ml-dock-orb"
          onClick={() => {
            if (showNavigatorOrb) setNavSheetOpen(true);
            else setIntakeSheetOpen(true);
          }}
          aria-label={showNavigatorOrb ? "快速导览目录" : "实体唱片入库"}
          title={showNavigatorOrb ? "快速导览" : "入库"}
        >
          {showNavigatorOrb ? <Compass size={19} /> : <Camera size={19} />}
        </button>
      </nav>

      {/* Quick Navigator Sheet (for Albums / Works immersive stages) */}
      {navSheetOpen && (
        <div className="ml-sheet-backdrop" onClick={() => setNavSheetOpen(false)}>
          <div
            className="ml-sheet-panel space-y-3"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <div className="ml-serif text-base font-semibold">
                {view === "pop" ? `快速导览 · ${popAlbums.length} 张专辑` : `快速导览 · ${classicalWorks.length} 部作品`}
              </div>
              <button
                type="button"
                onClick={() => setNavSheetOpen(false)}
                className="p-1 opacity-65"
                aria-label="关闭导览"
              >
                <X size={18} />
              </button>
            </div>
            <div className="space-y-1.5 max-h-[55dvh] overflow-y-auto">
              {view === "pop"
                ? popAlbums.map((a, idx) => (
                    <button
                      key={a.id}
                      type="button"
                      onClick={() => {
                        onJumpPopIdx(idx);
                        setNavSheetOpen(false);
                      }}
                      className="w-full rounded-[var(--r-md)] px-3 py-2 text-left flex items-center justify-between gap-2"
                      style={{
                        background: idx === currentPopIdx ? "var(--accent-bg)" : "transparent",
                        color: idx === currentPopIdx ? "var(--accent)" : "var(--text)",
                      }}
                    >
                      <div className="min-w-0">
                        <div className="text-sm font-medium truncate">{a.title}</div>
                        <div className="text-xs opacity-60 truncate">{a.artist_display}</div>
                      </div>
                      <span className="ml-mono text-xs opacity-50 shrink-0">
                        {a.first_release_year ?? idx + 1}
                      </span>
                    </button>
                  ))
                : classicalWorks.map((w, idx) => (
                    <button
                      key={w.work_id}
                      type="button"
                      onClick={() => {
                        onJumpClassicalIdx(idx);
                        setNavSheetOpen(false);
                      }}
                      className="w-full rounded-[var(--r-md)] px-3 py-2 text-left flex items-center justify-between gap-2"
                      style={{
                        background: idx === currentClassicalIdx ? "var(--accent-bg)" : "transparent",
                        color: idx === currentClassicalIdx ? "var(--accent)" : "var(--text)",
                      }}
                    >
                      <div className="min-w-0">
                        <div className="text-sm font-medium truncate">{w.title}</div>
                        <div className="text-xs opacity-60 truncate">
                          {w.composer_display_name} · {formatCatalogueCode(w.catalogue_system, w.catalogue_number)}
                        </div>
                      </div>
                      <span className="ml-mono text-xs opacity-50 shrink-0">
                        {w.recording_count}版
                      </span>
                    </button>
                  ))}
            </div>
          </div>
        </div>
      )}

      {/* Physical Intake Sheet (wired to real /api/v1/intake/*; honest read-only notice) */}
      {intakeSheetOpen && (
        <div className="ml-sheet-backdrop" onClick={() => setIntakeSheetOpen(false)}>
          <div
            className="ml-sheet-panel space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <div>
                <div className="ml-serif text-base font-semibold">实体唱片入库</div>
                <div className="text-[11px] opacity-60">
                  {intakeEnabled
                    ? "已连接 /api/v1/intake/*，提交将直接写入收藏账本"
                    : "当前服务为只读模式（需 --enable-intake 开启写入）"}
                </div>
              </div>
              <button
                type="button"
                onClick={() => setIntakeSheetOpen(false)}
                className="p-1 opacity-65"
                aria-label="关闭入库面板"
              >
                <X size={18} />
              </button>
            </div>

            <div className="ml-glass rounded-[var(--r-md)] p-3 text-xs opacity-75 leading-relaxed">
              <strong>CrateScout 拍照识碟（M1 独立伴侣）</strong>：当前阶段请先在 CrateScout 中完成现场识碟与查价；若已导出{" "}
              <code>intake_item/v1</code> JSON/NDJSON，可直接切到下方「批量导入」写入本馆账本。
            </div>

            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => setIntakeTab("lookup")}
                className="flex-1 py-2 rounded-full text-xs font-medium"
                style={{
                  background: intakeTab === "lookup" ? "var(--accent-bg)" : "var(--glass)",
                  color: intakeTab === "lookup" ? "var(--accent)" : "var(--text-2)",
                }}
              >
                条码 / 手动检索
              </button>
              <button
                type="button"
                onClick={() => setIntakeTab("ndjson")}
                className="flex-1 py-2 rounded-full text-xs font-medium"
                style={{
                  background: intakeTab === "ndjson" ? "var(--accent-bg)" : "var(--glass)",
                  color: intakeTab === "ndjson" ? "var(--accent)" : "var(--text-2)",
                }}
              >
                JSON / NDJSON 导入
              </button>
            </div>

            {intakeTab === "lookup" ? (
              <div className="space-y-2.5">
                <input
                  type="text"
                  value={barcode}
                  onChange={(e) => setBarcode(e.target.value)}
                  placeholder="条码 Barcode（可选）"
                  className="ml-glass w-full rounded-[var(--r-md)] px-3 py-2.5 text-sm bg-transparent outline-none"
                />
                <div className="grid grid-cols-2 gap-2">
                  <input
                    type="text"
                    value={artist}
                    onChange={(e) => setArtist(e.target.value)}
                    placeholder="艺人 / 作曲家"
                    className="ml-glass w-full rounded-[var(--r-md)] px-3 py-2.5 text-sm bg-transparent outline-none"
                  />
                  <input
                    type="text"
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    placeholder="专辑 / 作品标题"
                    className="ml-glass w-full rounded-[var(--r-md)] px-3 py-2.5 text-sm bg-transparent outline-none"
                  />
                </div>
                <input
                  type="text"
                  value={catno}
                  onChange={(e) => setCatno(e.target.value)}
                  placeholder="厂牌目录编号 CatNo（可选）"
                  className="ml-glass w-full rounded-[var(--r-md)] px-3 py-2.5 text-sm bg-transparent outline-none"
                />
                <div className="flex gap-2 pt-1">
                  <button
                    type="button"
                    disabled={intakeBusy}
                    onClick={handleIntakeLookupAndPreview}
                    className="ml-glass flex-1 h-10 rounded-full text-xs font-medium disabled:opacity-50"
                  >
                    检索候选
                  </button>
                  <button
                    type="button"
                    disabled={intakeBusy || !intakeEnabled}
                    onClick={handleIntakeCommit}
                    className="flex-1 h-10 rounded-full text-xs font-semibold disabled:opacity-45"
                    style={{
                      background: "var(--accent-bg)",
                      color: "var(--accent)",
                      border: "1px solid var(--accent-line)",
                    }}
                  >
                    确认入库
                  </button>
                </div>
              </div>
            ) : (
              <div className="space-y-2.5">
                <textarea
                  rows={5}
                  value={ndjsonText}
                  onChange={(e) => setNdjsonText(e.target.value)}
                  placeholder='粘贴 intake_item/v1 单条 JSON 或多行 NDJSON…'
                  className="ml-glass w-full rounded-[var(--r-md)] p-3 text-xs ml-mono bg-transparent outline-none"
                />
                <button
                  type="button"
                  disabled={intakeBusy || !intakeEnabled}
                  onClick={handleIntakeCommit}
                  className="w-full h-10 rounded-full text-xs font-semibold disabled:opacity-45"
                  style={{
                    background: "var(--accent-bg)",
                    color: "var(--accent)",
                    border: "1px solid var(--accent-line)",
                  }}
                >
                  提交导入账本
                </button>
              </div>
            )}

            {intakeFeedback && (
              <div className="ml-glass rounded-[var(--r-md)] p-3 text-xs leading-relaxed">
                {intakeFeedback}
              </div>
            )}
          </div>
        </div>
      )}
    </>
  );
}
