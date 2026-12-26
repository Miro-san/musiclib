import { useEffect, useState } from 'react'
import {
  fetchCollection,
  fetchItem,
  type CollectionItemSummary,
  type CollectionListResponse,
  type ItemDetail,
  type KindFilter,
} from './api'
import { coverGradient, coverInitial, coverSeed } from './cover'
import { useRoute } from './router'

type Load<T> =
  | { status: 'loading' }
  | { status: 'ok'; data: T }
  | { status: 'error'; message: string }

const KIND_LABEL: Record<'physical' | 'digital', string> = {
  physical: '实体',
  digital: '数字',
}

const PRECISION_LABEL: Record<string, string> = {
  exact: '确切',
  circa: '约',
  decade: '年代',
  unknown: '未知',
}

const RESOLUTION_LABEL: Record<string, string> = {
  existing_confirmed: '已确认版本',
  existing_pending: '待确认版本',
  new_pending: '新建待确认版本',
}

const EVIDENCE_LABEL: Record<string, string> = {
  local_evidence_consistent: '本地证据一致',
  human_selected_candidate: '人工选择候选',
  human_selected_pending: '人工选择待确认版次',
  new_local_pending: '本地新建待确认',
}

function hasPendingBadge(status: string): boolean {
  return status === 'pending_confirmation'
}

function Cover({ releaseId, title }: { releaseId: string; title: string }) {
  return (
    <div
      className="cover"
      role="img"
      aria-label={`《${title}》占位封面`}
      style={{ background: coverGradient(coverSeed(releaseId, title)) }}
    >
      <span className="cover-initial" aria-hidden="true">
        {coverInitial(title)}
      </span>
    </div>
  )
}

function Badges({ kind, status }: { kind: 'physical' | 'digital'; status: string }) {
  return (
    <span className="badges">
      <span className={`badge badge-${kind}`}>{KIND_LABEL[kind]}</span>
      {hasPendingBadge(status) && <span className="badge badge-pending">待确认</span>}
    </span>
  )
}

function Card({ item, onOpen }: { item: CollectionItemSummary; onOpen: (to: string) => void }) {
  const { collection_item_id, kind, release } = item
  const href = `/items/${encodeURIComponent(collection_item_id)}`
  const artists = release.artist_credited_names.join(' / ')
  return (
    <article className="card">
      <a
        className="card-link"
        href={href}
        onClick={(e) => {
          e.preventDefault()
          onOpen(href)
        }}
      >
        <Cover releaseId={release.id} title={release.title} />
        <div className="card-body">
          <h2 className="card-title">{release.title}</h2>
          <p className="card-artists">{artists || '未知艺术家'}</p>
          <p className="card-meta">
            <span className="card-year">{release.release_year ?? '年份未知'}</span>
            <Badges kind={kind} status={release.status} />
          </p>
        </div>
      </a>
    </article>
  )
}

function ListView({ navigate }: { navigate: (to: string) => void }) {
  const [kind, setKind] = useState<KindFilter>('')
  const [state, setState] = useState<Load<CollectionListResponse>>({ status: 'loading' })
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    setState({ status: 'loading' })
    fetchCollection(kind, controller.signal)
      .then((data) => setState({ status: 'ok', data }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        setState({ status: 'error', message: err instanceof Error ? err.message : '加载失败' })
      })
    return () => controller.abort()
  }, [kind, reloadKey])

  const filters: { value: KindFilter; label: string }[] = [
    { value: '', label: '全部' },
    { value: 'physical', label: '实体' },
    { value: 'digital', label: '数字' },
  ]

  return (
    <section aria-labelledby="wall-title">
      <div className="list-head">
        <h1 id="wall-title" className="page-title">
          收藏墙
        </h1>
        {state.status === 'ok' && (
          <p className="counts" data-testid="counts">
            实体 {state.data.counts.physical} · 数字 {state.data.counts.digital} · 共 {state.data.counts.total} 张
          </p>
        )}
      </div>
      <div className="filters" role="group" aria-label="按类型筛选">
        {filters.map((f) => (
          <button
            key={f.value || 'all'}
            type="button"
            className={`filter${kind === f.value ? ' filter-active' : ''}`}
            aria-pressed={kind === f.value}
            onClick={() => setKind(f.value)}
          >
            {f.label}
          </button>
        ))}
      </div>

      {state.status === 'loading' && (
        <p className="state" role="status">
          加载中…
        </p>
      )}
      {state.status === 'error' && (
        <div className="state state-error" role="alert">
          <p>加载失败：{state.message}</p>
          <button type="button" className="retry" onClick={() => setReloadKey((k) => k + 1)}>
            重试
          </button>
        </div>
      )}
      {state.status === 'ok' && state.data.items.length === 0 && (
        <p className="state state-empty">还没有收藏唱片</p>
      )}
      {state.status === 'ok' && state.data.items.length > 0 && (
        <div className="grid" data-testid="collection-grid">
          {state.data.items.map((item) => (
            <Card key={item.collection_item_id} item={item} onOpen={navigate} />
          ))}
        </div>
      )}
    </section>
  )
}

