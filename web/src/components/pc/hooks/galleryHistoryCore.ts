import type {
  GalleryHall,
  GalleryHistoryEntry,
  PcPreFilterSnapshot,
  PcScopeFilters,
  PcSortMode,
  PcViewRoute,
} from "../types.ts";

export const HISTORY_MARKER_KEY = "__musiclibPcHistory";

export type WindowHistoryPayload = {
  [HISTORY_MARKER_KEY]: {
    token: string;
    hall: GalleryHall;
  };
};

export function createHistorySessionPrefix(): string {
  const rand =
    typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
      ? crypto.randomUUID().slice(0, 8)
      : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
  return `pc-${rand}`;
}

export function makeHistoryToken(sessionPrefix: string, seq: number): string {
  return `${sessionPrefix}-${seq}`;
}

export function readHistoryToken(rawState: unknown): string | null {
  if (!rawState || typeof rawState !== "object") return null;
  const payload = (rawState as Partial<WindowHistoryPayload>)[
    HISTORY_MARKER_KEY
  ];
  return payload && typeof payload.token === "string" ? payload.token : null;
}

export function makeHistoryPayload(
  token: string,
  hall: GalleryHall
): WindowHistoryPayload {
  return {
    [HISTORY_MARKER_KEY]: { token, hall },
  };
}

export function syncInitialBrowserHistoryEntry(
  win: {
    location: { search: string };
    history: {
      replaceState: (
        data: unknown,
        unused: string,
        url?: string | URL | null
      ) => void;
    };
  },
  state: Pick<GalleryHistoryState, "currentToken" | "hall" | "route">
): void {
  const qs = win.location.search || serializePcQuery(state.hall, state.route);
  win.history.replaceState(
    makeHistoryPayload(state.currentToken, state.hall),
    "",
    `/pc${qs}`
  );
}

export type GalleryHistoryState = {
  currentToken: string;
  hall: GalleryHall;
  route: PcViewRoute;
  /** Earlier entries before currentToken (stack top is immediate back destination). */
  backStack: GalleryHistoryEntry[];
  /** Forward entries popped via back button / popstate (stack top is immediate forward destination). */
  forwardStack: GalleryHistoryEntry[];
};

export type GallerySnapshotInput = {
  label: string;
  scrollY: number;
  selectedAlbumId: string | null;
  highlightedCopyId: string | null;
  sort: PcSortMode;
  filters: PcScopeFilters;
  preFilterSnapshot: PcPreFilterSnapshot | null;
  focusSelector: string | null;
};

export const EMPTY_SCOPE_FILTERS: PcScopeFilters = {
  media: [],
  decade: null,
};

function cloneRoute(route: PcViewRoute): PcViewRoute {
  return { ...route };
}

function cloneFilters(filters: PcScopeFilters): PcScopeFilters {
  return {
    media: [...filters.media],
    decade: filters.decade,
  };
}

function cloneEntry(entry: GalleryHistoryEntry): GalleryHistoryEntry {
  return {
    ...entry,
    route: cloneRoute(entry.route),
    filters: cloneFilters(entry.filters),
    preFilterSnapshot: entry.preFilterSnapshot
      ? { ...entry.preFilterSnapshot }
      : null,
  };
}

/**
 * Serialize PC Gallery hall + subview into URL query params ONLY.
 * Avoids putting dotted artist/label names (e.g. "B.B. King", "Warner Bros.")
 * in the final URL path segment, where Go's SPA fallback treats extensions as 404.
 */
export function serializePcQuery(hall: GalleryHall, route: PcViewRoute): string {
  const params = new URLSearchParams();
  if (hall === "classical") {
    params.set("hall", "classical");
    if (route.type === "classical-composer") {
      params.set("view", "composer");
      params.set("artist", route.artistId);
    } else if (route.type === "classical-work") {
      params.set("view", "work");
      params.set("work", route.workId);
    }
    const s = params.toString();
    return s ? `?${s}` : "";
  }

  if (route.type === "artist") {
    params.set("view", "artist");
    if (route.artistId) params.set("id", route.artistId);
    if (route.name) params.set("name", route.name);
  } else if (route.type === "label") {
    params.set("view", "label");
    params.set("name", route.name);
  } else if (route.type === "detail") {
    params.set("view", "detail");
    params.set("album", route.albumId);
    if (route.highlightCopyId) params.set("copy", route.highlightCopyId);
  }

  const s = params.toString();
  return s ? `?${s}` : "";
}

