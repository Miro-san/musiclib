import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ChevronLeft } from "lucide-react";
import {
  buildTodayFeed,
  buildTodayFeedFromApi,
  DEFAULT_AMBIENT_RGB,
  evaluateArtistCertification,
  extractCoverGlowColor,
  getArtistInitial,
  getCachedCoverGlow,
  getPopStageAlbums,
  groupPopAlbumsByArtistInitial,
  groupPopAlbumsByDecade,
  loadPopGalleryBundle,
  shouldTriggerArtistCelebration,
  type PopAlbum,
  type PopArtistCertification,
  type PopDimension,
  type PopFormatCategory,
  type PopHall,
  type PopTodayEntry,
  type RgbTuple,
} from "../../lib/popGalleryAdapter";
import { popGalleryApi } from "../../api/popGalleryApi";
import {
  isReducedMotionPreferred,
  triggerCelebration,
  triggerDetent,
} from "../../lib/popHaptics";
import {
  loadPopPersistence,
  makeArtistAlbumKey,
  saveCelebratedArtist,
  saveLastViewed,
  saveSyntheticCompleted,
  saveWishlist,
} from "../../lib/popStorage";
import type {
  ApiPopTodayResponse,
  DatasetMode,
  DataSourceMode,
  Track,
} from "../../types/collection";
import { PopAlbumCard } from "./PopAlbumCard";
import { PopArtistHallSheet } from "./PopArtistHallSheet";
import { PopArtistScrubber } from "./PopArtistScrubber";
import { PopCelebrationCanvas } from "./PopCelebrationCanvas";
import { PopDecadeScrubber } from "./PopDecadeScrubber";
import { PopLyricSheet } from "./PopLyricSheet";
import { PopQuickSearch } from "./PopQuickSearch";
import { PopReleaseSheet } from "./PopReleaseSheet";
import { PopWheelPane, type PopWheelItem } from "./PopWheelPane";
import { PopZoomLayer } from "./PopZoomLayer";
import "./popGallery.css";

const HALL_ITEMS: PopWheelItem[] = [
  { id: "pop", label: "流行馆", meta: "POP GALLERY" },
  { id: "classical", label: "古典馆", meta: "CLASSICAL" },
];

const DIMENSION_ITEMS: PopWheelItem[] = [
  { id: "today", label: "今日策展", meta: "TODAY" },
  { id: "artist", label: "艺术家", meta: "ARTIST" },
  { id: "decades", label: "年代", meta: "DECADES" },
  { id: "recent", label: "最近入库", meta: "RECENT" },
];

const SYSTEM_LEFT_EDGE_GUARD_PX = 24;
const SPINE_PEEK_MS = 500;

function ambientGradient([r, g, b]: RgbTuple): string {
  return `radial-gradient(62% 48% at 50% 34%, rgba(${r}, ${g}, ${b}, 0.34) 0%, rgba(${r}, ${g}, ${b}, 0.08) 46%, rgba(8, 9, 12, 0) 76%)`;
}

/**
 * 移动端流行馆 V3.0 · PR 2 全屏单卡舞台（/pop）：
 * - 三层空间滑轨：Depth 0 馆别滚轮 | Depth 1 维度滚轮 | Depth 2 全屏单卡舞台
 * - 左滑（或点介质胶囊）原位 Zoom 展开个人收藏层；右滑（避开左缘 24px 系统手势区）或点脊柱微露进入维度滚轮
 * - Decades 年代快跳标尺 / Artist 两段式 A–Z 子滚轮 / 顶部隐身快搜胶囊
 * - 封面 ±6° 陀螺仪视差 + 静态漫反射扫光（离开 Depth 2 或打开弹层立即暂停）
 */