function FactRow({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt>{label}</dt>
      <dd>{value}</dd>
    </>
  )
}

function formatPrice(cents: number, currency: string | null): string {
  const amount = (cents / 100).toFixed(2)
  return currency ? `${amount} ${currency}` : amount
}

function DetailView({ id, navigate }: { id: string; navigate: (to: string) => void }) {
  const [state, setState] = useState<Load<ItemDetail>>({ status: 'loading' })
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    setState({ status: 'loading' })
    fetchItem(id, controller.signal)
      .then((data) => setState({ status: 'ok', data }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        setState({ status: 'error', message: err instanceof Error ? err.message : '加载失败' })
      })
    return () => controller.abort()
  }, [id, reloadKey])

  const goBack = (e: React.MouseEvent<HTMLAnchorElement>) => {
    e.preventDefault()
    navigate('/')
  }

  return (
    <section aria-labelledby="detail-title">
      <a className="back" href="/" onClick={goBack}>
        ← 返回收藏墙
      </a>
      {state.status === 'loading' && (
        <p className="state" role="status">
          加载中…
        </p>
      )}
      {state.status === 'error' && (
        <div className="state state-error" role="alert">
          <p>{state.message}</p>
          <button type="button" className="retry" onClick={() => setReloadKey((k) => k + 1)}>
            重试
          </button>
        </div>
      )}
      {state.status === 'ok' && (
        <article className="detail">
          <div className="detail-cover">
            <Cover releaseId={state.data.release.id} title={state.data.release.title} />
          </div>
          <div className="detail-main">
            <h1 id="detail-title" className="detail-title">
              {state.data.release.title}
            </h1>
            <p className="detail-artists">
              {state.data.release.artist_credited_names.join(' / ') || '未知艺术家'}
            </p>
            <p className="detail-badges">
              <Badges kind={state.data.kind} status={state.data.release.status} />
            </p>

            <h2 className="section-title">发行信息</h2>
            <dl className="facts">
              <FactRow
                label="年份"
                value={
                  state.data.release.release_year === null
                    ? '年份未知'
                    : `${state.data.release.release_year}（${
                        PRECISION_LABEL[state.data.release.year_precision] ?? state.data.release.year_precision
                      }）`
                }
              />
              <FactRow label="厂牌" value={state.data.release.label ?? '—'} />
              <FactRow label="目录号" value={state.data.release.catalog_number ?? '—'} />
              <FactRow label="条码" value={state.data.release.barcode ?? '—'} />
              <FactRow label="国家 / 地区" value={state.data.release.country ?? '—'} />
              <FactRow label="格式" value={state.data.release.format ?? '—'} />
            </dl>

            <h2 className="section-title">收藏信息</h2>
            <dl className="facts">
              <FactRow label="类型" value={KIND_LABEL[state.data.kind]} />
              <FactRow label="品相" value={state.data.condition ?? '—'} />
              <FactRow label="箱位" value={state.data.shelf_location ?? '—'} />
              <FactRow label="获取日期" value={state.data.acquired_on ?? '—'} />
              <FactRow label="获取渠道" value={state.data.acquisition_channel ?? '—'} />
              <FactRow
                label="价格"
                value={
                  state.data.price_cents === null
                    ? '—'
                    : formatPrice(state.data.price_cents, state.data.currency)
                }
              />
              <FactRow label="备注" value={state.data.notes ?? '—'} />
              <FactRow
                label="同一版本收藏"
                value={`实体 ${state.data.release_counts.physical} · 数字 ${state.data.release_counts.digital}`}
              />
            </dl>

            {state.data.audit_summary && (
              <>
                <h2 className="section-title">最近认领决策</h2>
                <dl className="facts">
                  <FactRow
                    label="版次处理"
                    value={
                      RESOLUTION_LABEL[state.data.audit_summary.release_resolution] ??
                      state.data.audit_summary.release_resolution
                    }
                  />
                  <FactRow
                    label="证据级别"
                    value={
                      EVIDENCE_LABEL[state.data.audit_summary.edition_evidence_level] ??
                      state.data.audit_summary.edition_evidence_level
                    }
                  />
                  <FactRow label="决定时间" value={state.data.audit_summary.decided_at} />
                  <FactRow
                    label="年份不一致"
                    value={state.data.audit_summary.year_mismatch_overridden ? '已确认覆盖' : '未覆盖'}
                  />
                </dl>
              </>
            )}

            <p className="detail-ids">收藏项 ID：{state.data.collection_item_id}</p>
          </div>
        </article>
      )}
    </section>
  )
}

export default function App() {
  const { route, navigate } = useRoute()
  return (
    <div className="app">
      <header className="topbar">
        <a
          className="brand"
          href="/"
          onClick={(e) => {
            e.preventDefault()
            navigate('/')
          }}
        >
          <span className="brand-mark" aria-hidden="true">
            ●
          </span>
          我的唱片馆
        </a>
        <span className="brand-sub">MusicLib · 只读</span>
      </header>
      <main className="main">
        {route.name === 'detail' ? (
          <DetailView id={route.id} navigate={navigate} />
        ) : (
          <ListView navigate={navigate} />
        )}
      </main>
    </div>
  )
}
