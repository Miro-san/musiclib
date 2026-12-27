export type KindFilter = '' | 'physical' | 'digital'

export interface ReleaseSummary {
  id: string
  title: string
  release_year: number | null
  year_precision: string
  status: string
  artist_credited_names: string[]
}

export interface ReleaseDetail extends ReleaseSummary {
  label: string | null
  catalog_number: string | null
  barcode: string | null
  country: string | null
  format: string | null
}

export interface Cover {
  placeholder: boolean
}

export interface CollectionItemSummary {
  collection_item_id: string
  kind: 'physical' | 'digital'
  acquisition_channel: string | null
  acquired_on: string | null
  created_at: string
  release: ReleaseSummary
  cover: Cover
}

export interface PageInfo {
  number: number
  size: number
  total_items: number
  total_pages: number
}

export interface Counts {
  physical: number
  digital: number
  total: number
}

export interface CollectionListResponse {
  items: CollectionItemSummary[]
  page: PageInfo
  counts: Counts
}

export interface ReleaseCounts {
  physical: number
  digital: number
}

export interface AuditSummary {
  release_resolution: string
  edition_evidence_level: string
  decided_at: string
  year_mismatch_overridden: boolean
}

export interface ItemDetail {
  collection_item_id: string
  kind: 'physical' | 'digital'
  acquisition_channel: string | null
  acquired_on: string | null
  price_cents: number | null
  currency: string | null
  condition: string | null
  shelf_location: string | null
  notes: string | null
  created_at: string
  updated_at: string
  release: ReleaseDetail
  release_counts: ReleaseCounts
  audit_summary?: AuditSummary
  cover: Cover
}

export class ApiError extends Error {
  status: number
  code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(url, { signal, headers: { Accept: 'application/json' } })
  if (!res.ok) {
    let code = 'HTTP_ERROR'
    let message = `请求失败（${res.status}）`
    try {
      const body = (await res.json()) as { error?: { code?: string; message?: string } }
      if (body.error?.code) code = body.error.code
      if (body.error?.message) message = body.error.message
    } catch {
      // keep the fallback message when the error body is not JSON
    }
    throw new ApiError(res.status, code, message)
  }
  return (await res.json()) as T
}

export const PAGE_SIZE = 20

export function fetchCollection(
  kind: KindFilter,
  page = 1,
  signal?: AbortSignal,
): Promise<CollectionListResponse> {
  const params = new URLSearchParams({ page: String(page), page_size: String(PAGE_SIZE) })
  if (kind) params.set('kind', kind)
  return getJSON<CollectionListResponse>(`/api/v1/collection?${params.toString()}`, signal)
}

export function fetchItem(id: string, signal?: AbortSignal): Promise<ItemDetail> {
  return getJSON<ItemDetail>(`/api/v1/collection/${encodeURIComponent(id)}`, signal)
}
