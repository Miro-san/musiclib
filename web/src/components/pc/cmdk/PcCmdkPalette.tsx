import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Command } from "cmdk";
import type { DataSourceMode } from "../../../types/collection";
import { appendCoverThumbWidth } from "../../../lib/coverThumb.ts";
import { usePcShellContainer } from "../GalleryShell.tsx";
import { formatHoldingsSummary } from "../adapter/pcSyntheticData.ts";
import {
  hasActiveScopeFilters,
  MEDIA_OPTIONS,
} from "../record/recordWallModel.ts";
import type {
  GalleryHall,
  PcMediaFormat,
  PcRecordAlbum,
  PcScopeFilters,
} from "../types.ts";
import { parseCmdkScopeQuery } from "./cmdkScopeParser.ts";
import {
  buildUnifiedFtsSections,
  createPcCmdkSearchController,
  type PcCmdkSearchController,
  type PcCmdkSearchState,
  type PcSearchNavigationContext,
} from "./pcCmdkSearch.ts";
import {
  resolveCmdkSections,
  type CmdkSectionRegistry,
  type RecordCmdkContext,
} from "./sectionRegistry.ts";
import type { ClassicalCmdkContext } from "../../../classical/classicalCmdk.ts";

export type PcCmdkPaletteProps = {
  open: boolean;
  hall: GalleryHall;
  dataSource?: DataSourceMode;
  albums: PcRecordAlbum[];
  recentAlbumIds: string[];
  filters: PcScopeFilters;
  registry: CmdkSectionRegistry<RecordCmdkContext>;
  classical?: ClassicalCmdkContext;
  onClose: () => void;
  onOpenAlbum: (album: PcRecordAlbum) => void;
  onOpenCopy: (
    album: PcRecordAlbum,
    copyId: string,
    revealRipPath?: boolean
  ) => void;
  onOpenArtist: (
    artistName: string,
    artistId?: string,
    firstAlbum?: PcRecordAlbum
  ) => void;
  onApplyScopeFilters: (nextFilters: PcScopeFilters) => void;
  onToggleMedia: (media: PcMediaFormat) => void;
  onClearDecade: () => void;
  onClearFilters: () => void;
};

function CmdkThumb({
  coverUrl,
  placeholderTone,
  title,
}: {
  coverUrl?: string;
  placeholderTone?: string;
  title: string;
}) {
  if (coverUrl) {
    return (
      <div className="pc-cmdk-thumb">
        <img
          src={appendCoverThumbWidth(coverUrl, 300)}
          alt=""
          width={36}
          height={36}
          decoding="async"
        />
      </div>
    );
  }
  const abbr = title.slice(0, 2).toUpperCase();
  return (
    <div
      className={`pc-cmdk-thumb is-ph pc-tone-${placeholderTone ?? "slate"}`}
      aria-hidden="true"
    >
      {abbr}
    </div>
  );
}

/**
 * L4 `⌘K` Global Command Palette (`cmdk`).
 *
 * Guarantees:
 *   - `0ms` instant open/close (no enter/exit animation, no `backdrop-filter`).
 *   - Portaled strictly inside `.pc-gallery-shell` via `usePcShellContainer()`
 *     so all 3 themes & hall tokens cascade cleanly.
 *   - Uses `Command` directly (not `Command.Dialog`) to avoid Radix title warnings
 *     and `react-remove-scroll` body scrollbar jitter.
 *   - `vimBindings={false}` prevents `Ctrl+K` from colliding with ArrowUp.
 *   - Full IME composition safety: never closes/submits while composing.
 *   - Dynamic `36px` footer reflects the active item's primary action.
 */
