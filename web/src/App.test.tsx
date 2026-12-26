import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'
import type { CollectionListResponse, ItemDetail } from './api'

const listFixture: CollectionListResponse = {
  items: [
    {
      collection_item_id: 'ci_1',
      kind: 'physical',
      acquisition_channel: '二手店',
      acquired_on: '2026-12-01',
      created_at: '2026-12-26T10:00:00Z',
      release: {
        id: 'r1',
        title: '再想想',
        release_year: 2020,
        year_precision: 'exact',
        status: 'confirmed',
        artist_credited_names: ['歌手甲', '歌手乙'],
      },
      cover: { placeholder: true },
    },
    {
      collection_item_id: 'ci_2',
      kind: 'digital',
      acquisition_channel: null,
      acquired_on: null,
      created_at: '2026-12-26T11:00:00Z',
      release: {
        id: 'r2',
        title: '待确认专辑',
        release_year: null,
        year_precision: 'unknown',
        status: 'pending_confirmation',
        artist_credited_names: ['歌手甲'],
      },
      cover: { placeholder: true },
    },
  ],
  page: { number: 1, size: 20, total_items: 2, total_pages: 1 },
  counts: { physical: 1, digital: 1, total: 2 },
}

const detailFixture: ItemDetail = {
  collection_item_id: 'ci_1',
  kind: 'physical',
  acquisition_channel: '二手店',
  acquired_on: '2026-12-01',
  price_cents: 12800,
  currency: 'CNY',
  condition: 'VG+',
  shelf_location: '箱子A',
  notes: '首版',
  created_at: '2026-12-26T10:00:00Z',
  updated_at: '2026-12-26T10:00:00Z',
  release: {
    id: 'r1',
    title: '再想想',
    release_year: 2020,
    year_precision: 'exact',
    status: 'confirmed',
    artist_credited_names: ['歌手甲', '歌手乙'],
    label: '独立厂牌',
    catalog_number: 'CAT-001',
    barcode: '690000000001',
    country: 'CN',
    format: 'CD',
  },
  release_counts: { physical: 2, digital: 0 },
  audit_summary: {
    release_resolution: 'existing_confirmed',
    edition_evidence_level: 'local_evidence_consistent',
    decided_at: '2026-12-26T00:00:00Z',
    year_mismatch_overridden: true,
  },
  cover: { placeholder: true },
}

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as unknown as Response
}

type Handler = (url: string) => Response

