import { useEffect, useMemo, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, X } from "lucide-react";
import { fetchPopLyrics } from "../../api/popGalleryApi";
import {
  getSyntheticTrackLyrics,
  stripLrcTimestamps,
  type PopAlbum,
} from "../../lib/popGalleryAdapter";
import type { DataSourceMode, Track } from "../../types/collection";

type WakeLockSentinelLike = {
  released?: boolean;
  release: () => Promise<void>;
};

type NavigatorWithWakeLock = Navigator & {
  wakeLock?: {
    request: (type: "screen") => Promise<WakeLockSentinelLike>;
  };
};

export type PopLyricSheetProps = {
  album: PopAlbum | null;
  track: Track | null;
  dataSource: DataSourceMode;
  onSelectTrack: (track: Track) => void;
  onClose: () => void;
};

/**
 * 曲目歌词暗色大字号抽屉（PopLyricSheet）：
 * - 沿用 PopReleaseSheet 视觉语言与下拉收起手势
 * - 仅在有歌词曲目点击时挂载懒加载（live 走 GET /api/v1/pop/lyrics，synthetic 用演示歌词）
 * - 优先展示 plain_text，若仅有 synced_lrc 自动剥离 [mm:ss.xx] 时间标签
 * - 打开时尝试申请 Screen Wake Lock 防熄屏，关闭/卸载/切后台自动 release()
 */
