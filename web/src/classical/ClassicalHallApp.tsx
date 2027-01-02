import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { DataSourceMode } from "../types/collection";
import type { PcViewRoute } from "../components/pc/types.ts";
import type {
  ClassicalComposerWorksResponse,
  ClassicalComposersResponse,
  ClassicalWorkDetailResponse,
} from "./api-types.ts";
import type { ClassicalDataSource } from "./classicalDataSource.ts";
import {
  ClassicalHttpError,
  fetchClassicalComposerWorks,
  fetchClassicalComposers,
  fetchClassicalWorkDetail,
} from "./classicalLiveApi.ts";
import { ClassicalComposerView } from "./ClassicalComposerView.tsx";
import { ClassicalHomeView } from "./ClassicalHomeView.tsx";
import { ClassicalWorkView } from "./ClassicalWorkView.tsx";

export interface ClassicalHallAppProps {
  route: PcViewRoute;
  dataSource: ClassicalDataSource;
  mode?: DataSourceMode;
  onOpenComposer: (artistId: string, focusSelector?: string) => void;
  onOpenWork: (
    workId: string,
    options?: {
      focusSelector?: string;
      expandRecordingId?: string;
      highlightReleaseId?: string;
    }
  ) => void;
}

type LiveState<T> = {
  key: string;
  loading: boolean;
  data: T | null;
  error: string | null;
};

/**
 * Orchestrates Classical Hall P1 / P2 / P3 views inside the shared V4.0 shell.
 * Supports both synchronous mock `ClassicalDataSource` (`mode="synthetic"`)
 * and async read-only live API fetching (`mode="live"`) with race protection,
 * keeping all three presentation views untouched.
 */
