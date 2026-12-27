import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'
import type { CollectionItemSummary, CollectionListResponse } from './api'

// 45 件合成收藏：25 实体 + 20 数字，按固定顺序返回（稳定排序）。
function makeItems(): CollectionItemSummary[] {
  const items: CollectionItemSummary[] = []
  for (let i = 1; i <= 45; i++) {
    const kind: 'physical' | 'digital' = i <= 25 ? 'physical' : 'digital'
    const id = `ci_${String(i).padStart(3, '0')}`
    items.push({
      collection_item_id: id,
      kind,
      acquisition_channel: null,
      acquired_on: null,
      created_at: `2026-12-26T10:${String(i).padStart(2, '0')}:00Z`,
      release: {
        id: `r${i}`,
        title: `专辑 ${i}`,
        release_year: 2000 + (i % 20),
        year_precision: 'exact',
        status: i === 45 ? 'pending_confirmation' : 'confirmed',
        artist_credited_names: ['合成歌手'],
      },
      cover: { placeholder: true },
    })
  }
  return items
}

const allItems = makeItems()

type Handler = (url: URL) => CollectionListResponse

function servePages(url: URL, items: CollectionItemSummary[] = allItems): CollectionListResponse {
  const page = Number(url.searchParams.get('page') ?? '1')
  const size = Number(url.searchParams.get('page_size') ?? '20')
  const kind = url.searchParams.get('kind') ?? ''
  const filtered = kind ? items.filter((i) => i.kind === kind) : items
  const start = (page - 1) * size
  const slice = filtered.slice(start, start + size)
  const total = filtered.length
  return {
    items: slice,
    page: {
      number: page,
      size,
      total_items: total,
      total_pages: total === 0 ? 0 : Math.ceil(total / size),
    },
    counts: {
      physical: items.filter((i) => i.kind === 'physical').length,
      digital: items.filter((i) => i.kind === 'digital').length,
      total: items.length,
    },
  }
}

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as unknown as Response
}

