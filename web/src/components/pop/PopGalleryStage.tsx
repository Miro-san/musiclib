import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { ChevronLeft } from "lucide-react";
import {
  DEFAULT_AMBIENT_RGB,
  extractCoverGlowColor,
  getCachedCoverGlow,
  loadPopAlbums,
  type PopAlbum,
  type PopFormatCategory,
  type RgbTuple,
} from "../../lib/popGalleryAdapter";
import type { DatasetMode, DataSourceMode } from "../../types/collection";
import { PopAlbumCard } from "./PopAlbumCard";
import { PopReleaseSheet } from "./PopReleaseSheet";
import { PopZoomLayer } from "./PopZoomLayer";
import "./popGallery.css";

function ambientGradient([r, g, b]: RgbTuple): string {
  return `radial-gradient(62% 48% at 50% 34%, rgba(${r}, ${g}, ${b}, 0.34) 0%, rgba(${r}, ${g}, ${b}, 0.08) 46%, rgba(8, 9, 12, 0) 76%)`;
}

/**
 * 移动端流行馆 V3.0 · 全屏单卡舞台（/pop）：
 * - 100dvh + vertical scroll-snap 单页单卡
 * - 双层主色氛围光交叉平滑过渡（封面主色内存缓存，滑动零重复像素计算）
 * - 左滑或点介质胶囊触发原位 Zoom 展开层
 * - 点专辑名弹出客观「制作与发行档案」Sheet
 */