function mockFetch(handler: Handler) {
  const fn = vi.fn(async (input: RequestInfo | URL) => {
    const url =
      typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
    return handler(url)
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

beforeEach(() => {
  window.history.replaceState({}, '', '/')
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('收藏墙列表', () => {
  it('显示卡片、数量、待确认徽标与占位封面', async () => {
    const fetchMock = mockFetch(() => jsonResponse(listFixture))
    render(<App />)

    expect(await screen.findByText('再想想')).toBeTruthy()
    expect(screen.getByText('待确认专辑')).toBeTruthy()

    expect(screen.getByTestId('counts').textContent).toBe('实体 1 · 数字 1 · 共 2 张')

    const grid = screen.getByTestId('collection-grid')
    const cards = within(grid).getAllByRole('link')
    expect(cards).toHaveLength(2)
    expect(cards[0].getAttribute('href')).toBe('/items/ci_1')
    expect(cards[1].getAttribute('href')).toBe('/items/ci_2')

    // 占位封面按 release 种子生成，无图片请求。
    expect(screen.getByRole('img', { name: '《再想想》占位封面' })).toBeTruthy()
    expect(screen.getByRole('img', { name: '《待确认专辑》占位封面' })).toBeTruthy()

    // pending 徽标只在待确认卡上出现。
    const pendingBadges = screen.getAllByText('待确认')
    expect(pendingBadges).toHaveLength(1)
    expect(within(cards[1]).getByText('待确认')).toBeTruthy()

    // 默认请求：无 kind、page=1、page_size=20。
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(String(fetchMock.mock.calls[0][0])).toBe('/api/v1/collection?page=1&page_size=20')
  })

  it('按类型筛选时带上 kind 参数并只显示对应卡片', async () => {
    const fetchMock = mockFetch((url) => {
      if (url.includes('kind=digital')) {
        return jsonResponse({
          ...listFixture,
          items: listFixture.items.filter((i) => i.kind === 'digital'),
          page: { ...listFixture.page, total_items: 1 },
        })
      }
      return jsonResponse(listFixture)
    })
    render(<App />)
    await screen.findByText('再想想')

    const digitalButton = screen.getByRole('button', { name: '数字' })
    fireEvent.click(digitalButton)

    await waitFor(() => {
      expect(screen.queryByText('再想想')).toBeNull()
    })
    expect(screen.getByText('待确认专辑')).toBeTruthy()
    expect(digitalButton.getAttribute('aria-pressed')).toBe('true')
    expect(screen.getByRole('button', { name: '全部' }).getAttribute('aria-pressed')).toBe('false')

    const urls = fetchMock.mock.calls.map((c) => String(c[0]))
    expect(urls).toContain('/api/v1/collection?page=1&page_size=20&kind=digital')
  })

  it('空收藏时显示空状态', async () => {
    mockFetch(() =>
      jsonResponse({
        items: [],
        page: { number: 1, size: 20, total_items: 0, total_pages: 0 },
        counts: { physical: 0, digital: 0, total: 0 },
      }),
    )
    render(<App />)
    expect(await screen.findByText('还没有收藏唱片')).toBeTruthy()
    expect(screen.getByTestId('counts').textContent).toBe('实体 0 · 数字 0 · 共 0 张')
  })

  it('请求失败时显示错误并可重试', async () => {
    let calls = 0
    mockFetch(() => {
      calls++
      if (calls === 1) {
        return jsonResponse({ error: { code: 'INTERNAL', message: '服务器内部错误' } }, 500)
      }
      return jsonResponse(listFixture)
    })
    render(<App />)

    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain('加载失败：服务器内部错误')

    fireEvent.click(screen.getByRole('button', { name: '重试' }))
    expect(await screen.findByText('再想想')).toBeTruthy()
    expect(calls).toBe(2)
  })
})

describe('详情页', () => {
  it('打开详情显示发行信息、收藏信息、认领决策摘要并可返回', async () => {
    window.history.replaceState({}, '', '/items/ci_1')
    mockFetch((url) => {
      if (url === '/api/v1/collection/ci_1') return jsonResponse(detailFixture)
      if (url.startsWith('/api/v1/collection?')) return jsonResponse(listFixture)
      return jsonResponse({ error: { code: 'NOT_FOUND', message: '接口不存在' } }, 404)
    })
    render(<App />)

    const heading = await screen.findByRole('heading', { name: '再想想', level: 1 })
    expect(heading).toBeTruthy()
    expect(screen.getByText('歌手甲 / 歌手乙')).toBeTruthy()
    expect(screen.getByText('独立厂牌')).toBeTruthy()
    expect(screen.getByText('CAT-001')).toBeTruthy()
    expect(screen.getByText('2020（确切）')).toBeTruthy()
    expect(screen.getByText('首版')).toBeTruthy()
    expect(screen.getByText('箱子A')).toBeTruthy()
    expect(screen.getByText('128.00 CNY')).toBeTruthy()
    expect(screen.getByText('实体 2 · 数字 0')).toBeTruthy()
    expect(screen.getByText('已确认版本')).toBeTruthy()
    expect(screen.getByText('本地证据一致')).toBeTruthy()
    expect(screen.getByText('已确认覆盖')).toBeTruthy()
    expect(screen.getByText('收藏项 ID：ci_1')).toBeTruthy()

    const back = screen.getByRole('link', { name: '← 返回收藏墙' })
    fireEvent.click(back)
    expect(await screen.findByRole('heading', { name: '收藏墙' })).toBeTruthy()
    expect(window.location.pathname).toBe('/')
  })

  it('详情 404 时显示错误信息', async () => {
    window.history.replaceState({}, '', '/items/ci_missing')
    mockFetch(() =>
      jsonResponse({ error: { code: 'NOT_FOUND', message: 'gallery: not found: 找不到收藏项 ci_missing' } }, 404),
    )
    render(<App />)
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain('找不到收藏项')
  })
})