function mockListFetch(handler?: Handler) {
  const fn = vi.fn(async (input: RequestInfo | URL) => {
    const raw =
      typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
    const url = new URL(raw, 'http://127.0.0.1')
    if (handler) return jsonResponse(handler(url))
    return jsonResponse(servePages(url))
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function gridIds(): string[] {
  const grid = screen.getByTestId('collection-grid')
  const cards = within(grid).getAllByRole('link')
  return cards.map((c) => c.getAttribute('href')!.replace('/items/', ''))
}

beforeEach(() => {
  window.history.replaceState({}, '', '/')
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('收藏墙分页 / 加载更多', () => {
  it('首屏只加载第一页 20 件，并明确显示已显示数与总数', async () => {
    const fetchMock = mockListFetch()
    render(<App />)

    await screen.findByText('专辑 1')
    expect(gridIds()).toHaveLength(20)
    expect(gridIds()[0]).toBe('ci_001')
    expect(gridIds()[19]).toBe('ci_020')
    expect(screen.getByTestId('shown-count').textContent).toBe('已显示 20 / 共 45 张')
    expect(screen.getByRole('button', { name: '加载更多（还有 25 张）' })).toBeTruthy()
    expect(screen.getByTestId('counts').textContent).toBe('实体 25 · 数字 20 · 共 45 张')

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(String(fetchMock.mock.calls[0][0])).toBe('/api/v1/collection?page=1&page_size=20')
  })

  it('连续加载到末页：顺序稳定、无重复无漏项，末页按钮消失', async () => {
    const fetchMock = mockListFetch()
    render(<App />)
    await screen.findByText('专辑 1')

    fireEvent.click(screen.getByRole('button', { name: '加载更多（还有 25 张）' }))
    await waitFor(() => expect(gridIds()).toHaveLength(40))
    expect(screen.getByTestId('shown-count').textContent).toBe('已显示 40 / 共 45 张')
    const moreButton = screen.getByRole('button', { name: '加载更多（还有 5 张）' })

    fireEvent.click(moreButton)
    await waitFor(() => expect(gridIds()).toHaveLength(45))

    const ids = gridIds()
    const expected = allItems.map((i) => i.collection_item_id)
    expect(ids).toEqual(expected)
    expect(new Set(ids).size).toBe(45)
    expect(screen.queryByTestId('load-more')).toBeNull()
    expect(screen.getByTestId('shown-all').textContent).toBe('已显示全部 45 张')
    expect(screen.getByTestId('counts').textContent).toBe('实体 25 · 数字 20 · 共 45 张')

    const urls = fetchMock.mock.calls.map((c) => String(c[0]))
    expect(urls).toEqual([
      '/api/v1/collection?page=1&page_size=20',
      '/api/v1/collection?page=2&page_size=20',
      '/api/v1/collection?page=3&page_size=20',
    ])
  })

  it('筛选切换后分页重置到第 1 页，不混入旧筛选结果', async () => {
    const fetchMock = mockListFetch()
    render(<App />)
    await screen.findByText('专辑 1')

    fireEvent.click(screen.getByRole('button', { name: '加载更多（还有 25 张）' }))
    await waitFor(() => expect(gridIds()).toHaveLength(40))

    fireEvent.click(screen.getByRole('button', { name: '数字' }))
    await waitFor(() => expect(gridIds()).toHaveLength(20))
    // 数字类 20 件正好一页：首屏即全部，无加载更多按钮。
    expect(gridIds()[0]).toBe('ci_026')
    expect(gridIds()[19]).toBe('ci_045')
    expect(screen.queryByTestId('load-more')).toBeNull()
    expect(screen.getByTestId('counts').textContent).toBe('实体 25 · 数字 20 · 共 45 张')
    expect(window.location.pathname).toBe('/')

    const lastUrl = String(fetchMock.mock.calls[fetchMock.mock.calls.length - 1][0])
    expect(lastUrl).toBe('/api/v1/collection?page=1&page_size=20&kind=digital')
  })

  it('筛选结果超过一页时，筛选后的“加载更多”只在该筛选内继续翻页', async () => {
    mockListFetch()
    render(<App />)
    await screen.findByText('专辑 1')

    fireEvent.click(screen.getByRole('button', { name: '实体' }))
    await waitFor(() => expect(screen.getByRole('button', { name: '加载更多（还有 5 张）' })).toBeTruthy())
    expect(gridIds()).toHaveLength(20)

    fireEvent.click(screen.getByRole('button', { name: '加载更多（还有 5 张）' }))
    await waitFor(() => expect(gridIds()).toHaveLength(25))
    expect(gridIds()[0]).toBe('ci_001')
    expect(gridIds()[24]).toBe('ci_025')
    expect(gridIds().every((id) => id >= 'ci_001' && id <= 'ci_025')).toBe(true)
    expect(screen.getByTestId('shown-all').textContent).toBe('已显示全部 25 张')
  })

  it('下一页请求失败时保留已加载卡片，可重试且不重复', async () => {
    let failOnce = true
    mockListFetch((url) => {
      if (url.searchParams.get('page') === '2' && failOnce) {
        failOnce = false
        throw Object.assign(new Error('network down'), {})
      }
      return servePages(url)
    })
    render(<App />)
    await screen.findByText('专辑 1')

    fireEvent.click(screen.getByRole('button', { name: '加载更多（还有 25 张）' }))
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toBe('加载失败：网络错误，请稍后重试')
    // 已加载的 20 件仍在，不会清空已看到的内容。
    expect(gridIds()).toHaveLength(20)
    expect(screen.getByTestId('shown-count').textContent).toBe('已显示 20 / 共 45 张')

    fireEvent.click(screen.getByRole('button', { name: '重试加载' }))
    await waitFor(() => expect(gridIds()).toHaveLength(40))
    expect(screen.queryByRole('alert')).toBeNull()
    expect(new Set(gridIds()).size).toBe(40)
    expect(gridIds()[20]).toBe('ci_021')
  })

  it('服务端下一页返回重复项时去重，不出现重复卡片', async () => {
    mockListFetch((url) => {
      const base = servePages(url)
      if (url.searchParams.get('page') === '2') {
        // 故意把第 1 页最后一件重复塞进第 2 页。
        return { ...base, items: [allItems[19], ...base.items] }
      }
      return base
    })
    render(<App />)
    await screen.findByText('专辑 1')

    fireEvent.click(screen.getByRole('button', { name: '加载更多（还有 25 张）' }))
    await waitFor(() => expect(gridIds()).toHaveLength(40))
    const ids = gridIds()
    expect(new Set(ids).size).toBe(40)
    expect(ids.filter((id) => id === 'ci_020')).toHaveLength(1)
    expect(ids[20]).toBe('ci_021')
  })
})
