import { useRef, useState } from "react";
import { ChevronLeft } from "lucide-react";
import type { PopArtistLetterGroup } from "../../lib/popGalleryAdapter";
import { triggerDetent } from "../../lib/popHaptics";

const PULL_LEFT_OPEN_PX = 24;
const PULL_LEFT_CLOSE_PX = 10;
const SUB_STEP_PX = 32;

export type PopArtistScrubberProps = {
  groups: PopArtistLetterGroup[];
  activeLetter?: string;
  soundEnabled: boolean;
  onJumpToAlbum: (albumId: string) => void;
};

/**
 * Artist 模式两段式精细棘轮（方案 A）：
 * - 第一段：右侧 44px 热区 A–Z 标尺粗扫首字母；
 * - 第二段：当前字母艺人数 > 1 时，手指不离屏顺势向左轻拉 (>= 24px)，原地展开该字母艺人子滚轮，
 *   上下微滑直选艺人，松手一步直达；往右挪回 (< 10px) 退回粗扫。
 */
export function PopArtistScrubber({
  groups,
  activeLetter,
  soundEnabled,
  onJumpToAlbum,
}: PopArtistScrubberProps) {
  const railRef = useRef<HTMLDivElement | null>(null);
  const gestureRef = useRef<{
    pointerId: number;
    startX: number;
    currentLetter: string;
    subMode: boolean;
    subOriginY: number;
    subIdx: number;
  } | null>(null);

  const [bubble, setBubble] = useState<{
    letter: string;
    text: string;
    hasMore: boolean;
    topPx: number;
  } | null>(null);

  const [subWheel, setSubWheel] = useState<{
    group: PopArtistLetterGroup;
    activeIdx: number;
    topPx: number;
  } | null>(null);

  if (groups.length === 0) return null;

  const findGroup = (letter: string) =>
    groups.find((g) => g.letter === letter);

  const selectLetter = (
    g: NonNullable<typeof gestureRef.current>,
    clientY: number,
    forceJump: boolean
  ) => {
    const rail = railRef.current;
    if (!rail) return;
    const rect = rail.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (clientY - rect.top) / Math.max(1, rect.height)));
    const idx = Math.min(groups.length - 1, Math.floor(ratio * groups.length));
    const group = groups[idx];
    if (!group) return;

    const topPx = Math.max(96, Math.min(window.innerHeight - 96, clientY));
    const firstArtist = group.artists[0];
    setSubWheel(null);
    setBubble({
      letter: group.letter,
      text:
        group.artists.length > 1
          ? `${group.letter} · ${group.artists.length} 位艺人`
          : `${group.letter} · ${firstArtist?.artist ?? ""}`,
      hasMore: group.artists.length > 1,
      topPx,
    });

    if (forceJump || group.letter !== g.currentLetter) {
      g.currentLetter = group.letter;
      triggerDetent({ soundEnabled });
      if (firstArtist) {
        onJumpToAlbum(firstArtist.firstAlbumId);
      }
    }
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    e.stopPropagation();
    const state = {
      pointerId: e.pointerId,
      startX: e.clientX,
      currentLetter: "",
      subMode: false,
      subOriginY: e.clientY,
      subIdx: 0,
    };
    gestureRef.current = state;
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // ignore if unavailable
    }
    selectLetter(state, e.clientY, true);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = gestureRef.current;
    if (!g || g.pointerId !== e.pointerId) return;
    e.stopPropagation();

    const pullLeft = g.startX - e.clientX;
    const curGroup = findGroup(g.currentLetter);

    if (!g.subMode && curGroup && curGroup.artists.length > 1 && pullLeft >= PULL_LEFT_OPEN_PX) {
      g.subMode = true;
      g.subOriginY = e.clientY;
      g.subIdx = 0;
      setBubble(null);
      setSubWheel({
        group: curGroup,
        activeIdx: 0,
        topPx: Math.max(120, Math.min(window.innerHeight - 120, e.clientY)),
      });
      triggerDetent({ soundEnabled });
      return;
    }

    if (g.subMode && curGroup) {
      if (pullLeft < PULL_LEFT_CLOSE_PX) {
        g.subMode = false;
        setSubWheel(null);
        selectLetter(g, e.clientY, false);
        return;
      }
      const deltaIdx = Math.round((e.clientY - g.subOriginY) / SUB_STEP_PX);
      const nextIdx = Math.min(
        curGroup.artists.length - 1,
        Math.max(0, deltaIdx)
      );
      if (nextIdx !== g.subIdx) {
        g.subIdx = nextIdx;
        triggerDetent({ soundEnabled });
        setSubWheel((prev) => (prev ? { ...prev, activeIdx: nextIdx } : prev));
        const target = curGroup.artists[nextIdx];
        if (target) {
          onJumpToAlbum(target.firstAlbumId);
        }
      }
      return;
    }

    selectLetter(g, e.clientY, false);
  };

  const handlePointerEnd = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = gestureRef.current;
    if (!g || g.pointerId !== e.pointerId) return;
    e.stopPropagation();
    gestureRef.current = null;
    setBubble(null);
    setSubWheel(null);
  };

  return (
    <>
      <div
        className="pop-scrubber-hit"
        data-pop-scrubber="true"
        role="slider"
        aria-label="艺人首字母快跳标尺"
        aria-valuemin={0}
        aria-valuemax={Math.max(0, groups.length - 1)}
        aria-valuenow={Math.max(
          0,
          groups.findIndex((g) => g.letter === activeLetter)
        )}
        aria-valuetext={activeLetter ?? groups[0].letter}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        onPointerCancel={handlePointerEnd}
      >
        <div className="pop-scrubber-pill pop-az-pill" ref={railRef}>
          {groups.map((group) => (
            <span
              key={group.letter}
              className={`pop-scrubber-tick pop-tabular ${
                group.letter === activeLetter ? "is-active" : ""
              }`}
            >
              {group.letter}
            </span>
          ))}
        </div>
      </div>

      {bubble && (
        <div
          className="pop-scrub-bubble"
          style={{ top: `${bubble.topPx}px` }}
          aria-hidden="true"
        >
          <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
            {bubble.hasMore && <ChevronLeft className="h-3.5 w-3.5 text-[#9CA4B6]" />}
            <span>{bubble.text}</span>
          </span>
        </div>
      )}

      {subWheel && (
        <div
          className="pop-sub-wheel"
          style={{ top: `${subWheel.topPx}px` }}
          aria-hidden="true"
        >
          <div className="pop-sub-wheel-head">
            <span className="pop-tabular">{subWheel.group.letter}</span>
            <span className="pop-tabular">{subWheel.group.artists.length} 位</span>
          </div>
          <div className="pop-sub-wheel-list">
            {subWheel.group.artists.map((artist, idx) => (
              <div
                key={artist.artist}
                className={`pop-sub-wheel-row ${
                  idx === subWheel.activeIdx ? "is-active" : ""
                }`}
              >
                <span className="truncate">{artist.artist}</span>
                <span className="pop-tabular text-[11px] text-[#7A8296] shrink-0">
                  {artist.count}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </>
  );
}
