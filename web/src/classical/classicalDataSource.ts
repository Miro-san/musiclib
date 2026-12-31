/**
 * Swappable Classical Hall data source interface (PR-F1 mock -> PR-F2 live HTTP API).
 */
import type {
  ClassicalComposerWorksResponse,
  ClassicalComposersResponse,
  ClassicalSearchIndexResponse,
  ClassicalWorkDetailResponse,
} from "./api-types.ts";
import type {
  ClassicalDatasetMode,
  ClassicalGoldbergScale,
} from "./classicalModel.ts";
import {
  buildMockSearchIndex,
  getMockComposerWorks,
  getMockComposers,
  getMockWorkDetail,
} from "./mockData.ts";

export interface ClassicalDataSource {
  readonly isMock: boolean;
  getComposers(): ClassicalComposersResponse;
  getComposerWorks(artistId: string): ClassicalComposerWorksResponse | null;
  getWorkDetail(workId: string): ClassicalWorkDetailResponse | null;
  getSearchIndex(): ClassicalSearchIndexResponse;
}

export function createMockClassicalDataSource(options: {
  dataset: ClassicalDatasetMode;
  scale: ClassicalGoldbergScale;
}): ClassicalDataSource {
  return {
    isMock: true,
    getComposers: () => getMockComposers(options.dataset, options.scale),
    getComposerWorks: (artistId: string) =>
      getMockComposerWorks(artistId, options.scale),
    getWorkDetail: (workId: string) => getMockWorkDetail(workId, options.scale),
    getSearchIndex: () => buildMockSearchIndex(options.dataset, options.scale),
  };
}