export function PopLyricSheet({
  album,
  track,
  dataSource,
  onSelectTrack,
  onClose,
}: PopLyricSheetProps) {
  const isOpen = album !== null && track !== null;
  const [rendered, setRendered] = useState<{ album: PopAlbum; track: Track } | null>(
    album && track ? { album, track } : null
  );
  const [loading, setLoading] = useState(false);
  const [lyricText, setLyricText] = useState("");
  const [lyricSource, setLyricSource] = useState<string>("");
  const [loadFailed, setLoadFailed] = useState(false);

  const panelRef = useRef<HTMLDivElement | null>(null);
  const closeBtnRef = useRef<HTMLButtonElement | null>(null);
  const wakeLockRef = useRef<WakeLockSentinelLike | null>(null);
  const dragRef = useRef<{
    pointerId: number;
    startY: number;
    lastY: number;
    lastTime: number;
    velocityY: number;
  } | null>(null);

  useEffect(() => {
    if (album && track) {
      setRendered({ album, track });
    }
  }, [album, track]);

  // Escape & focus management.
  useEffect(() => {
    if (!isOpen) return;
    closeBtnRef.current?.focus({ preventScroll: true });
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isOpen, onClose]);

  // Screen Wake Lock lifecycle (quietly ignored if unsupported or rejected).
  useEffect(() => {
    if (!isOpen) return;
    let active = true;

    const releaseWakeLock = () => {
      const sentinel = wakeLockRef.current;
      wakeLockRef.current = null;
      if (sentinel && !sentinel.released) {
        sentinel.release().catch(() => {
          // ignore release errors
        });
      }
    };

    const requestWakeLock = () => {
      if (!active || document.visibilityState !== "visible") return;
      const nav = navigator as NavigatorWithWakeLock;
      if (!nav.wakeLock?.request) return;
      nav.wakeLock
        .request("screen")
        .then((sentinel) => {
          if (!active || document.visibilityState !== "visible") {
            sentinel.release().catch(() => {});
            return;
          }
          wakeLockRef.current = sentinel;
        })
        .catch(() => {
          // silently ignore unsupported or rejected wake lock
        });
    };

    const onVisibilityChange = () => {
      if (document.visibilityState === "hidden") {
        releaseWakeLock();
      } else if (document.visibilityState === "visible") {
        requestWakeLock();
      }
    };

    requestWakeLock();
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      active = false;
      document.removeEventListener("visibilitychange", onVisibilityChange);
      releaseWakeLock();
    };
  }, [isOpen]);

  // Lazy-load lyric text when open track changes.
  useEffect(() => {
    if (!album || !track) return;
    const releaseId = track.releaseId ?? album.copies[0]?.releaseId ?? "";
    const disc = track.disc ?? 1;
    let cancelled = false;

    setLoading(true);
    setLoadFailed(false);
    setLyricText("");
    setLyricSource("");

    const applyRow = (
      row: { plain_text?: string; synced_lrc?: string; source?: string } | null
    ) => {
      if (cancelled) return;
      if (!row) {
        setLoadFailed(true);
        setLoading(false);
        return;
      }
      const plain = row.plain_text?.trim() ?? "";
      const synced = row.synced_lrc?.trim() ?? "";
      const text = plain.length > 0 ? plain : stripLrcTimestamps(synced);
      setLyricText(text);
      setLyricSource(row.source ?? "");
      setLoading(false);
    };

    if (dataSource === "synthetic") {
      applyRow(getSyntheticTrackLyrics(releaseId, disc, track.no));
      return () => {
        cancelled = true;
      };
    }

    if (!releaseId) {
      setLoadFailed(true);
      setLoading(false);
      return () => {
        cancelled = true;
      };
    }

    fetchPopLyrics(releaseId, disc, track.no)
      .then((row) => applyRow(row))
      .catch(() => {
        if (!cancelled) {
          setLoadFailed(true);
          setLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [album, track, dataSource]);

  const active = isOpen && album && track ? { album, track } : rendered;

  const lyricTracks = useMemo(() => {
    if (!active) return [];
    return active.album.tracks.filter((t) => Boolean(t.hasLyrics));
  }, [active]);

  const currentIdx = useMemo(() => {
    if (!active) return -1;
    return lyricTracks.findIndex(
      (t) => t.no === active.track.no && (t.disc ?? 1) === (active.track.disc ?? 1)
    );
  }, [active, lyricTracks]);

  const prevTrack = currentIdx > 0 ? lyricTracks[currentIdx - 1] : null;
  const nextTrack =
    currentIdx >= 0 && currentIdx < lyricTracks.length - 1
      ? lyricTracks[currentIdx + 1]
      : null;

  const handleGrabDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement).closest("button")) return;
    dragRef.current = {
      pointerId: e.pointerId,
      startY: e.clientY,
      lastY: e.clientY,
      lastTime: performance.now(),
      velocityY: 0,
    };
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // ignore
    }
  };

  const handleGrabMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = dragRef.current;
    const panel = panelRef.current;
    if (!g || !panel || g.pointerId !== e.pointerId) return;

    const now = performance.now();
    const dt = Math.max(now - g.lastTime, 8);
    if (e.clientY !== g.lastY) {
      g.velocityY = ((e.clientY - g.lastY) / dt) * 1000;
      g.lastY = e.clientY;
      g.lastTime = now;
    }
    const dy = Math.max(0, e.clientY - g.startY);
    panel.style.transition = "none";
    panel.style.transform = `translate3d(0, ${dy}px, 0)`;
  };

  const handleGrabEnd = (
    e: React.PointerEvent<HTMLDivElement>,
    cancelled: boolean
  ) => {
    const g = dragRef.current;
    const panel = panelRef.current;
    if (!g || g.pointerId !== e.pointerId) return;
    dragRef.current = null;
    if (panel) {
      panel.style.transition = "";
      panel.style.transform = "";
    }
    const dy = e.clientY - g.startY;
    const rested = performance.now() - g.lastTime > 50;
    const velocity = cancelled || rested ? 0 : g.velocityY;
    if (!cancelled && velocity >= -180 && (dy > 96 || velocity > 480)) {
      onClose();
    }
  };

  return (
    <div
      role="dialog"
      aria-modal={isOpen ? "true" : undefined}
      aria-hidden={!isOpen}
      aria-label={active ? `${active.track.title} 歌词` : "歌词"}
      className={`pop-sheet-backdrop ${isOpen ? "is-open" : ""}`}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="pop-sheet-panel pop-lyric-panel" ref={panelRef}>
        <div
          className="pop-sheet-grab-zone"
          onPointerDown={handleGrabDown}
          onPointerMove={handleGrabMove}
          onPointerUp={(e) => handleGrabEnd(e, false)}
          onPointerCancel={(e) => handleGrabEnd(e, true)}
        >
          <div className="pop-sheet-grabber" aria-hidden="true" />
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0">
              <p className="pop-tabular text-[11px] uppercase tracking-wider text-[#9CA4B6]">
                {active ? `Track ${String(active.track.no).padStart(2, "0")}` : ""}
                {active?.album.title ? ` · ${active.album.title}` : ""}
              </p>
              <h3 className="mt-1 text-xl font-semibold tracking-tight text-[#F4F5F8] break-words">
                {active?.track.title}
              </h3>
              {lyricSource && (
                <p className="mt-1 text-[11px] text-[#7A8296]">{lyricSource}</p>
              )}
            </div>

            <button
              ref={closeBtnRef}
              type="button"
              onClick={onClose}
              aria-label="关闭歌词"
              className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-white/10 bg-[#12141A] text-[#CBD2DF] transition-transform duration-150 active:scale-95 focus-visible:outline-2 focus-visible:outline-[#F4F5F8]"
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          </div>
        </div>

        <div className="pop-sheet-scroll pop-lyric-body">
          {loading ? (
            <p className="text-sm text-[#9CA4B6]">正在加载歌词…</p>
          ) : loadFailed ? (
            <p className="text-sm text-[#9CA4B6]">未能读取该曲目歌词。</p>
          ) : (
            <div className="pop-lyric-text">{lyricText}</div>
          )}
        </div>

        {lyricTracks.length > 1 && (
          <div className="pop-lyric-footer">
            <button
              type="button"
              className="pop-lyric-nav-btn"
              disabled={!prevTrack}
              onClick={() => prevTrack && onSelectTrack(prevTrack)}
            >
              <ChevronLeft className="h-4 w-4 shrink-0" aria-hidden="true" />
              <span className="truncate">
                {prevTrack ? prevTrack.title : "上一首"}
              </span>
            </button>
            <button
              type="button"
              className="pop-lyric-nav-btn is-next"
              disabled={!nextTrack}
              onClick={() => nextTrack && onSelectTrack(nextTrack)}
            >
              <span className="truncate">
                {nextTrack ? nextTrack.title : "下一首"}
              </span>
              <ChevronRight className="h-4 w-4 shrink-0" aria-hidden="true" />
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