export function ClassicalHallApp({
  route,
  dataSource,
  mode = "synthetic",
  onOpenComposer,
  onOpenWork,
}: ClassicalHallAppProps) {
  const isLive = mode === "live";
  const [reloadNonce, setReloadNonce] = useState(0);
  const reqSeqRef = useRef(0);

  const routeKey =
    route.type === "classical-composer"
      ? `composer:${route.artistId}`
      : route.type === "classical-work"
        ? `work:${route.workId}`
        : "home";

  const [liveComposers, setLiveComposers] = useState<
    LiveState<ClassicalComposersResponse>
  >({ key: "", loading: false, data: null, error: null });
  const [liveComposerWorks, setLiveComposerWorks] = useState<
    LiveState<ClassicalComposerWorksResponse>
  >({ key: "", loading: false, data: null, error: null });
  const [liveWorkDetail, setLiveWorkDetail] = useState<
    LiveState<ClassicalWorkDetailResponse>
  >({ key: "", loading: false, data: null, error: null });

  const retryLive = useCallback(() => {
    setReloadNonce((n) => n + 1);
  }, []);

  useEffect(() => {
    if (!isLive) return;
    const seq = ++reqSeqRef.current;
    const controller = new AbortController();

    if (route.type === "classical-composer") {
      setLiveComposerWorks({
        key: routeKey,
        loading: true,
        data: null,
        error: null,
      });
      fetchClassicalComposerWorks(route.artistId, controller.signal)
        .then((res) => {
          if (reqSeqRef.current !== seq) return;
          setLiveComposerWorks({
            key: routeKey,
            loading: false,
            data: res,
            error: null,
          });
        })
        .catch((err: unknown) => {
          if (reqSeqRef.current !== seq || controller.signal.aborted) return;
          const msg =
            err instanceof ClassicalHttpError && err.status === 404
              ? "未找到该作曲家"
              : err instanceof Error
                ? err.message
                : "加载失败";
          setLiveComposerWorks({
            key: routeKey,
            loading: false,
            data: null,
            error: msg,
          });
        });
    } else if (route.type === "classical-work") {
      setLiveWorkDetail({
        key: routeKey,
        loading: true,
        data: null,
        error: null,
      });
      fetchClassicalWorkDetail(route.workId, controller.signal)
        .then((res) => {
          if (reqSeqRef.current !== seq) return;
          setLiveWorkDetail({
            key: routeKey,
            loading: false,
            data: res,
            error: null,
          });
        })
        .catch((err: unknown) => {
          if (reqSeqRef.current !== seq || controller.signal.aborted) return;
          const msg =
            err instanceof ClassicalHttpError && err.status === 404
              ? "未找到该古典作品"
              : err instanceof Error
                ? err.message
                : "加载失败";
          setLiveWorkDetail({
            key: routeKey,
            loading: false,
            data: null,
            error: msg,
          });
        });
    } else {
      setLiveComposers({
        key: routeKey,
        loading: true,
        data: null,
        error: null,
      });
      fetchClassicalComposers(controller.signal)
        .then((res) => {
          if (reqSeqRef.current !== seq) return;
          setLiveComposers({
            key: routeKey,
            loading: false,
            data: res,
            error: null,
          });
        })
        .catch((err: unknown) => {
          if (reqSeqRef.current !== seq || controller.signal.aborted) return;
          setLiveComposers({
            key: routeKey,
            loading: false,
            data: null,
            error: err instanceof Error ? err.message : "加载失败",
          });
        });
    }

    return () => {
      controller.abort();
    };
  }, [isLive, route, routeKey, reloadNonce]);

  const mockComposersData = useMemo(
    () => (isLive ? null : dataSource.getComposers()),
    [isLive, dataSource]
  );

  const mockComposerWorksData = useMemo(() => {
    if (isLive || route.type !== "classical-composer") return null;
    return dataSource.getComposerWorks(route.artistId);
  }, [isLive, dataSource, route]);

  const mockWorkDetailData = useMemo(() => {
    if (isLive || route.type !== "classical-work") return null;
    return dataSource.getWorkDetail(route.workId);
  }, [isLive, dataSource, route]);

  const renderLiveStatus = (loading: boolean, error: string | null) => {
    if (loading) {
      return (
        <div className="ch-stage" style={{ padding: "48px 24px" }}>
          <p className="pc-meta-mono" aria-live="polite">
            正在载入古典馆…
          </p>
        </div>
      );
    }
    if (error !== null) {
      return (
        <div className="ch-stage" style={{ padding: "48px 24px" }} role="alert">
          <p>古典馆加载失败</p>
          <p className="pc-meta-mono">{error}</p>
          <button type="button" className="pc-btn-secondary" onClick={retryLive}>
            重试
          </button>
        </div>
      );
    }
    return null;
  };

  const activeBody = (() => {
    if (route.type === "classical-composer") {
      if (isLive) {
        const ready =
          liveComposerWorks.key === routeKey && !liveComposerWorks.loading;
        const status = renderLiveStatus(
          !ready,
          ready ? liveComposerWorks.error : null
        );
        if (status) return status;
      }
      return (
        <ClassicalComposerView
          data={isLive ? liveComposerWorks.data : mockComposerWorksData}
          isMock={!isLive && dataSource.isMock}
          onOpenWork={(workId, focusSelector) =>
            onOpenWork(workId, { focusSelector })
          }
        />
      );
    }

    if (route.type === "classical-work") {
      if (isLive) {
        const ready =
          liveWorkDetail.key === routeKey && !liveWorkDetail.loading;
        const status = renderLiveStatus(
          !ready,
          ready ? liveWorkDetail.error : null
        );
        if (status) return status;
      }
      return (
        <ClassicalWorkView
          data={isLive ? liveWorkDetail.data : mockWorkDetailData}
          isMock={!isLive && dataSource.isMock}
          initialExpandRecordingId={route.expandRecordingId}
          highlightReleaseId={route.highlightReleaseId}
          highlightNonce={route.highlightNonce}
          onOpenComposer={(artistId) => onOpenComposer(artistId)}
        />
      );
    }

    if (isLive) {
      const ready = liveComposers.key === routeKey && !liveComposers.loading;
      const status = renderLiveStatus(!ready, ready ? liveComposers.error : null);
      if (status) return status;
      if (!liveComposers.data) return null;
      return (
        <ClassicalHomeView
          data={liveComposers.data}
          isMock={false}
          onOpenComposer={(artistId, focusSelector) =>
            onOpenComposer(artistId, focusSelector)
          }
          onOpenWork={(workId, focusSelector) =>
            onOpenWork(workId, { focusSelector })
          }
        />
      );
    }

    return (
      <ClassicalHomeView
        data={mockComposersData!}
        isMock={dataSource.isMock}
        onOpenComposer={(artistId, focusSelector) =>
          onOpenComposer(artistId, focusSelector)
        }
        onOpenWork={(workId, focusSelector) =>
          onOpenWork(workId, { focusSelector })
        }
      />
    );
  })();

  return (
    <>
      <div className="ch-ambient-layer" aria-hidden="true">
        <div className="ch-ambient-orb ch-ambient-orb--1" />
        <div className="ch-ambient-orb ch-ambient-orb--2" />
      </div>
      {activeBody}
    </>
  );
}
