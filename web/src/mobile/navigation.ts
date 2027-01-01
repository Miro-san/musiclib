import type { NavEntry, NavEntryType, NavigationState } from "./types";

export function createInitialNavState(): NavigationState {
  return { stack: [], nextNavId: 1 };
}

/**
 * Push a detail view onto the unified navigation stack with Pop-to-Existing
 * cycle prevention: if an entry with the same (type, id) already exists in the
 * stack, unwind back to that existing instance instead of creating a loop.
 */
export function navPush(
  state: NavigationState,
  type: NavEntryType,
  id: string,
  currentScrollY?: number
): { state: NavigationState; action: "pushed" | "popped-to-existing" | "noop"; top: NavEntry } {
  const existingIdx = state.stack.findIndex((e) => e.type === type && e.id === id);
  if (existingIdx !== -1) {
    if (existingIdx === state.stack.length - 1) {
      return { state, action: "noop", top: state.stack[existingIdx] };
    }
    const trimmed = state.stack.slice(0, existingIdx + 1);
    return {
      state: { ...state, stack: trimmed },
      action: "popped-to-existing",
      top: trimmed[trimmed.length - 1],
    };
  }

  const nextStack = state.stack.map((entry, idx) =>
    idx === state.stack.length - 1 && currentScrollY !== undefined
      ? { ...entry, scrollY: currentScrollY }
      : entry
  );
  const newEntry: NavEntry = { navId: state.nextNavId, type, id, scrollY: 0 };
  nextStack.push(newEntry);
  return {
    state: { stack: nextStack, nextNavId: state.nextNavId + 1 },
    action: "pushed",
    top: newEntry,
  };
}

/**
 * Replace the top entry (e.g., switching to a sibling recording or edition)
 * without growing stack depth. Still respects Pop-to-Existing if the target
 * already exists lower in the stack.
 */
export function navReplaceTop(
  state: NavigationState,
  type: NavEntryType,
  id: string
): NavigationState {
  if (state.stack.length === 0) {
    return navPush(state, type, id).state;
  }
  const existingIdx = state.stack.findIndex((e) => e.type === type && e.id === id);
  if (existingIdx !== -1) {
    return { ...state, stack: state.stack.slice(0, existingIdx + 1) };
  }
  const nextStack = state.stack.slice(0, -1);
  nextStack.push({ navId: state.nextNavId, type, id, scrollY: 0 });
  return { stack: nextStack, nextNavId: state.nextNavId + 1 };
}

export function navPop(state: NavigationState): NavigationState {
  if (state.stack.length === 0) return state;
  return { ...state, stack: state.stack.slice(0, -1) };
}

export function navClearAll(state: NavigationState): NavigationState {
  if (state.stack.length === 0) return state;
  return { ...state, stack: [] };
}

export function navTop(state: NavigationState): NavEntry | null {
  return state.stack.length > 0 ? state.stack[state.stack.length - 1] : null;
}

/**
 * Returns the clamped active slide indices to mount in an immersive horizontal
 * carousel (default radius=1 mounts at most 3 slides: current-1, current, current+1)
 * so 1,000+ albums/works never mount all DOM nodes at once.
 */
export function getWindowedIndices(current: number, total: number, radius = 1): number[] {
  if (total <= 0) return [];
  const safeCurrent = Math.max(0, Math.min(total - 1, Math.floor(current)));
  const start = Math.max(0, safeCurrent - radius);
  const end = Math.min(total - 1, safeCurrent + radius);
  const out: number[] = [];
  for (let i = start; i <= end; i++) {
    out.push(i);
  }
  return out;
}

export function formatCatalogueCode(
  system: string | null | undefined,
  number: string | null | undefined
): string {
  const s = (system ?? "").trim();
  const n = (number ?? "").trim();
  if (!s && !n) return "";
  if (!s) return n;
  if (!n) return s;
  return `${s} ${n}`;
}
