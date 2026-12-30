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
      target.focus({ preventScroll: true });
    }
    onComplete();
  }, 0);
  return () => viewport.clearTimeout(timer);
}
