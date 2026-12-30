import { useCallback, useEffect, useRef, useState } from "react";
import type {
  GalleryHall,
  GalleryHistoryEntry,
  PcViewRoute,
} from "../types.ts";
import {
  applyPopStateToken,
  createHistorySessionPrefix,
  createInitialHistoryState,
  formatBackButtonLabel,
  makeHistoryPayload,
  makeHistoryToken,
  parsePcQuery,
  pushHistoryEntry,
  readHistoryToken,
  serializePcQuery,
  syncInitialBrowserHistoryEntry,
  type GalleryHistoryState,
  type GallerySnapshotInput,
} from "./galleryHistoryCore.ts";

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
  const sessionPrefixRef = useRef<string | null>(null);
  if (sessionPrefixRef.current === null) {
    sessionPrefixRef.current = createHistorySessionPrefix();
  }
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
    return createInitialHistoryState(
      initial.hall,
      initial.route,
      makeHistoryToken(sessionPrefixRef.current!, 0)
    );
  });

  const stateRef = useRef(historyState);
  stateRef.current = historyState;

  // Always tag the initial browser entry with this page load's unique token,
  // overwriting any stale token left by a pre-reload session while keeping the URL query.
  useEffect(() => {
    if (typeof window === "undefined") return;
    syncInitialBrowserHistoryEntry(window, stateRef.current);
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
      const nextToken = makeHistoryToken(
        sessionPrefixRef.current!,
        tokenSeqRef.current++
      );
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
      const nextToken = makeHistoryToken(
        sessionPrefixRef.current!,
        tokenSeqRef.current++
      );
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

  const replaceDetailWithWall = useCallback(() => {
    if (typeof window === "undefined") return;
    const cur = stateRef.current;
    if (cur.hall !== "record" || cur.route.type !== "detail") return;
    const nextToken = makeHistoryToken(
      sessionPrefixRef.current!,
      tokenSeqRef.current++
    );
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
  }, []);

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
    replaceDetailWithWall,
  };
}