export function PopGalleryStage({
  mode,
  dataSource,
}: {
  mode: DatasetMode;
  dataSource: DataSourceMode;
}) {
  const [albums, setAlbums] = useState<PopAlbum[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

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

  const stageRef = useRef<HTMLElement | null>(null);
  const swipeTargetsRef = useRef<Map<string, HTMLDivElement>>(new Map());
  const coverElsRef = useRef<Map<string, HTMLElement>>(new Map());
  const activeAlbumIdRef = useRef<string | null>(null);
  const suppressNextClickRef = useRef(false);
  const suppressTimerRef = useRef<number | null>(null);

  const swipeRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    dragging: boolean;
    lastX: number;
    lastTime: number;
    velocityX: number;
    targetEl: HTMLDivElement | null;
    album: PopAlbum;
  } | null>(null);

  useEffect(() => {
    return () => {
      if (suppressTimerRef.current !== null) {
        window.clearTimeout(suppressTimerRef.current);
        suppressTimerRef.current = null;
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

  const fetchAlbums = useCallback(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError("");
    loadPopAlbums(mode, dataSource)
      .then((list) => {
        if (cancelled) return;
        setAlbums(list);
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

  // 提取当前与相邻封面主色（全部命中缓存，滑动零重复像素计算）
  useEffect(() => {
    if (albums.length === 0) return;
    const current = albums[activeIndex];
    if (!current) return;

    activeAlbumIdRef.current = current.id;
    let cancelled = false;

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

    // 预热前后各一张
    const neighbors = [albums[activeIndex - 1], albums[activeIndex + 1]];
    for (const neighbor of neighbors) {
      if (neighbor?.coverUrl && !getCachedCoverGlow(neighbor.coverUrl)) {
        void extractCoverGlowColor(neighbor.coverUrl);
      }
    }

    return () => {
      cancelled = true;
    };
  }, [albums, activeIndex, applyGlow]);

  // 监听垂直 scroll-snap 切换当前唱片
  useEffect(() => {
    const root = stageRef.current;
    if (!root || albums.length === 0) return;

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
  }, [albums]);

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

  // 左滑手势进入右侧深层（原位 Zoom 展开个人收藏层）
  const handleStagePointerDown = (e: React.PointerEvent<HTMLElement>) => {
    if (zoomState.album || releaseAlbum || albums.length === 0) return;
    if ((e.target as HTMLElement).closest(".pop-fmt-pill, .pop-title-btn, a")) {
      return;
    }
    const album = albums[activeIndex];
    if (!album) return;

    swipeRef.current = {
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      dragging: false,
      lastX: e.clientX,
      lastTime: performance.now(),
      velocityX: 0,
      targetEl: swipeTargetsRef.current.get(album.id) ?? null,
      album,
    };
  };

  const handleStagePointerMove = (e: React.PointerEvent<HTMLElement>) => {
    const g = swipeRef.current;
    if (!g || g.pointerId !== e.pointerId) return;

    const dx = e.clientX - g.startX;
    const dy = e.clientY - g.startY;

    if (!g.dragging) {
      if (dx < -16 && Math.abs(dx) > Math.abs(dy) * 1.35) {
        g.dragging = true;
        try {
          e.currentTarget.setPointerCapture(e.pointerId);
        } catch {
          // ignore if pointer capture is unavailable
        }
      } else if (Math.abs(dy) > 14 && Math.abs(dy) > Math.abs(dx)) {
        swipeRef.current = null;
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

    if (g.targetEl) {
      const prog = Math.min(1, Math.max(0, -dx / 180));
      g.targetEl.style.transition = "none";
      g.targetEl.style.transform = `scale(${(1 + prog * 0.065).toFixed(4)})`;
    }
  };

  const handleStagePointerFinish = (
    e: React.PointerEvent<HTMLElement>,
    cancelled: boolean
  ) => {
    const g = swipeRef.current;
    if (!g || g.pointerId !== e.pointerId) return;
    swipeRef.current = null;

    if (g.targetEl) {
      g.targetEl.style.transition = "";
      g.targetEl.style.transform = "";
    }

    if (!g.dragging) return;
    // 拦截紧随其后的幽灵 click，防止起手左滑进 Zoom 时误翻背面
    suppressNextClickRef.current = true;
    if (suppressTimerRef.current !== null) {
      window.clearTimeout(suppressTimerRef.current);
    }
    suppressTimerRef.current = window.setTimeout(() => {
      suppressNextClickRef.current = false;
      suppressTimerRef.current = null;
    }, 120);

    const dx = e.clientX - g.startX;
    const rested = performance.now() - g.lastTime > 50;
    const velocity = cancelled || rested ? 0 : g.velocityX;
    const flickedBack = velocity > 180;

    if (!cancelled && !flickedBack && (dx < -56 || velocity < -420)) {
      const coverEl = coverElsRef.current.get(g.album.id);
      const rect = coverEl?.getBoundingClientRect() ?? null;
      handleOpenZoom(g.album, null, rect);
    }
  };

  const currentGlow = glowSlots.colors[glowSlots.active];

  return (
    <div className="pop-gallery-root">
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

      {/* 克制顶栏 */}
      <header className="pop-topbar">
        <Link to="/" className="pop-back-link">
          <ChevronLeft className="h-4 w-4" aria-hidden="true" />
          <span>案头</span>
        </Link>

        {!loading && !loadError && albums.length > 0 && (
          <span className="pop-index-pill" aria-live="polite">
            {activeIndex + 1} / {albums.length}
          </span>
        )}
      </header>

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
      ) : albums.length === 0 ? (
        <div className="relative z-10 flex h-[100dvh] flex-col items-center justify-center gap-4 px-6 text-center">
          <p className="text-sm text-[#9CA4B6]">当前账本没有可陈列的流行馆唱片。</p>
          <Link to="/" className="pop-back-link">
            返回案头
          </Link>
        </div>
      ) : (
        <main
          ref={stageRef}
          className="pop-stage-scroll"
          aria-label="流行馆单卡画廊"
          onPointerDown={handleStagePointerDown}
          onPointerMove={handleStagePointerMove}
          onPointerUp={(e) => handleStagePointerFinish(e, false)}
          onPointerCancel={(e) => handleStagePointerFinish(e, true)}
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
          {albums.map((album, idx) => (
            <PopAlbumCard
              key={album.id}
              album={album}
              index={idx}
              priority={idx <= 1}
              onOpenZoom={handleOpenZoom}
              onOpenRelease={handleOpenRelease}
              registerSwipeTarget={registerSwipeTarget}
              registerCoverEl={registerCoverEl}
            />
          ))}
        </main>
      )}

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
    </div>
  );
}