export function PopGalleryStage({
  mode,
  dataSource,
}: {
  mode: DatasetMode;
  dataSource: DataSourceMode;
}) {
  const navigate = useNavigate();

  const [albums, setAlbums] = useState<PopAlbum[]>([]);
  const [liveToday, setLiveToday] = useState<ApiPopTodayResponse | null>(null);
  const [liveArtists, setLiveArtists] = useState<Record<
    string,
    PopArtistCertification
  > | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

  // 空间滑轨与维度状态
  const [depth, setDepth] = useState<0 | 1 | 2>(2);
  const [hall, setHall] = useState<PopHall>("pop");
  const [dimension, setDimension] = useState<PopDimension>("today");
  const [soundEnabled, setSoundEnabled] = useState(false);
  const [spinePeeking, setSpinePeeking] = useState(false);

  // 隐身快搜状态
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");

  // 本地持久化状态（lastViewed / 想收 / 合成补齐 / 防重复庆祝）
  const [persistence, setPersistence] = useState(() => loadPopPersistence());
  const [clearedDustIds, setClearedDustIds] = useState<Record<string, boolean>>({});
  const [artistHallArtist, setArtistHallArtist] = useState<string | null>(null);
  const [celebrationKey, setCelebrationKey] = useState(0);
  const [heroSweepingArtist, setHeroSweepingArtist] = useState<string | null>(null);

  // 双层氛围光交叉过渡
  const [glowSlots, setGlowSlots] = useState<{
    active: 0 | 1;
    colors: [RgbTuple, RgbTuple];
  }>({
    active: 0,
    colors: [DEFAULT_AMBIENT_RGB, DEFAULT_AMBIENT_RGB],
  });

  // 展开层状态
  const [zoomState, setZoomState] = useState<{
    album: PopAlbum | null;
    initialFormat: PopFormatCategory | null;
    sourceRect: DOMRect | null;
  }>({ album: null, initialFormat: null, sourceRect: null });
  const [releaseAlbum, setReleaseAlbum] = useState<PopAlbum | null>(null);
  const [lyricSheet, setLyricSheet] = useState<{
    album: PopAlbum;
    track: Track;
  } | null>(null);

  const rootRef = useRef<HTMLDivElement | null>(null);
  const railRef = useRef<HTMLDivElement | null>(null);
  const stageRef = useRef<HTMLElement | null>(null);
  const swipeTargetsRef = useRef<Map<string, HTMLDivElement>>(new Map());
  const coverElsRef = useRef<Map<string, HTMLElement>>(new Map());
  const activeAlbumIdRef = useRef<string | null>(null);
  const recordedViewsRef = useRef<Set<string>>(new Set());
  const dwellTimerRef = useRef<number | null>(null);
  const suppressNextClickRef = useRef(false);
  const suppressTimerRef = useRef<number | null>(null);
  const spineTimerRef = useRef<number | null>(null);
  const heroSweepTimerRef = useRef<number | null>(null);

  const gestureRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    intent: "none" | "zoom" | "rail";
    lastX: number;
    lastTime: number;
    velocityX: number;
    targetEl: HTMLDivElement | null;
    album: PopAlbum | null;
  } | null>(null);

  const isSearching = searchQuery.trim().length > 0;

  const artistCerts = useMemo(() => {
    const map: Record<string, PopArtistCertification> = liveArtists
      ? { ...liveArtists }
      : {};
    const seen = new Set<string>();
    for (const alb of albums) {
      if (!alb.artist || seen.has(alb.artist)) continue;
      seen.add(alb.artist);
      if (!map[alb.artist]) {
        map[alb.artist] = evaluateArtistCertification(alb.artist, albums, {
          dataSource,
          syntheticCompleted: persistence.syntheticCompleted,
        });
      }
    }
    return map;
  }, [albums, dataSource, liveArtists, persistence.syntheticCompleted]);

  const stageEntries: PopTodayEntry[] = useMemo(() => {
    if (dimension === "today" && !isSearching) {
      if (liveToday) {
        return buildTodayFeedFromApi(liveToday, albums, clearedDustIds);
      }
      return buildTodayFeed(albums, {
        dataSource,
        lastViewedMap: persistence.lastViewed,
        artistCerts,
        clearedDustIds,
      });
    }
    return getPopStageAlbums(albums, dimension, searchQuery).map((album) => ({
      album,
    }));
  }, [
    albums,
    dimension,
    isSearching,
    dataSource,
    liveToday,
    persistence.lastViewed,
    artistCerts,
    clearedDustIds,
    searchQuery,
  ]);

  const stageAlbums = useMemo(
    () => stageEntries.map((entry) => entry.album),
    [stageEntries]
  );

  const decadeGroups = useMemo(
    () => (dimension === "decades" ? groupPopAlbumsByDecade(stageAlbums) : []),
    [dimension, stageAlbums]
  );

  const artistGroups = useMemo(
    () =>
      dimension === "artist" ? groupPopAlbumsByArtistInitial(stageAlbums) : [],
    [dimension, stageAlbums]
  );

  const currentAlbum = stageAlbums[activeIndex] ?? stageAlbums[0] ?? null;
  const activeDecade = currentAlbum?.decade;
  const activeLetter = currentAlbum
    ? getArtistInitial(currentAlbum.artist)
    : undefined;

  // 清理定时器
  useEffect(() => {
    return () => {
      if (suppressTimerRef.current !== null) {
        window.clearTimeout(suppressTimerRef.current);
        suppressTimerRef.current = null;
      }
      if (spineTimerRef.current !== null) {
        window.clearTimeout(spineTimerRef.current);
        spineTimerRef.current = null;
      }
      if (heroSweepTimerRef.current !== null) {
        window.clearTimeout(heroSweepTimerRef.current);
        heroSweepTimerRef.current = null;
      }
      if (dwellTimerRef.current !== null) {
        window.clearTimeout(dwellTimerRef.current);
        dwellTimerRef.current = null;
      }
    };
  }, []);

  // 同步移动浏览器状态栏颜色，卸载时恢复
  useEffect(() => {
    const meta = document.querySelector('meta[name="theme-color"]');
    const prev = meta?.getAttribute("content") ?? null;
    meta?.setAttribute("content", "#08090C");
    return () => {
      if (meta && prev !== null) {
        meta.setAttribute("content", prev);
      }
    };
  }, []);

  // 进入 Depth 2 瞬间触发左侧边缘脊柱微露（0.5s 后收回，零文字说明）
  const triggerSpinePeek = useCallback(() => {
    if (isReducedMotionPreferred()) return;
    setSpinePeeking(true);
    if (spineTimerRef.current !== null) {
      window.clearTimeout(spineTimerRef.current);
    }
    spineTimerRef.current = window.setTimeout(() => {
      setSpinePeeking(false);
      spineTimerRef.current = null;
    }, SPINE_PEEK_MS);
  }, []);

  useEffect(() => {
    if (!loading && albums.length > 0 && depth === 2) {
      const id = window.setTimeout(triggerSpinePeek, 220);
      return () => window.clearTimeout(id);
    }
  }, [loading, albums.length, depth, triggerSpinePeek]);

  const fetchAlbums = useCallback(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError("");
    loadPopGalleryBundle(mode, dataSource)
      .then((bundle) => {
        if (cancelled) return;
        setAlbums(bundle.albums);
        setLiveToday(bundle.today);
        setLiveArtists(bundle.artists);
        setActiveIndex(0);
        setLoading(false);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setLoadError(err instanceof Error ? err.message : "读取流行馆失败");
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [mode, dataSource]);

  useEffect(() => {
    return fetchAlbums();
  }, [fetchAlbums]);

  // 维度或搜索词变化时回到顶部首张
  useEffect(() => {
    setActiveIndex(0);
    if (stageRef.current) {
      stageRef.current.scrollTo({ top: 0, behavior: "auto" });
    }
  }, [dimension, searchQuery]);

  const applyGlow = useCallback((rgb: RgbTuple) => {
    setGlowSlots((prev) => {
      const current = prev.colors[prev.active];
      if (
        current[0] === rgb[0] &&
        current[1] === rgb[1] &&
        current[2] === rgb[2]
      ) {
        return prev;
      }
      const nextSlot: 0 | 1 = prev.active === 0 ? 1 : 0;
      const colors: [RgbTuple, RgbTuple] =
        nextSlot === 0 ? [rgb, prev.colors[1]] : [prev.colors[0], rgb];
      return { active: nextSlot, colors };
    });
  }, []);

  // 提取当前与相邻封面主色：后端已返回 dominant_rgb 时直接透传，跳过 Canvas 像素采样。
  useEffect(() => {
    if (stageAlbums.length === 0) return;
    const current = stageAlbums[activeIndex] ?? stageAlbums[0];
    if (!current) return;

    activeAlbumIdRef.current = current.id;
    let cancelled = false;

    if (current.dominantRgb) {
      applyGlow(current.dominantRgb);
    } else if (current.coverUrl) {
      const cached = getCachedCoverGlow(current.coverUrl);
      if (cached) {
        applyGlow(cached);
      } else {
        extractCoverGlowColor(current.coverUrl).then((rgb) => {
          if (!cancelled && activeAlbumIdRef.current === current.id) {
            applyGlow(rgb);
          }
        });
      }
    } else {
      applyGlow(DEFAULT_AMBIENT_RGB);
    }

    const neighbors = [stageAlbums[activeIndex - 1], stageAlbums[activeIndex + 1]];
    for (const neighbor of neighbors) {
      if (
        neighbor &&
        !neighbor.dominantRgb &&
        neighbor.coverUrl &&
        !getCachedCoverGlow(neighbor.coverUrl)
      ) {
        void extractCoverGlowColor(neighbor.coverUrl);
      }
    }

    return () => {
      cancelled = true;
    };
  }, [stageAlbums, activeIndex, applyGlow]);

  // 切盘驻留 1.2s 后记录浏览（单会话内按 work 去重防刷屏）。
  useEffect(() => {
    if (dwellTimerRef.current !== null) {
      window.clearTimeout(dwellTimerRef.current);
      dwellTimerRef.current = null;
    }
    if (
      loading ||
      depth !== 2 ||
      zoomState.album ||
      releaseAlbum ||
      artistHallArtist ||
      lyricSheet
    ) {
      return;
    }
    const current = stageAlbums[activeIndex];
    if (!current) return;
    const workId = current.workId || current.id;
    if (recordedViewsRef.current.has(workId)) return;

    dwellTimerRef.current = window.setTimeout(() => {
      dwellTimerRef.current = null;
      if (recordedViewsRef.current.has(workId)) return;
      recordedViewsRef.current.add(workId);
      void popGalleryApi.recordPopView(workId).catch(() => {
        // view logging must never interrupt browsing
      });
    }, 1200);

    return () => {
      if (dwellTimerRef.current !== null) {
        window.clearTimeout(dwellTimerRef.current);
        dwellTimerRef.current = null;
      }
    };
  }, [
    loading,
    depth,
    activeIndex,
    stageAlbums,
    zoomState.album,
    releaseAlbum,
    artistHallArtist,
    lyricSheet,
  ]);

  // 监听垂直 scroll-snap 切换当前唱片
  useEffect(() => {
    const root = stageRef.current;
    if (!root || stageAlbums.length === 0) return;

    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting && entry.intersectionRatio >= 0.6) {
            const idxStr = (entry.target as HTMLElement).dataset.slideIndex;
            const idx = idxStr ? Number(idxStr) : NaN;
            if (Number.isInteger(idx)) {
              setActiveIndex(idx);
            }
          }
        }
      },
      { root, threshold: [0.6] }
    );

    const slides = root.querySelectorAll(".pop-album-slide");
    slides.forEach((slide) => observer.observe(slide));

    return () => observer.disconnect();
  }, [stageAlbums]);

  const registerSwipeTarget = useCallback(
    (albumId: string, el: HTMLDivElement | null) => {
      if (el) swipeTargetsRef.current.set(albumId, el);
      else swipeTargetsRef.current.delete(albumId);
    },
    []
  );

  const registerCoverEl = useCallback(
    (albumId: string, el: HTMLElement | null) => {
      if (el) coverElsRef.current.set(albumId, el);
      else coverElsRef.current.delete(albumId);
    },
    []
  );

  const handleOpenZoom = useCallback(
    (
      album: PopAlbum,
      initialFormat: PopFormatCategory | null,
      sourceRect: DOMRect | null
    ) => {
      setZoomState({ album, initialFormat, sourceRect });
    },
    []
  );

  const handleCloseZoom = useCallback(() => {
    setZoomState({ album: null, initialFormat: null, sourceRect: null });
  }, []);

  const handleOpenRelease = useCallback((album: PopAlbum) => {
    setReleaseAlbum(album);
  }, []);

  const handleCloseRelease = useCallback(() => {
    setReleaseAlbum(null);
  }, []);

  const handleOpenArtist = useCallback(
    (artist: string) => {
      setArtistHallArtist(artist);
      const cert = artistCerts[artist];
      if (
        dataSource === "live" &&
        cert?.artistId &&
        cert.studioComplete &&
        !cert.celebratedStudioAt
      ) {
        void popGalleryApi
          .recordPopCelebration(cert.artistId, "studio", artist)
          .then(({ result }) => {
            if (!result.newly_recorded) return;
            setLiveArtists((prev) => {
              if (!prev || !prev[artist]) return prev;
              return {
                ...prev,
                [artist]: {
                  ...prev[artist],
                  celebratedStudioAt: result.celebrated_at,
                },
              };
            });
            setCelebrationKey((k) => k + 1);
            setHeroSweepingArtist(artist);
            if (heroSweepTimerRef.current !== null) {
              window.clearTimeout(heroSweepTimerRef.current);
            }
            heroSweepTimerRef.current = window.setTimeout(() => {
              setHeroSweepingArtist(null);
              heroSweepTimerRef.current = null;
            }, 1200);
            triggerCelebration({ soundEnabled });
          })
          .catch(() => {
            // ignore non-fatal celebration persistence failure
          });
      }
    },
    [artistCerts, dataSource, soundEnabled]
  );

  const handleCloseArtist = useCallback(() => {
    setArtistHallArtist(null);
  }, []);

  const handleOpenLyrics = useCallback((album: PopAlbum, track: Track) => {
    setLyricSheet({ album, track });
  }, []);

  const handleCloseLyrics = useCallback(() => {
    setLyricSheet(null);
  }, []);

  const handleSelectLyricTrack = useCallback((track: Track) => {
    setLyricSheet((prev) => (prev ? { ...prev, track } : null));
  }, []);

  const handleClearDust = useCallback(
    (albumId: string) => {
      const nowIso = new Date().toISOString();
      setClearedDustIds((prev) => ({ ...prev, [albumId]: true }));
      setPersistence((prev) => {
        const nextLastViewed = { ...prev.lastViewed, [albumId]: nowIso };
        saveLastViewed(nextLastViewed);
        return { ...prev, lastViewed: nextLastViewed };
      });
      if (!recordedViewsRef.current.has(albumId)) {
        recordedViewsRef.current.add(albumId);
        void popGalleryApi.recordPopView(albumId).catch(() => {});
      }
    },
    []
  );

  const handleToggleWishlist = useCallback(
    (artist: string, title: string) => {
      const key = makeArtistAlbumKey(artist, title);
      triggerDetent({ soundEnabled });
      const cert = artistCerts[artist];
      const existingRemote = cert?.wishlistItems?.find(
        (wl) => wl.work_title.trim().toLowerCase() === title.trim().toLowerCase()
      );
      const isCurrentlyWished =
        Boolean(persistence.wishlist[key]) || Boolean(existingRemote);

      if (popGalleryApi.isRemoteWritable() && cert?.artistId) {
        if (isCurrentlyWished && existingRemote) {
          void popGalleryApi
            .deletePopWishlist(existingRemote.id, key)
            .then(() => {
              setLiveArtists((prev) => {
                if (!prev || !prev[artist]) return prev;
                return {
                  ...prev,
                  [artist]: {
                    ...prev[artist],
                    wishlistItems: (prev[artist].wishlistItems ?? []).filter(
                      (wl) => wl.id !== existingRemote.id
                    ),
                  },
                };
              });
            })
            .catch(() => {});
        } else if (!isCurrentlyWished) {
          const entry = cert.studioEntries.find(
            (e) => e.title.trim().toLowerCase() === title.trim().toLowerCase()
          );
          void popGalleryApi
            .upsertPopWishlist({
              artist_id: cert.artistId,
              artist_name: artist,
              work_title: title,
              release_year: entry?.year ?? null,
              release_type: entry?.albumType ?? "studio",
            })
            .then(({ item }) => {
              setLiveArtists((prev) => {
                if (!prev || !prev[artist]) return prev;
                return {
                  ...prev,
                  [artist]: {
                    ...prev[artist],
                    wishlistItems: [...(prev[artist].wishlistItems ?? []), item],
                  },
                };
              });
            })
            .catch(() => {});
        }
        return;
      }

      setPersistence((prev) => {
        const nextWishlist = { ...prev.wishlist };
        if (nextWishlist[key]) delete nextWishlist[key];
        else nextWishlist[key] = true;
        saveWishlist(nextWishlist);
        return { ...prev, wishlist: nextWishlist };
      });
    },
    [artistCerts, persistence.wishlist, soundEnabled]
  );

  const handleCompleteSyntheticAlbum = useCallback(
    (artist: string, title: string) => {
      if (dataSource !== "synthetic") return;
      const beforeCert = evaluateArtistCertification(artist, albums, {
        dataSource,
        syntheticCompleted: persistence.syntheticCompleted,
      });
      const key = makeArtistAlbumKey(artist, title);
      const nextCompleted = { ...persistence.syntheticCompleted, [key]: true };
      saveSyntheticCompleted(nextCompleted);

      const afterCert = evaluateArtistCertification(artist, albums, {
        dataSource,
        syntheticCompleted: nextCompleted,
      });

      const shouldCelebrate = shouldTriggerArtistCelebration({
        wasStudioComplete: beforeCert.studioComplete,
        isStudioComplete: afterCert.studioComplete,
        celebratedAt: persistence.celebrated[artist],
      });

      if (shouldCelebrate) {
        const nowIso = new Date().toISOString();
        const nextCelebrated = {
          ...persistence.celebrated,
          [artist]: nowIso,
        };
        saveCelebratedArtist(nextCelebrated);
        void popGalleryApi.recordPopCelebration(artist, "studio", artist);
        setPersistence((prev) => ({
          ...prev,
          syntheticCompleted: nextCompleted,
          celebrated: nextCelebrated,
        }));
        setCelebrationKey((k) => k + 1);
        setHeroSweepingArtist(artist);
        if (heroSweepTimerRef.current !== null) {
          window.clearTimeout(heroSweepTimerRef.current);
        }
        heroSweepTimerRef.current = window.setTimeout(() => {
          setHeroSweepingArtist(null);
          heroSweepTimerRef.current = null;
        }, 1200);
        triggerCelebration({ soundEnabled });
      } else {
        setPersistence((prev) => ({
          ...prev,
          syntheticCompleted: nextCompleted,
        }));
        triggerDetent({ soundEnabled });
      }
    },
    [albums, dataSource, persistence, soundEnabled]
  );

  const handleCelebrationDone = useCallback(() => {
    setCelebrationKey(0);
  }, []);

  const scrollToAlbumById = useCallback(
    (albumId: string) => {
      const idx = stageAlbums.findIndex((alb) => alb.id === albumId);
      if (idx >= 0) setActiveIndex(idx);
      const target = stageRef.current?.querySelector(
        `.pop-album-slide[data-album-id="${CSS.escape(albumId)}"]`
      ) as HTMLElement | null;
      if (target) {
        target.scrollIntoView({
          behavior: "auto",
          block: "start",
        });
      }
    },
    [stageAlbums]
  );

  const commitDepth = useCallback((next: 0 | 1 | 2) => {
    if (railRef.current) {
      railRef.current.style.transition = "";
      railRef.current.style.transform = "";
    }
    setDepth(next);
  }, []);

  const armSuppressNextClick = () => {
    suppressNextClickRef.current = true;
    if (suppressTimerRef.current !== null) {
      window.clearTimeout(suppressTimerRef.current);
    }
    suppressTimerRef.current = window.setTimeout(() => {
      suppressNextClickRef.current = false;
      suppressTimerRef.current = null;
    }, 120);
  };

  // 统一无冲突空间滑轨 + 左滑 Zoom 手势控制器
  const handleRailPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (zoomState.album || releaseAlbum || artistHallArtist) return;
    const target = e.target as HTMLElement;
    if (
      target.closest(
        "[data-pop-scrubber], .pop-fmt-pill, .pop-title-btn, .pop-artist-btn, .pop-dust-veil, .pop-quick-search, .pop-search-notch-hit, .pop-wheel-viewport, .pop-sound-btn, .pop-edge-peek-cover, .pop-edge-spine-peek, a, input"
      )
    ) {
      return;
    }

    gestureRef.current = {
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      intent: "none",
      lastX: e.clientX,
      lastTime: performance.now(),
      velocityX: 0,
      targetEl: currentAlbum
        ? swipeTargetsRef.current.get(currentAlbum.id) ?? null
        : null,
      album: currentAlbum,
    };
  };

  const handleRailPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = gestureRef.current;
    if (!g || g.pointerId !== e.pointerId) return;

    const dx = e.clientX - g.startX;
    const dy = e.clientY - g.startY;

    // Depth 2 顶部轻下拉唤出隐身快搜胶囊
    if (
      g.intent === "none" &&
      depth === 2 &&
      !searchOpen &&
      (stageRef.current?.scrollTop ?? 0) <= 2 &&
      dy > 56 &&
      Math.abs(dy) > Math.abs(dx) * 1.5
    ) {
      gestureRef.current = null;
      setSearchOpen(true);
      return;
    }

    if (g.intent === "none") {
      if (Math.abs(dx) > 16 && Math.abs(dx) > Math.abs(dy) * 1.35) {
        if (depth === 2 && dx < 0) {
          if (!g.album) {
            gestureRef.current = null;
            return;
          }
          g.intent = "zoom";
        } else if (depth === 2 && dx > 0) {
          // 避开屏幕左缘 24px 系统返回手势热区
          if (g.startX < SYSTEM_LEFT_EDGE_GUARD_PX) {
            gestureRef.current = null;
            return;
          }
          g.intent = "rail";
        } else if (depth === 1) {
          g.intent = "rail";
        } else if (depth === 0 && dx < 0 && hall === "pop") {
          g.intent = "rail";
        } else {
          return;
        }

        try {
          e.currentTarget.setPointerCapture(e.pointerId);
        } catch {
          // ignore if pointer capture is unavailable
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

    if (g.intent === "zoom" && g.targetEl) {
      const prog = Math.min(1, Math.max(0, -dx / 180));
      g.targetEl.style.transition = "none";
      g.targetEl.style.transform = `scale(${(1 + prog * 0.065).toFixed(4)})`;
    } else if (g.intent === "rail" && railRef.current && rootRef.current) {
      const width = rootRef.current.clientWidth || window.innerWidth;
      const base = -depth * width;
      const maxMin = -2 * width;
      const rawNext = base + dx;
      const clamped = Math.min(0, Math.max(maxMin, rawNext));
      railRef.current.style.transition = "none";
      railRef.current.style.transform = `translate3d(${clamped}px, 0, 0)`;
    }
  };

  const handleRailPointerFinish = (
    e: React.PointerEvent<HTMLDivElement>,
    cancelled: boolean
  ) => {
    const g = gestureRef.current;
    if (!g || g.pointerId !== e.pointerId) return;
    gestureRef.current = null;

    if (g.targetEl) {
      g.targetEl.style.transition = "";
      g.targetEl.style.transform = "";
    }

    if (g.intent === "none") return;
    // 拦截紧随其后的幽灵 click，防止起手左滑进 Zoom 或右滑进抽屉时误翻封面
    armSuppressNextClick();

    const dx = e.clientX - g.startX;
    const rested = performance.now() - g.lastTime > 50;
    const velocity = cancelled || rested ? 0 : g.velocityX;

    if (g.intent === "zoom") {
      const flickedBack = velocity > 180;
      if (!cancelled && !flickedBack && g.album && (dx < -56 || velocity < -420)) {
        const coverEl = coverElsRef.current.get(g.album.id);
        const rect = coverEl?.getBoundingClientRect() ?? null;
        handleOpenZoom(g.album, null, rect);
      }
      return;
    }

    if (g.intent === "rail") {
      let nextDepth: 0 | 1 | 2 = depth;
      if (!cancelled) {
        if (depth > 0 && dx > 64) {
          nextDepth = (depth - 1) as 0 | 1;
        } else if (depth > 0 && velocity > 420 && dx > 0) {
          nextDepth = (depth - 1) as 0 | 1;
        } else if (depth < 2 && dx < -64 && !(depth === 0 && hall !== "pop")) {
          nextDepth = (depth + 1) as 1 | 2;
        } else if (
          depth < 2 &&
          velocity < -420 &&
          dx < 0 &&
          !(depth === 0 && hall !== "pop")
        ) {
          nextDepth = (depth + 1) as 1 | 2;
        }
      }
      commitDepth(nextDepth);
    }
  };

  const handleCloseSearch = useCallback(() => {
    setSearchQuery("");
    setSearchOpen(false);
  }, []);

  const currentGlow = glowSlots.colors[glowSlots.active];
  const isParallaxActive =
    depth === 2 &&
    !zoomState.album &&
    !releaseAlbum &&
    !artistHallArtist &&
    !lyricSheet &&
    !searchOpen;
  const activeArtistCert = artistHallArtist
    ? artistCerts[artistHallArtist] ??
      evaluateArtistCertification(artistHallArtist, albums, {
        dataSource,
        syntheticCompleted: persistence.syntheticCompleted,
      })
    : null;
  const activeArtistHeroCover = artistHallArtist
    ? activeArtistCert?.heroImageUrl ||
      albums.find((a) => a.artist === artistHallArtist && a.coverUrl)?.coverUrl
    : undefined;

  return (
    <div className="pop-gallery-root" ref={rootRef}>
      {/* 双层氛围光背景 */}
      <div
        className="pop-ambient-layer"
        style={{
          background: ambientGradient(glowSlots.colors[0]),
          opacity: glowSlots.active === 0 ? 1 : 0,
        }}
        aria-hidden="true"
      />
      <div
        className="pop-ambient-layer"
        style={{
          background: ambientGradient(glowSlots.colors[1]),
          opacity: glowSlots.active === 1 ? 1 : 0,
        }}
        aria-hidden="true"
      />

      {/* 三层空间滑轨：Depth 0 馆别 | Depth 1 维度 | Depth 2 单卡舞台 */}
      <div
        ref={railRef}
        className="pop-spatial-rail"
        data-depth={depth}
        onPointerDown={handleRailPointerDown}
        onPointerMove={handleRailPointerMove}
        onPointerUp={(e) => handleRailPointerFinish(e, false)}
        onPointerCancel={(e) => handleRailPointerFinish(e, true)}
        onClickCapture={(e) => {
          if (suppressNextClickRef.current) {
            suppressNextClickRef.current = false;
            if (suppressTimerRef.current !== null) {
              window.clearTimeout(suppressTimerRef.current);
              suppressTimerRef.current = null;
            }
            e.preventDefault();
            e.stopPropagation();
          }
        }}
      >
        {/* Depth 0：馆别滚轮 */}
        <PopWheelPane
          heading="馆别"
          items={HALL_ITEMS}
          selectedId={hall}
          onSelect={(id) => setHall(id as PopHall)}
          onActivateSelected={(id) => {
            if (id === "pop") commitDepth(1);
            else navigate("/wall");
          }}
          soundEnabled={soundEnabled}
          onToggleSound={() => setSoundEnabled((prev) => !prev)}
          footer={
            hall === "classical" ? (
              <div className="pop-hall-transition-card">
                <p className="text-xs leading-relaxed text-[#9CA4B6]">
                  古典馆与流行馆解耦展示，按作品与演绎版本组织。
                </p>
                <button
                  type="button"
                  className="pop-hall-enter-btn"
                  onClick={() => navigate("/wall")}
                >
                  前往封面墙 / 古典视图
                </button>
              </div>
            ) : (
              <button
                type="button"
                className="pop-hall-enter-btn"
                onClick={() => {
                  triggerDetent({ soundEnabled });
                  commitDepth(1);
                }}
              >
                进入流行馆维度
              </button>
            )
          }
        />

        {/* Depth 1：维度滚轮 */}
        <PopWheelPane
          heading="维度"
          items={DIMENSION_ITEMS}
          selectedId={dimension}
          onSelect={(id) => setDimension(id as PopDimension)}
          onActivateSelected={() => commitDepth(2)}
          soundEnabled={soundEnabled}
          onToggleSound={() => setSoundEnabled((prev) => !prev)}
          rightPeek={{
            coverUrl: currentAlbum?.coverUrl,
            title: currentAlbum?.title,
            onEnter: () => commitDepth(2),
          }}
        />

        {/* Depth 2：全屏单卡舞台 */}
        <div className="pop-rail-pane pop-stage-pane">
          {/* 克制顶栏 */}
          <header className="pop-topbar">
            <Link to="/" className="pop-back-link">
              <ChevronLeft className="h-4 w-4" aria-hidden="true" />
              <span>案头</span>
            </Link>

            {!loading && !loadError && stageAlbums.length > 0 && (
              <span className="pop-index-pill" aria-live="polite">
                {activeIndex + 1} / {stageAlbums.length}
              </span>
            )}
          </header>

          {/* 顶部隐身快搜 */}
          <PopQuickSearch
            open={searchOpen}
            query={searchQuery}
            resultCount={stageAlbums.length}
            onOpenToggle={() => setSearchOpen((prev) => !prev)}
            onQueryChange={setSearchQuery}
            onCloseAndClear={handleCloseSearch}
          />

          {/* 左侧边缘脊柱微露（无文字提示，入场轻弹 0.5s 后收回） */}
          <button
            type="button"
            className={`pop-edge-spine-peek ${spinePeeking ? "is-peeking" : ""}`}
            aria-label="打开维度滚轮"
            onClick={() => {
              triggerDetent({ soundEnabled });
              commitDepth(1);
            }}
          />

          {/* 主舞台 */}
          {loading ? (
            <div className="relative z-10 flex h-[100dvh] items-center justify-center text-sm text-[#9CA4B6]">
              正在载入流行馆…
            </div>
          ) : loadError ? (
            <div className="relative z-10 flex h-[100dvh] flex-col items-center justify-center gap-4 px-6 text-center">
              <p className="text-sm text-[#F4F5F8]">{loadError}</p>
              <div className="flex items-center gap-3">
                <button
                  type="button"
                  onClick={fetchAlbums}
                  className="pop-zoom-close"
                >
                  重试
                </button>
                <Link to="/" className="pop-back-link">
                  返回案头
                </Link>
              </div>
            </div>
          ) : stageAlbums.length === 0 ? (
            <div className="relative z-10 flex h-[100dvh] flex-col items-center justify-center gap-4 px-6 text-center">
              <p className="text-sm text-[#9CA4B6]">
                {isSearching
                  ? "未找到匹配的唱片。"
                  : "当前账本没有可陈列的流行馆唱片。"}
              </p>
              {isSearching ? (
                <button
                  type="button"
                  onClick={handleCloseSearch}
                  className="pop-zoom-close"
                >
                  清空搜索
                </button>
              ) : (
                <Link to="/" className="pop-back-link">
                  返回案头
                </Link>
              )}
            </div>
          ) : (
            <main
              ref={stageRef}
              className="pop-stage-scroll"
              aria-label="流行馆单卡画廊"
            >
              {stageEntries.map((entry, idx) => (
                <PopAlbumCard
                  key={entry.album.id}
                  album={entry.album}
                  index={idx}
                  priority={idx <= 1}
                  parallaxEnabled={isParallaxActive && idx === activeIndex}
                  editorial={entry.editorial}
                  artistCert={artistCerts[entry.album.artist]}
                  dustCleared={Boolean(clearedDustIds[entry.album.id])}
                  soundEnabled={soundEnabled}
                  onClearDust={handleClearDust}
                  onOpenArtist={handleOpenArtist}
                  onOpenZoom={handleOpenZoom}
                  onOpenRelease={handleOpenRelease}
                  onOpenLyrics={handleOpenLyrics}
                  registerSwipeTarget={registerSwipeTarget}
                  registerCoverEl={registerCoverEl}
                />
              ))}
            </main>
          )}

          {/* 大曲库右侧棘轮标尺 */}
          {!loading && !loadError && !isSearching && depth === 2 && (
            <>
              {dimension === "decades" && (
                <PopDecadeScrubber
                  groups={decadeGroups}
                  activeDecade={activeDecade}
                  soundEnabled={soundEnabled}
                  onJumpToAlbum={scrollToAlbumById}
                />
              )}
              {dimension === "artist" && (
                <PopArtistScrubber
                  groups={artistGroups}
                  activeLetter={activeLetter}
                  soundEnabled={soundEnabled}
                  onJumpToAlbum={scrollToAlbumById}
                />
              )}
            </>
          )}
        </div>
      </div>

      {/* 原位 Zoom 个人收藏展开层 */}
      <PopZoomLayer
        album={zoomState.album}
        initialFormat={zoomState.initialFormat}
        sourceRect={zoomState.sourceRect}
        ambientRgb={currentGlow}
        onClose={handleCloseZoom}
      />

      {/* 客观制作与发行档案 Sheet */}
      <PopReleaseSheet album={releaseAlbum} onClose={handleCloseRelease} />

      {/* 曲目歌词暗色大字号抽屉（懒加载） */}
      <PopLyricSheet
        album={lyricSheet?.album ?? null}
        track={lyricSheet?.track ?? null}
        dataSource={dataSource}
        onSelectTrack={handleSelectLyricTrack}
        onClose={handleCloseLyrics}
      />

      {/* 艺人收藏殿堂 Sheet */}
      <PopArtistHallSheet
        artist={artistHallArtist}
        cert={activeArtistCert}
        heroCoverUrl={activeArtistHeroCover}
        isLiveMode={dataSource === "live"}
        celebrating={
          artistHallArtist !== null && heroSweepingArtist === artistHallArtist
        }
        wishlist={persistence.wishlist}
        onClose={handleCloseArtist}
        onJumpToAlbum={scrollToAlbumById}
        onToggleWishlist={handleToggleWishlist}
        onCompleteSyntheticAlbum={handleCompleteSyntheticAlbum}
      />

      {/* 集齐庆祝暗金粒子微爆（<= 36 颗，1.2s） */}
      <PopCelebrationCanvas
        triggerKey={celebrationKey}
        onDone={handleCelebrationDone}
      />
    </div>
  );
}
