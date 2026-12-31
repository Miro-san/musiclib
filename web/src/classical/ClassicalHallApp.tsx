import { useMemo } from "react";
import type { PcViewRoute } from "../components/pc/types.ts";
import type { ClassicalDataSource } from "./classicalDataSource.ts";
import { ClassicalComposerView } from "./ClassicalComposerView.tsx";
import { ClassicalHomeView } from "./ClassicalHomeView.tsx";
import { ClassicalWorkView } from "./ClassicalWorkView.tsx";

export interface ClassicalHallAppProps {
  route: PcViewRoute;
  dataSource: ClassicalDataSource;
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

/**
 * Orchestrates Classical Hall P1 / P2 / P3 views inside the shared V4.0 shell.
 * Driven solely by the swappable `ClassicalDataSource` interface so PR-F2 can
 * switch to live HTTP endpoints without modifying any view component.
 */
export function ClassicalHallApp({
  route,
  dataSource,
  onOpenComposer,
  onOpenWork,
}: ClassicalHallAppProps) {
  const composersData = useMemo(() => dataSource.getComposers(), [dataSource]);

  const composerWorksData = useMemo(() => {
    if (route.type !== "classical-composer") return null;
    return dataSource.getComposerWorks(route.artistId);
  }, [dataSource, route]);

  const workDetailData = useMemo(() => {
    if (route.type !== "classical-work") return null;
    return dataSource.getWorkDetail(route.workId);
  }, [dataSource, route]);

  return (
    <>
      <div className="ch-ambient-layer" aria-hidden="true">
        <div className="ch-ambient-orb ch-ambient-orb--1" />
        <div className="ch-ambient-orb ch-ambient-orb--2" />
      </div>

      {route.type === "classical-composer" ? (
        <ClassicalComposerView
          data={composerWorksData}
          isMock={dataSource.isMock}
          onOpenWork={(workId, focusSelector) =>
            onOpenWork(workId, { focusSelector })
          }
        />
      ) : route.type === "classical-work" ? (
        <ClassicalWorkView
          data={workDetailData}
          isMock={dataSource.isMock}
          initialExpandRecordingId={route.expandRecordingId}
          highlightReleaseId={route.highlightReleaseId}
          highlightNonce={route.highlightNonce}
          onOpenComposer={(artistId) => onOpenComposer(artistId)}
        />
      ) : (
        <ClassicalHomeView
          data={composersData}
          isMock={dataSource.isMock}
          onOpenComposer={(artistId, focusSelector) =>
            onOpenComposer(artistId, focusSelector)
          }
          onOpenWork={(workId, focusSelector) =>
            onOpenWork(workId, { focusSelector })
          }
        />
      )}
    </>
  );
}