export function PcCmdkPalette({
  open,
  hall,
  dataSource = "synthetic",
  albums,
  recentAlbumIds,
  filters,
  registry,
  classical,
  onClose,
  onOpenAlbum,
  onOpenCopy,
  onOpenArtist,
  onApplyScopeFilters,
  onToggleMedia,
  onClearDecade,
  onClearFilters,
}: PcCmdkPaletteProps) {
  const shellContainer = usePcShellContainer();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const listRef = useRef<HTMLDivElement | null>(null);
  const isComposingRef = useRef(false);
  const searchCtrlRef = useRef<PcCmdkSearchController | null>(null);
  const [query, setQuery] = useState("");
  const [activeValue, setActiveValue] = useState("");
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>(
    {}
  );
  const [searchState, setSearchState] = useState<PcCmdkSearchState>({
    status: "idle",
    query: "",
  });

  const isLiveSearch = dataSource === "live";

  // Reset transient query/expansion and focus input instantly on open.
  useEffect(() => {
    if (!open) {
      searchCtrlRef.current?.cancel();
      return;
    }
    setQuery("");
    setExpandedGroups({});
    setActiveValue("");
    setSearchState({ status: "idle", query: "" });
    const focusNow = () => inputRef.current?.focus();
    focusNow();
    const raf = window.requestAnimationFrame(focusNow);
    return () => window.cancelAnimationFrame(raf);
  }, [open]);

  // Manage debounced AbortController-backed `/api/v1/search` in live mode.
  useEffect(() => {
    if (!open || !isLiveSearch) {
      searchCtrlRef.current?.cancel();
      searchCtrlRef.current = null;
      return;
    }
    const ctrl = createPcCmdkSearchController({
      debounceMs: 180,
      limit: 8,
      onStateChange: setSearchState,
    });
    searchCtrlRef.current = ctrl;
    return () => {
      ctrl.cancel();
      if (searchCtrlRef.current === ctrl) {
        searchCtrlRef.current = null;
      }
    };
  }, [open, isLiveSearch]);

  const trimmedQuery = query.trim();

  useEffect(() => {
    if (!open || !isLiveSearch) return;
    searchCtrlRef.current?.schedule(trimmedQuery);
  }, [open, isLiveSearch, trimmedQuery]);
  const hasFilters = hasActiveScopeFilters(filters);

  const recentAlbums = useMemo(() => {
    const byId = new Map(albums.map((a) => [a.id, a]));
    const picked: PcRecordAlbum[] = [];
    for (const id of recentAlbumIds) {
      const a = byId.get(id);
      if (a && !picked.some((p) => p.id === a.id)) {
        picked.push(a);
      }
      if (picked.length >= 5) break;
    }
    return picked;
  }, [albums, recentAlbumIds]);

  const isClassical = hall === "classical";
  const parsedScope = useMemo(
    () =>
      !isClassical && trimmedQuery
        ? parseCmdkScopeQuery(trimmedQuery, albums)
        : null,
    [isClassical, trimmedQuery, albums]
  );

  const classicalQuickItems = useMemo(() => {
    if (!isClassical || !classical) return [];
    const targetWorks = isLiveSearch
      ? classical.searchIndex.works.slice(0, 3)
      : classical.searchIndex.works.filter(
          (w) => w.work_id === "w-bwv988" || w.work_id === "w-op125"
        );
    const works = targetWorks.map((w) => ({
      id: `quick-work-${w.work_id}`,
      title: w.nickname ? `${w.title}「${w.nickname}」` : w.title,
      subtitle: [
        w.composer_display_name,
        [w.catalogue_system, w.catalogue_number].filter(Boolean).join(" "),
      ]
        .filter(Boolean)
        .join(" · "),
      actionLabel: "打开作品 ↵",
      onSelect: () => classical.onOpenWork(w.work_id),
    }));
    if (!isLiveSearch) {
      const ml5060 = classical.searchIndex.releases.find(
        (r) => r.catalog_number === "ML 5060"
      );
      if (ml5060) {
        works.push({
          id: `quick-rel-${ml5060.release_id}`,
          title: `${ml5060.label ?? ""} ${ml5060.catalog_number}`.trim(),
          subtitle: ml5060.title,
          actionLabel: "定位发行 ↵",
          onSelect: () =>
            classical.onOpenWork(ml5060.work_id, {
              expandRecordingId: ml5060.recording_id,
              highlightReleaseId: ml5060.release_id,
            }),
        });
      }
    }
    return works;
  }, [isClassical, isLiveSearch, classical]);

  const isLiveSearchLoading =
    isLiveSearch &&
    trimmedQuery.length > 0 &&
    searchState.status === "loading" &&
    searchState.query === trimmedQuery;

  const sections = useMemo(() => {
    if (!trimmedQuery) return [];
    const ctx: RecordCmdkContext = {
      albums,
      activeScope: parsedScope,
      classical,
      onOpenAlbum,
      onOpenCopy,
      onOpenArtist,
    };

    if (
      isLiveSearch &&
      searchState.status === "ok" &&
      searchState.query === trimmedQuery &&
      classical
    ) {
      const navCtx: PcSearchNavigationContext = {
        albums,
        onOpenAlbum,
        onOpenCopy,
        onOpenArtist,
        onOpenClassicalWork: classical.onOpenWork,
        onOpenClassicalComposer: classical.onOpenComposer,
      };
      const ftsSections = buildUnifiedFtsSections(
        searchState.response,
        navCtx,
        expandedGroups
      );
      const localSuppIds = new Set([
        "record-rip-files",
        "record-notes",
        "classical-notes",
      ]);
      const localSupp = resolveCmdkSections(
        registry,
        hall,
        trimmedQuery,
        ctx,
        expandedGroups
      ).filter((s) => localSuppIds.has(s.id));
      return [...ftsSections, ...localSupp];
    }

    if (
      isLiveSearch &&
      searchState.status === "fallback" &&
      searchState.query === trimmedQuery
    ) {
      const primary = resolveCmdkSections(
        registry,
        hall,
        trimmedQuery,
        ctx,
        expandedGroups
      );
      const otherHall: GalleryHall = hall === "record" ? "classical" : "record";
      const secondary = resolveCmdkSections(
        registry,
        otherHall,
        trimmedQuery,
        ctx,
        expandedGroups
      );
      const seen = new Set(primary.map((s) => s.id));
      return [...primary, ...secondary.filter((s) => !seen.has(s.id))];
    }

    return resolveCmdkSections(registry, hall, trimmedQuery, ctx, expandedGroups);
  }, [
    isLiveSearch,
    searchState,
    registry,
    hall,
    trimmedQuery,
    albums,
    parsedScope,
    classical,
    expandedGroups,
    onOpenAlbum,
    onOpenCopy,
    onOpenArtist,
  ]);

  // Build ordered list of rendered item values -> footer action labels.
  const { orderedValues, actionLabelMap } = useMemo(() => {
    const values: string[] = [];
    const labels = new Map<string, string>();
    const add = (val: string, label: string) => {
      values.push(val);
      labels.set(val, label);
    };

    if (!trimmedQuery) {
      if (isClassical) {
        for (const item of classicalQuickItems) {
          add(`item-${item.id}`, item.actionLabel);
        }
      } else {
        if (hasFilters) {
          add("scope-clear-empty", "清除筛选 ↵");
        }
        for (const album of recentAlbums) {
          add(`recent-${album.id}`, "打开专辑 ↵");
        }
      }
    } else {
      if (parsedScope) {
        add("scope-apply", "应用筛选 ↵");
      }
      for (const section of sections) {
        for (const item of section.visibleItems) {
          add(`item-${item.id}`, item.actionLabel);
        }
        if (section.hasMore) {
          add(`expand-${section.id}`, "展开全部 ↵");
        }
      }
    }

    return { orderedValues: values, actionLabelMap: labels };
  }, [isClassical, classicalQuickItems, trimmedQuery, hasFilters, recentAlbums, parsedScope, sections]);

  // Keep active item valid and always pre-select item 0 on open / query change.
  useEffect(() => {
    if (!open) return;
    if (orderedValues.length === 0) {
      if (activeValue !== "") setActiveValue("");
      return;
    }
    if (!orderedValues.includes(activeValue)) {
      setActiveValue(orderedValues[0]);
    }
  }, [open, orderedValues, activeValue]);

  // cmdk v1.1.1 overwrites `id` with its generated Radix ID and spreads
  // `"aria-activedescendant": p` after user props; mirror the live DOM ID
  // of `[aria-selected="true"]` onto the combobox so ARIA always stays valid.
  useLayoutEffect(() => {
    const input = inputRef.current;
    const list = listRef.current;
    if (!open || !input || !list) return;
    const selectedEl = list.querySelector<HTMLElement>(
      '[role="option"][aria-selected="true"]'
    );
    if (selectedEl?.id) {
      input.setAttribute("aria-activedescendant", selectedEl.id);
    } else {
      input.removeAttribute("aria-activedescendant");
    }
  }, [open, activeValue, orderedValues]);

  if (!open || !shellContainer) {
    return null;
  }

  const activeActionLabel = actionLabelMap.get(activeValue) ?? "";

  const keepInputFocus = () => {
    window.requestAnimationFrame(() => inputRef.current?.focus());
  };

  return createPortal(
    <div
      className="pc-cmdk-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) {
          onClose();
        }
      }}
    >
      <div
        className="pc-cmdk-dialog"
        role="dialog"
        aria-modal="true"
        aria-label="搜索"
      >
        <Command
          label="搜索"
          shouldFilter={false}
          loop
          vimBindings={false}
          value={activeValue}
          onValueChange={setActiveValue}
          className="pc-cmdk-root"
        >
          <div className="pc-cmdk-input-bar">
            <Command.Input
              ref={inputRef}
              className="pc-cmdk-input"
              placeholder={
                isClassical
                  ? "搜索作品、作曲家、演奏者、目录号（BWV 988 / 贝九 / ML 5060）…"
                  : "搜索专辑、艺人、目录号…"
              }
              value={query}
              onValueChange={(next) => {
                setQuery(next);
                setExpandedGroups({});
              }}
              onCompositionStart={() => {
                isComposingRef.current = true;
              }}
              onCompositionEnd={() => {
                isComposingRef.current = false;
              }}
              onKeyDown={(e) => {
                const composing =
                  e.nativeEvent.isComposing ||
                  isComposingRef.current ||
                  e.keyCode === 229;
                if (composing) {
                  if (e.key === "Escape" || e.key === "Enter") {
                    e.preventDefault();
                    e.stopPropagation();
                  }
                  return;
                }
                if (e.key === "Escape") {
                  e.preventDefault();
                  onClose();
                }
              }}
            />
          </div>

          {!isClassical && (
          <div
            className="pc-cmdk-scope-bar"
            role="group"
            aria-label="当前范围筛选"
          >
            <div className="pc-cmdk-scope-pills">
              {MEDIA_OPTIONS.map((media) => {
                const active = filters.media.includes(media);
                return (
                  <button
                    key={media}
                    type="button"
                    tabIndex={-1}
                    className={`pc-cmdk-scope-pill${active ? " is-active" : ""}`}
                    aria-pressed={active}
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => {
                      onToggleMedia(media);
                      keepInputFocus();
                    }}
                  >
                    {media}
                  </button>
                );
              })}
              {filters.decade && (
                <button
                  type="button"
                  tabIndex={-1}
                  className="pc-cmdk-scope-pill is-active"
                  aria-label={`移除年代筛选 ${filters.decade}`}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    onClearDecade();
                    keepInputFocus();
                  }}
                >
                  {filters.decade} ×
                </button>
              )}
            </div>
            {hasFilters && (
              <button
                type="button"
                tabIndex={-1}
                className="pc-cmdk-scope-clear"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  onClearFilters();
                  keepInputFocus();
                }}
              >
                清除筛选
              </button>
            )}
          </div>
          )}

          <Command.List ref={listRef} className="pc-cmdk-results" label="搜索结果">
            {!trimmedQuery ? (
              isClassical ? (
                classicalQuickItems.length === 0 ? (
                  <div className="pc-cmdk-empty">
                    输入作品名、作曲家、演奏者、目录号或手记关键词
                  </div>
                ) : (
                  <Command.Group
                    heading={
                      <div className="pc-cmdk-group-head">
                        <span>古典馆快速直达</span>
                        <span>{classicalQuickItems.length} 条</span>
                      </div>
                    }
                  >
                    {classicalQuickItems.map((item) => (
                      <Command.Item
                        key={item.id}
                        value={`item-${item.id}`}
                        className="pc-cmdk-item"
                        onSelect={item.onSelect}
                      >
                        <div className="pc-cmdk-item-left">
                          <div className="pc-cmdk-item-text">
                            <span className="pc-cmdk-item-title">
                              {item.title}
                            </span>
                            <span className="pc-cmdk-item-sub">
                              {item.subtitle}
                            </span>
                          </div>
                        </div>
                      </Command.Item>
                    ))}
                  </Command.Group>
                )
              ) : (
              <>
                {hasFilters && (
                  <Command.Group heading="范围">
                    <Command.Item
                      value="scope-clear-empty"
                      className="pc-cmdk-item"
                      onSelect={() => {
                        onClearFilters();
                        onClose();
                      }}
                    >
                      <div className="pc-cmdk-item-left">
                        <span className="pc-cmdk-item-title">
                          清除当前范围筛选
                        </span>
                      </div>
                    </Command.Item>
                  </Command.Group>
                )}

                {recentAlbums.length === 0 ? (
                  <div className="pc-cmdk-empty">
                    {albums.length ? "暂无浏览记录" : "暂无收藏记录"}
                  </div>
                ) : (
                  <Command.Group
                    heading={
                      <div className="pc-cmdk-group-head">
                        <span>最近看过</span>
                        <span>{recentAlbums.length} 条</span>
                      </div>
                    }
                  >
                    {recentAlbums.map((album) => {
                      const cardHoldings = formatHoldingsSummary(album.copies).card;
                      return (
                        <Command.Item
                          key={album.id}
                          value={`recent-${album.id}`}
                          className="pc-cmdk-item"
                          onSelect={() => onOpenAlbum(album)}
                        >
                          <div className="pc-cmdk-item-left">
                            <CmdkThumb
                              coverUrl={album.coverUrl}
                              placeholderTone={album.placeholderTone}
                              title={album.title}
                            />
                            <div className="pc-cmdk-item-text">
                              <span className="pc-cmdk-item-title">
                                {album.title}
                              </span>
                              <span className="pc-cmdk-item-sub">
                                {[
                                  album.artist,
                                  album.year ?? "年份未详",
                                  cardHoldings,
                                ]
                                  .filter(Boolean)
                                  .join(" · ")}
                              </span>
                            </div>
                          </div>
                        </Command.Item>
                      );
                    })}
                  </Command.Group>
                )}
              </>
              )
            ) : (
              <>
                {parsedScope && (
                  <Command.Group>
                    <Command.Item
                      value="scope-apply"
                      className="pc-cmdk-item"
                      onSelect={() =>
                        onApplyScopeFilters({
                          media: parsedScope.media,
                          decade: parsedScope.decade,
                        })
                      }
                    >
                      <div className="pc-cmdk-item-left">
                        <span className="pc-cmdk-item-sub">用</span>
                        {parsedScope.decade && (
                          <span className="pc-cmdk-chip">
                            {parsedScope.decade}
                          </span>
                        )}
                        {parsedScope.media.map((m) => (
                          <span key={m} className="pc-cmdk-chip">
                            {m}
                          </span>
                        ))}
                        <span className="pc-cmdk-item-title">圈住唱片墙</span>
                      </div>
                      <div className="pc-cmdk-item-right">
                        {parsedScope.hitCount} 张
                      </div>
                    </Command.Item>
                  </Command.Group>
                )}

                {sections.map((section) => (
                  <Command.Group
                    key={section.id}
                    heading={
                      <div className="pc-cmdk-group-head">
                        <span>{section.title}</span>
                        <span>
                          {section.id === "record-catalog-exact" ||
                          section.id === "record-rip-files"
                            ? `${section.totalCount} 条`
                            : `共 ${section.totalCount} 条`}
                        </span>
                      </div>
                    }
                  >
                    {section.visibleItems.map((item) => (
                      <Command.Item
                        key={item.id}
                        value={`item-${item.id}`}
                        className="pc-cmdk-item"
                        onSelect={item.onSelect}
                      >
                        <div className="pc-cmdk-item-left">
                          {section.id !== "record-notes" &&
                            !section.id.startsWith("classical-") && (
                              <CmdkThumb
                                coverUrl={item.coverUrl}
                                placeholderTone={item.placeholderTone}
                                title={item.title}
                              />
                            )}
                          <div className="pc-cmdk-item-text">
                            <span className="pc-cmdk-item-title">
                              {item.title}
                            </span>
                            {item.subtitle && (
                              <span
                                className={`pc-cmdk-item-sub${item.monoSubtitle ? " is-mono" : ""}`}
                              >
                                {item.subtitle}
                              </span>
                            )}
                          </div>
                        </div>
                        {item.rightMeta && (
                          <div className="pc-cmdk-item-right">
                            {item.rightMeta}
                          </div>
                        )}
                      </Command.Item>
                    ))}
                    {section.hasMore && (
                      <Command.Item
                        value={`expand-${section.id}`}
                        className="pc-cmdk-expand-btn"
                        onSelect={() => {
                          setExpandedGroups((prev) => ({
                            ...prev,
                            [section.id]: true,
                          }));
                          keepInputFocus();
                        }}
                      >
                        查看全部 {section.totalCount} 条 →
                      </Command.Item>
                    )}
                  </Command.Group>
                ))}

                {isLiveSearchLoading && (
                  <div className="pc-cmdk-empty" aria-live="polite">
                    全库检索中…
                  </div>
                )}

                {!isLiveSearchLoading && orderedValues.length === 0 && (
                  <div className="pc-cmdk-empty">
                    {isClassical
                      ? `未找到与「${trimmedQuery}」匹配的古典作品、作曲家、演奏者、目录号或手记`
                      : `未找到与「${trimmedQuery}」匹配的专辑、艺人、目录号或手记`}
                  </div>
                )}
              </>
            )}
          </Command.List>

          <footer className="pc-cmdk-footer">
            <span>↑↓ 选择 · Esc 关闭</span>
            <span className="pc-cmdk-footer-action">{activeActionLabel}</span>
          </footer>
        </Command>
      </div>
    </div>,
    shellContainer
  );
}