export function parsePcQuery(search: string): {
  hall: GalleryHall;
  route: PcViewRoute;
} {
  const raw = search.startsWith("?") ? search.slice(1) : search;
  const params = new URLSearchParams(raw);
  const hallParam = params.get("hall");
  if (hallParam === "classical") {
    const view = params.get("view");
    if (view === "composer") {
      const artistId = params.get("artist") || "";
      if (artistId) {
        return {
          hall: "classical",
          route: { type: "classical-composer", artistId },
        };
      }
    } else if (view === "work") {
      const workId = params.get("work") || "";
      if (workId) {
        return {
          hall: "classical",
          route: { type: "classical-work", workId },
        };
      }
    }
    return { hall: "classical", route: { type: "wall" } };
  }

  const view = params.get("view");
  if (view === "artist") {
    const id = params.get("id") || undefined;
    const name = params.get("name") || "";
    if (id || name) {
      return {
        hall: "record",
        route: { type: "artist", artistId: id, name: name || id || "" },
      };
    }
  } else if (view === "label") {
    const name = params.get("name") || "";
    if (name) {
      return { hall: "record", route: { type: "label", name } };
    }
  } else if (view === "detail") {
    const albumId = params.get("album") || "";
    if (albumId) {
      const copyId = params.get("copy") || undefined;
      return {
        hall: "record",
        route: { type: "detail", albumId, highlightCopyId: copyId },
      };
    }
  }

  return { hall: "record", route: { type: "wall" } };
}

export function createInitialHistoryState(
  hall: GalleryHall,
  route: PcViewRoute,
  token = "pc-0"
): GalleryHistoryState {
  return {
    currentToken: token,
    hall,
    route: cloneRoute(route),
    backStack: [],
    forwardStack: [],
  };
}

export function pushHistoryEntry(
  state: GalleryHistoryState,
  nextHall: GalleryHall,
  nextRoute: PcViewRoute,
  nextToken: string,
  snapshot: GallerySnapshotInput
): GalleryHistoryState {
  const entry: GalleryHistoryEntry = {
    token: state.currentToken,
    hall: state.hall,
    label: snapshot.label,
    route: cloneRoute(state.route),
    scrollY: snapshot.scrollY,
    selectedAlbumId: snapshot.selectedAlbumId,
    highlightedCopyId: snapshot.highlightedCopyId,
    sort: snapshot.sort,
    filters: cloneFilters(snapshot.filters),
    preFilterSnapshot: snapshot.preFilterSnapshot
      ? { ...snapshot.preFilterSnapshot }
      : null,
    focusSelector: snapshot.focusSelector,
  };

  return {
    currentToken: nextToken,
    hall: nextHall,
    route: cloneRoute(nextRoute),
    backStack: [...state.backStack, entry],
    forwardStack: [],
  };
}

export function popHistoryBack(
  state: GalleryHistoryState,
  currentSnapshot: GallerySnapshotInput
): {
  state: GalleryHistoryState;
  restored: GalleryHistoryEntry | null;
} {
  if (state.backStack.length === 0) {
    return { state, restored: null };
  }
  const target = state.backStack[state.backStack.length - 1];
  const currentAsForward: GalleryHistoryEntry = {
    token: state.currentToken,
    hall: state.hall,
    label: currentSnapshot.label,
    route: cloneRoute(state.route),
    scrollY: currentSnapshot.scrollY,
    selectedAlbumId: currentSnapshot.selectedAlbumId,
    highlightedCopyId: currentSnapshot.highlightedCopyId,
    sort: currentSnapshot.sort,
    filters: cloneFilters(currentSnapshot.filters),
    preFilterSnapshot: currentSnapshot.preFilterSnapshot
      ? { ...currentSnapshot.preFilterSnapshot }
      : null,
    focusSelector: currentSnapshot.focusSelector,
  };

  return {
    state: {
      currentToken: target.token,
      hall: target.hall,
      route: cloneRoute(target.route),
      backStack: state.backStack.slice(0, -1),
      forwardStack: [...state.forwardStack, currentAsForward],
    },
    restored: cloneEntry(target),
  };
}

