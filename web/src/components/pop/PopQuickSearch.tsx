import { useEffect, useRef } from "react";
import { Search, X } from "lucide-react";

export type PopQuickSearchProps = {
  open: boolean;
  query: string;
  resultCount: number;
  onOpenToggle: () => void;
  onQueryChange: (value: string) => void;
  onCloseAndClear: () => void;
};

/**
 * 顶部隐身快搜胶囊：
 * 平时仅保留顶部极细短杠（notch），下拉或轻点后才滑出单行玻璃搜索胶囊。
 */
export function PopQuickSearch({
  open,
  query,
  resultCount,
  onOpenToggle,
  onQueryChange,
  onCloseAndClear,
}: PopQuickSearchProps) {
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const raf = window.requestAnimationFrame(() => {
      inputRef.current?.focus({ preventScroll: true });
    });
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        onCloseAndClear();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.cancelAnimationFrame(raf);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [open, onCloseAndClear]);

  return (
    <>
      <button
        type="button"
        className="pop-search-notch-hit"
        aria-label="打开快速搜索"
        aria-expanded={open}
        onClick={onOpenToggle}
      >
        <span className="pop-search-notch-bar" aria-hidden="true" />
      </button>

      <div
        className={`pop-quick-search ${open ? "is-open" : ""}`}
        aria-hidden={!open}
      >
        <Search className="h-4 w-4 shrink-0 text-[#7A8296]" aria-hidden="true" />
        <input
          ref={inputRef}
          type="search"
          value={query}
          tabIndex={open ? 0 : -1}
          onChange={(e) => onQueryChange(e.target.value)}
          placeholder="速找艺人或专辑"
          aria-label="快速搜索艺人或专辑"
          autoComplete="off"
          className="pop-quick-search-input"
        />
        {query.trim().length > 0 && (
          <span className="pop-tabular shrink-0 text-[11px] text-[#9CA4B6]">
            {resultCount}
          </span>
        )}
        <button
          type="button"
          tabIndex={open ? 0 : -1}
          className="pop-quick-search-close"
          aria-label="清空并关闭搜索"
          onClick={onCloseAndClear}
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>
    </>
  );
}
