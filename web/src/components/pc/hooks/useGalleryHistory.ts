import { useCallback, useEffect, useRef, useState } from "react";
import type {
  GalleryHall,
  GalleryHistoryEntry,
  PcViewRoute,
} from "../types.ts";
import {
  applyPopStateToken,
  createInitialHistoryState,
  formatBackButtonLabel,
  parsePcQuery,
  pushHistoryEntry,
  serializePcQuery,
  type GalleryHistoryState,
  type GallerySnapshotInput,
} from "./galleryHistoryCore.ts";

const HISTORY_MARKER_KEY = "__musiclibPcHistory";

type WindowHistoryPayload = {
  [HISTORY_MARKER_KEY]: {
    token: string;
    hall: GalleryHall;
  };
};

function readHistoryToken(rawState: unknown): string | null {
  if (!rawState || typeof rawState !== "object") return null;
  const payload = (rawState as Partial<WindowHistoryPayload>)[
    HISTORY_MARKER_KEY
  ];
  return payload && typeof payload.token === "string" ? payload.token : null;
}

function makeHistoryPayload(token: string, hall: GalleryHall): WindowHistoryPayload {
  return {
    [HISTORY_MARKER_KEY]: { token, hall },
  };
}

export type PendingHistoryRestore = {
  scrollY: number;
  focusSelector: string | null;
  nonce: number;
};

export type GalleryNavigateOptions =
  | string
  | {
      label?: string;
      focusSelector?: string | null;
    };

/**
 * Coordinates PC Gallery's `hall`-aware history stack with browser History API
 * (`pushState` / `replaceState` / `popstate`) using query-string URLs under `/pc`.
 *
 * Contract:
 *   - L1 Back calls `window.history.back()` when the session has pushed entries,
 *     keeping browser Back/Forward cursor and in-app stack strictly synchronized.
 *   - Deep-linked entry URLs with empty backStack gracefully replaceState to `/pc`.
 *   - Restored scroll/focus is emitted as `pendingRestore` so the caller applies
 *     it AFTER React commits the restored route/filters/320-card DOM.
 */
export function useGalleryHistory(params: {
  getCurrentSnapshot: () => GallerySnapshotInput;
  onRestoreEntry: (entry: GalleryHistoryEntry) => void;
}) {
  const tokenSeqRef = useRef(1);
  const restoreSeqRef = useRef(1);
  const getSnapshotRef = useRef(params.getCurrentSnapshot);
  const onRestoreRef = useRef(params.onRestoreEntry);
  getSnapshotRef.current = params.getCurrentSnapshot;
  onRestoreRef.current = params.onRestoreEntry;

  const [pendingRestore, setPendingRestore] =
    useState<PendingHistoryRestore | null>(null);

  const [historyState, setHistoryState] = useState<GalleryHistoryState>(() => {
    const initial =
      typeof window !== "undefined"
        ? parsePcQuery(window.location.search)
        : { hall: "record" as GalleryHall, route: { type: "wall" as const } };
    return createInitialHistoryState(initial.hall, initial.route, "pc-0");
  });

  const stateRef = useRef(historyState);
  stateRef.current = historyState;

  // Tag the initial browser entry once so popping back to it matches token "pc-0".
  useEffect(() => {
    if (typeof window === "undefined") return;
    const existingToken = readHistoryToken(window.history.state);
    if (!existingToken) {
      const qs = serializePcQuery(stateRef.current.hall, stateRef.current.route);
      window.history.replaceState(
        makeHistoryPayload(stateRef.current.currentToken, stateRef.current.hall),
        "",
        `/pc${qs}`
      );
    }
  }, []);

  // Reconcile browser Back / Forward against our in-memory stacks.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const handlePopState = (event: PopStateEvent) => {
      if (!window.location.pathname.startsWith("/pc")) return;
      const incomingToken = readHistoryToken(event.state);
      const fallback = parsePcQuery(window.location.search);
      const currentSnapshot = getSnapshotRef.current();
      const { state: nextState, restored } = applyPopStateToken(
        stateRef.current,
        incomingToken,
        fallback.hall,
        fallback.route,
        currentSnapshot
      );
      stateRef.current = nextState;
      setHistoryState(nextState);

      if (restored) {
        onRestoreRef.current(restored);
        setPendingRestore({
          scrollY: restored.scrollY,
          focusSelector: restored.focusSelector,
          nonce: restoreSeqRef.current++,
        });
      }
    };

    window.addEventListener("popstate", handlePopState);
    return () => window.removeEventListener("popstate", handlePopState);
  }, []);

  const navigate = useCallback(
    (
      nextHall: GalleryHall,
      nextRoute: PcViewRoute,
      options?: GalleryNavigateOptions
    ) => {
      const snap = getSnapshotRef.current();
      const labelOverride =
        typeof options === "string" ? options : options?.label;
      const focusOverride =
        typeof options === "object" &&
        options !== null &&
        "focusSelector" in options
          ? options.focusSelector
          : undefined;
      const finalSnap: GallerySnapshotInput = {
        ...snap,
        ...(labelOverride ? { label: labelOverride } : {}),
        ...(focusOverride !== undefined
          ? { focusSelector: focusOverride }
          : {}),
      };
      const nextToken = `pc-${tokenSeqRef.current++}`;
      const nextState = pushHistoryEntry(
        stateRef.current,
        nextHall,
        nextRoute,
        nextToken,
        finalSnap
      );
      stateRef.current = nextState;
      setHistoryState(nextState);
      setPendingRestore(null);

      if (typeof window !== "undefined") {
        const qs = serializePcQuery(nextHall, nextRoute);
        window.history.pushState(
          makeHistoryPayload(nextToken, nextHall),
          "",
          `/pc${qs}`
        );
        window.scrollTo({ top: 0, behavior: "instant" });
      }
    },
    []
  );

  const goBack = useCallback(() => {
    if (typeof window === "undefined") return;
    if (stateRef.current.backStack.length > 0) {
      window.history.back();
      return;
    }
    // Deep-linked directly into a query subview with empty in-session stack.
    const cur = stateRef.current;
    if (cur.hall !== "record" || cur.route.type !== "wall") {
      const nextToken = `pc-${tokenSeqRef.current++}`;
      const resetState = createInitialHistoryState(
        "record",
        { type: "wall" },
        nextToken
      );
      stateRef.current = resetState;
      setHistoryState(resetState);
      window.history.replaceState(
        makeHistoryPayload(nextToken, "record"),
        "",
        "/pc"
      );
      window.scrollTo({ top: 0, behavior: "instant" });
    }
  }, []);

  const topBackEntry =
    historyState.backStack.length > 0
      ? historyState.backStack[historyState.backStack.length - 1]
      : null;

  const isSubRoute =
    historyState.hall !== "record" || historyState.route.type !== "wall";

  const backButtonLabel = topBackEntry
    ? formatBackButtonLabel(topBackEntry)
    : isSubRoute
      ? "← 返回唱片墙"
      : null;

  const clearPendingRestore = useCallback(() => {
    setPendingRestore(null);
  }, []);

  return {
    hall: historyState.hall,
    route: historyState.route,
    backStack: historyState.backStack,
    canGoBack: topBackEntry !== null || isSubRoute,
    backButtonLabel,
    pendingRestore,
    clearPendingRestore,
    navigate,
    goBack,
  };
}
