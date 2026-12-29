import { useEffect, useState } from "react";
import {
  generatePreBlurredCover,
  getCachedMistCover,
} from "../../lib/popMistCanvas";
import { triggerDetent } from "../../lib/popHaptics";

/**
 * 尘封许久的老唱片薄雾层：
 * - 严禁使用滚动中实时 backdrop-filter 动态 blur；
 * - 改用离屏 canvas 预生成低分辨率模糊位图覆盖，轻触后仅做 400ms opacity 淡出擦散。
 */
export function PopDustVeil({
  albumId,
  coverUrl,
  days,
  soundEnabled,
  onCleared,
}: {
  albumId: string;
  coverUrl?: string;
  days: number;
  soundEnabled: boolean;
  onCleared: (albumId: string) => void;
}) {
  const [mistSrc, setMistSrc] = useState<string | null>(
    () => getCachedMistCover(coverUrl) ?? null
  );
  const [fading, setFading] = useState(false);

  useEffect(() => {
    let cancelled = false;
    const cached = getCachedMistCover(coverUrl);
    if (cached) {
      setMistSrc(cached);
      return;
    }
    generatePreBlurredCover(coverUrl).then((url) => {
      if (!cancelled) setMistSrc(url);
    });
    return () => {
      cancelled = true;
    };
  }, [coverUrl]);

  const handleClear = (e: React.MouseEvent<HTMLDivElement>) => {
    e.stopPropagation();
    if (fading) return;
    setFading(true);
    triggerDetent({ soundEnabled });
    window.setTimeout(() => {
      onCleared(albumId);
    }, 410);
  };

  return (
    <div
      role="button"
      tabIndex={0}
      className={`pop-dust-veil ${fading ? "is-clearing" : ""}`}
      aria-label={`${days} 天未翻牌，轻触擦散薄雾`}
      onClick={handleClear}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          e.stopPropagation();
          if (!fading) {
            setFading(true);
            triggerDetent({ soundEnabled });
            window.setTimeout(() => onCleared(albumId), 410);
          }
        }
      }}
    >
      {mistSrc && (
        <img
          src={mistSrc}
          alt=""
          className="pop-dust-mist-img"
          aria-hidden="true"
          draggable={false}
        />
      )}
      <div className="pop-dust-content">
        <span className="pop-dust-days pop-tabular">{days}d</span>
        <span className="pop-dust-sub">{days} 天未翻牌</span>
      </div>
    </div>
  );
}
