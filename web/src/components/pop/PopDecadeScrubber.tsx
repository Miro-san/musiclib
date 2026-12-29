import { useRef, useState } from "react";
import type { PopDecadeGroup } from "../../lib/popGalleryAdapter";
import { triggerDetent } from "../../lib/popHaptics";

export type PopDecadeScrubberProps = {
  groups: PopDecadeGroup[];
  activeDecade?: string;
  soundEnabled: boolean;
  onJumpToAlbum: (albumId: string) => void;
};

/**
 * Decades 模式右侧独立 44px 触控热区年代快跳标尺。
 * 按住上下拖动伴随棘轮触感与悬浮年代气泡，松手吸附该年代首张唱片。
 */
export function PopDecadeScrubber({
  groups,
  activeDecade,
  soundEnabled,
  onJumpToAlbum,
}: PopDecadeScrubberProps) {
  const railRef = useRef<HTMLDivElement | null>(null);
  const lastDecadeRef = useRef<string | null>(null);
  const activePointerRef = useRef<number | null>(null);
  const [bubble, setBubble] = useState<{ label: string; topPx: number } | null>(
    null
  );

  if (groups.length === 0) return null;

  const pickByY = (clientY: number) => {
    const rail = railRef.current;
    if (!rail) return;
    const rect = rail.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (clientY - rect.top) / Math.max(1, rect.height)));
    const idx = Math.min(groups.length - 1, Math.floor(ratio * groups.length));
    const group = groups[idx];
    if (!group) return;

    const topPx = Math.max(96, Math.min(window.innerHeight - 96, clientY));
    setBubble({ label: group.decade, topPx });

    if (group.decade !== lastDecadeRef.current) {
      lastDecadeRef.current = group.decade;
      triggerDetent({ soundEnabled });
      onJumpToAlbum(group.firstAlbumId);
    }
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    e.stopPropagation();
    activePointerRef.current = e.pointerId;
    lastDecadeRef.current = null;
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // ignore if unavailable
    }
    pickByY(e.clientY);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (activePointerRef.current !== e.pointerId) return;
    e.stopPropagation();
    pickByY(e.clientY);
  };

  const handlePointerEnd = (e: React.PointerEvent<HTMLDivElement>) => {
    if (activePointerRef.current !== e.pointerId) return;
    e.stopPropagation();
    activePointerRef.current = null;
    lastDecadeRef.current = null;
    setBubble(null);
  };

  return (
    <>
      <div
        className="pop-scrubber-hit"
        data-pop-scrubber="true"
        role="slider"
        aria-label="年代快跳标尺"
        aria-valuemin={0}
        aria-valuemax={Math.max(0, groups.length - 1)}
        aria-valuenow={Math.max(
          0,
          groups.findIndex((g) => g.decade === activeDecade)
        )}
        aria-valuetext={activeDecade ?? groups[0].decade}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        onPointerCancel={handlePointerEnd}
      >
        <div className="pop-scrubber-pill" ref={railRef}>
          {groups.map((group) => (
            <span
              key={group.decade}
              className={`pop-scrubber-tick pop-tabular ${
                group.decade === activeDecade ? "is-active" : ""
              }`}
            >
              {group.decade}
            </span>
          ))}
        </div>
      </div>

      {bubble && (
        <div
          className="pop-scrub-bubble pop-tabular"
          style={{ top: `${bubble.topPx}px` }}
          aria-hidden="true"
        >
          {bubble.label}
        </div>
      )}
    </>
  );
}