export function popHistoryForward(
  state: GalleryHistoryState,
  currentSnapshot: GallerySnapshotInput
): {
  state: GalleryHistoryState;
  restored: GalleryHistoryEntry | null;
} {
  if (state.forwardStack.length === 0) {
    return { state, restored: null };
  }
  const target = state.forwardStack[state.forwardStack.length - 1];
  const currentAsBack: GalleryHistoryEntry = {
    token: state.currentToken,
    hall: state.hall,
    label: currentSnapshot.label,
    route: cloneRoute(state.route),
    scrollY: currentSnapshot.scrollY,
    selectedAlbumId: currentSnapshot.selectedAlbumId,
    highlightedCopyId: currentSnapshot.highlightedCopyId,
    sort: currentSnapshot.sort,
    filters: cloneFilters(currentSnapshot.filters),
    preFilterSnapshot: currentSnapshot.preFilterSnapshot
      ? { ...currentSnapshot.preFilterSnapshot }
      : null,
    focusSelector: currentSnapshot.focusSelector,
  };

  return {
    state: {
      currentToken: target.token,
      hall: target.hall,
      route: cloneRoute(target.route),
      backStack: [...state.backStack, currentAsBack],
      forwardStack: state.forwardStack.slice(0, -1),
    },
    restored: cloneEntry(target),
  };
}

/**
 * Reconcile a browser `popstate` event against our in-memory back/forward stacks.
 * Only the first hop leaves the live page. Later hops leave the entry just
 * restored, including its own filters, scroll position and focus.
 * Falls back cleanly to parsing the URL if the token is unknown (e.g. external entry).
 */
export function applyPopStateToken(
  state: GalleryHistoryState,
  incomingToken: string | null | undefined,
  fallbackHall: GalleryHall,
  fallbackRoute: PcViewRoute,
  currentSnapshot: GallerySnapshotInput
): {
  state: GalleryHistoryState;
  restored: GalleryHistoryEntry | null;
} {
  if (incomingToken && incomingToken === state.currentToken) {
    return { state, restored: null };
  }

  if (incomingToken) {
    const backIdx = state.backStack.findIndex((e) => e.token === incomingToken);
    if (backIdx >= 0) {
      let cur = state;
      let restored: GalleryHistoryEntry | null = null;
      const steps = state.backStack.length - backIdx;
      for (let i = 0; i < steps; i++) {
        const res = popHistoryBack(cur, restored ?? currentSnapshot);
        cur = res.state;
        restored = res.restored;
      }
      return { state: cur, restored };
    }

    const fwdIdx = state.forwardStack.findIndex(
      (e) => e.token === incomingToken
    );
    if (fwdIdx >= 0) {
      let cur = state;
      let restored: GalleryHistoryEntry | null = null;
      const steps = state.forwardStack.length - fwdIdx;
      for (let i = 0; i < steps; i++) {
        const res = popHistoryForward(cur, restored ?? currentSnapshot);
        cur = res.state;
        restored = res.restored;
      }
      return { state: cur, restored };
    }
  }

  return {
    state: createInitialHistoryState(
      fallbackHall,
      fallbackRoute,
      incomingToken || state.currentToken
    ),
    restored: null,
  };
}

export function formatBackButtonLabel(entry: GalleryHistoryEntry): string {
  const raw = entry.label.trim() || "唱片墙";
  const sep = /^[A-Za-z0-9]/.test(raw) ? " " : "";
  return `← 返回${sep}${raw}`;
}
