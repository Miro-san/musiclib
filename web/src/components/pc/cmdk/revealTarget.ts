import type { GalleryHall, PcViewRoute } from "../types.ts";

function escapeAttrValue(value: string): string {
  if (typeof CSS !== "undefined" && typeof CSS.escape === "function") {
    return CSS.escape(value);
  }
  return value.replace(/\\/g, "\\\\").replace(/"/g, '\\"');
}

export function buildCopyRevealSelector(copyId: string): string {
  return `.pc-detail-view [data-copy-id="${escapeAttrValue(copyId)}"]`;
}

export function resolveInitialDetailRevealSelector(params: {
  ready: boolean;
  alreadyTriggered: boolean;
  isCompactViewport: boolean;
  hall: GalleryHall;
  route: PcViewRoute;
}): string | null {
  if (
    !params.ready ||
    params.alreadyTriggered ||
    !params.isCompactViewport ||
    params.hall !== "record" ||
    params.route.type !== "detail" ||
    !params.route.highlightCopyId
  ) {
    return null;
  }
  return buildCopyRevealSelector(params.route.highlightCopyId);
}

function armStaleEnterGuard(target: HTMLElement): void {
  if (typeof target.addEventListener !== "function") return;
  const cleanup = () => {
    target.removeEventListener("keydown", onKeyDown);
    target.removeEventListener("keypress", onKeyPress);
    target.removeEventListener("keyup", onKeyUp);
    target.removeEventListener("pointerdown", cleanup);
    target.removeEventListener("mousedown", cleanup);
    target.removeEventListener("blur", cleanup);
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === "Enter" && event.repeat) {
      event.preventDefault();
      event.stopImmediatePropagation();
      return;
    }
    cleanup();
  };
  const onKeyPress = (event: KeyboardEvent) => {
    if (event.key === "Enter") {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  };
  const onKeyUp = (event: KeyboardEvent) => {
    if (event.key === "Enter") {
      cleanup();
    }
  };
  target.addEventListener("keydown", onKeyDown);
  target.addEventListener("keypress", onKeyPress);
  target.addEventListener("keyup", onKeyUp);
  target.addEventListener("pointerdown", cleanup);
  target.addEventListener("mousedown", cleanup);
  target.addEventListener("blur", cleanup);
}

// Defer focus past the Enter event. Consuming the request before the timer
// fires would run the effect cleanup and cancel its own scroll.
export function scheduleCmdkReveal(
  selector: string,
  onComplete: () => void,
  viewport: Window = window
): () => void {
  const timer = viewport.setTimeout(() => {
    const target = viewport.document.querySelector<HTMLElement>(selector);
    if (target) {
      const chrome = viewport.document.querySelector(".pc-chrome-l1");
      const chromeH = chrome?.getBoundingClientRect().height ?? 98;
      const top = viewport.scrollY + target.getBoundingClientRect().top - chromeH - 20;
      viewport.scrollTo({ top: Math.max(0, top), behavior: "instant" });
      armStaleEnterGuard(target);
      target.focus({ preventScroll: true });
    }
    onComplete();
  }, 0);
  return () => viewport.clearTimeout(timer);
}
