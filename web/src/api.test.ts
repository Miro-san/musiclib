import { describe, expect, it, vi } from 'vitest'
import { ApiError, fetchCollection, fetchItem } from './api'

function mockFetchOnce(body: unknown, status = 200) {
  const fn = vi.fn(async () => ({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  })) as unknown as typeof fetch
  vi.stubGlobal('fetch', fn)
  return fn
}

describe('API 客户端', () => {
  it('fetchCollection 构造同源 URL 并带 kind', async () => {
    const fn = mockFetchOnce({ items: [], page: { number: 1, size: 20, total_items: 0, total_pages: 0 }, counts: { physical: 0, digital: 0, total: 0 } })
    await fetchCollection('physical')
    expect(String((fn as unknown as { mock: { calls: unknown[][] } }).mock.calls[0][0])).toBe(
      '/api/v1/collection?page=1&page_size=20&kind=physical',
    )
    await fetchCollection('')
    expect(String((fn as unknown as { mock: { calls: unknown[][] } }).mock.calls[1][0])).toBe(
      '/api/v1/collection?page=1&page_size=20',
    )
    await fetchCollection('digital', 3)
    expect(String((fn as unknown as { mock: { calls: unknown[][] } }).mock.calls[2][0])).toBe(
      '/api/v1/collection?page=3&page_size=20&kind=digital',
    )
  })

  it('fetchItem 编码 id 并返回详情', async () => {
    const fn = mockFetchOnce({ collection_item_id: 'ci_1' })
    const data = await fetchItem('ci_1')
    expect((data as unknown as { collection_item_id: string }).collection_item_id).toBe('ci_1')
    expect(String((fn as unknown as { mock: { calls: unknown[][] } }).mock.calls[0][0])).toBe(
      '/api/v1/collection/ci_1',
    )
  })

  it('非 2xx 时解析错误体并抛出 ApiError', async () => {
    mockFetchOnce({ error: { code: 'INVALID_ARGUMENT', message: 'page 必须为正整数' } }, 400)
    let caught: unknown
    try {
      await fetchCollection('')
    } catch (err) {
      caught = err
    }
    expect(caught).toBeInstanceOf(ApiError)
    const apiErr = caught as ApiError
    expect(apiErr.status).toBe(400)
    expect(apiErr.code).toBe('INVALID_ARGUMENT')
    expect(apiErr.message).toBe('page 必须为正整数')
  })

  it('错误体不是 JSON 时给出通用提示', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => ({
        ok: false,
        status: 500,
        json: async () => {
          throw new Error('not json')
        },
      })),
    )
    await expect(fetchItem('ci_1')).rejects.toMatchObject({ status: 500, code: 'HTTP_ERROR' })
  })
})
