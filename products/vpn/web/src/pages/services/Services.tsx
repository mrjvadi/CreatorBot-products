import { useEffect, useMemo, useState } from 'react'
import { ChevronLeft, ChevronRight, Download, MessageSquare, Plus, Power, PowerOff, Timer, Trash2, Upload } from 'lucide-react'
import { api, type Action, type SvcQuery, type SvcSort, type SvcState } from '../../api'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { SearchBox } from '../../components/bits'
import { BulkDialog } from './BulkDialog'
import { ImportDialog } from './ImportDialog'
import { ServiceRows } from './ServiceRows'

const STATES: { key: SvcState; label: string }[] = [
  { key: '', label: 'All' },
  { key: 'active', label: 'Active' },
  { key: 'ending_soon', label: 'Ending soon' },
  { key: 'out_of_data', label: 'Out of data' },
  { key: 'expired', label: 'Expired' },
  { key: 'disabled', label: 'Disabled' },
  { key: 'online', label: 'Online now' },
  { key: 'never_connected', label: 'Never connected' },
]
const SORTS: { key: SvcSort; label: string }[] = [
  { key: 'newest', label: 'Newest first' },
  { key: 'oldest', label: 'Oldest first' },
  { key: 'expiry', label: 'Ends soonest' },
  { key: 'usage', label: 'Most used' },
  { key: 'name', label: 'Account name' },
  { key: 'seen', label: 'Last seen' },
]
const PER = 20

type Bulk = { action: Action; title: string } | null

export function ServicesPage() {
  const { t } = useT()
  const [q, setQ] = useState('')
  const [dq, setDq] = useState('')
  const [state, setState] = useState<SvcState>('')
  const [sort, setSort] = useState<SvcSort>('newest')
  const [panel, setPanel] = useState(0)
  const [page, setPage] = useState(1)
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const [allMatching, setAllMatching] = useState(false)
  const [bulk, setBulk] = useState<Bulk>(null)
  const [importing, setImporting] = useState(false)

  useEffect(() => {
    const id = setTimeout(() => setDq(q.trim()), 300)
    return () => clearTimeout(id)
  }, [q])
  const query: SvcQuery = { state, q: dq, sort, panel, page, per: PER }
  const [d, reload] = useLoad(() => api.services(query, true), [state, dq, sort, panel, page])
  // a different list is a different selection
  useEffect(() => { setPicked(new Set()); setAllMatching(false) }, [state, dq, panel])
  useEffect(() => { setPage(1) }, [state, dq, sort, panel])

  const data = d.state === 'ok' ? d.data : null
  const canOnline = useMemo(() => !data || data.panels.length === 0 || data.panels.some((p) => p.caps.online), [data])
  const pages = data ? Math.max(1, Math.ceil(data.total / data.per)) : 1
  const toggle = (id: number) => { setAllMatching(false); setPicked((cur) => { const x = new Set(cur); if (x.has(id)) x.delete(id); else x.add(id); return x }) }
  const items = data?.items ?? []
  const allOnPage = items.length > 0 && items.every((s) => picked.has(s.id))
  const count = allMatching ? Math.min(data?.total ?? 0, 500) : picked.size
  const selection = allMatching ? { match: { state, q: dq, panel } } : { ids: [...picked] }
  const open = (action: Action, title: string) => setBulk({ action, title })

  return (
    <div className="page-stack">
      <PageHead title={t('Services')} sub={t('Every config sold, with its usage and days left.')}>
        <a className="btn secondary" href={api.exportUrl({ state, q: dq, sort, panel })} download="services.csv"><Download /> {t('Export CSV')}</a>
        <button type="button" className="secondary" onClick={() => setImporting(true)}><Upload /> {t('Import')}</button>
      </PageHead>
      <div className="toolbar">
        <SearchBox value={q} onChange={setQ} placeholder={t('Search id, account, customer or note')} />
        <select aria-label={t('Sort')} value={sort} onChange={(e) => setSort(e.target.value as SvcSort)}>
          {SORTS.map((s) => <option key={s.key} value={s.key}>{t(s.label)}</option>)}
        </select>
        {data && data.panels.length > 1 && (
          <select aria-label={t('Panel')} value={panel} onChange={(e) => setPanel(Number(e.target.value))}>
            <option value={0}>{t('All panels')}</option>
            {data.panels.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        )}
        {data && <span className="total">{t('{n} services', { n: n(data.total) })}</span>}
      </div>
      <div className="chips" role="group" aria-label={t('State')}>
        {STATES.filter((s) => s.key !== 'online' || canOnline).map((s) => (
          <Chip key={s.key} pressed={state === s.key} onClick={() => setState(s.key)} count={data?.counts[s.key === '' ? 'all' : s.key]}>{t(s.label)}</Chip>
        ))}
      </div>

      {count > 0 && (
        <div className="bulk-bar" role="region" aria-label={t('Bulk actions')}>
          <div className="bulk-count">
            <b>{t('{n} selected', { n: n(count) })}</b>
            {!allMatching && data && data.total > items.length && allOnPage && (
              <button type="button" className="link" onClick={() => setAllMatching(true)}>{t('Select all {n} that match', { n: n(Math.min(data.total, 500)) })}</button>
            )}
            <button type="button" className="link" onClick={() => { setPicked(new Set()); setAllMatching(false) }}>{t('Clear')}</button>
          </div>
          <div className="bulk-actions">
            <button type="button" className="secondary" onClick={() => open({ type: 'enable' }, t('Enable'))}><Power /> {t('Enable')}</button>
            <button type="button" className="secondary" onClick={() => open({ type: 'disable' }, t('Disable'))}><PowerOff /> {t('Disable')}</button>
            <button type="button" className="secondary" onClick={() => open({ type: 'add_gb' }, t('Add volume'))}><Plus /> {t('Add GB')}</button>
            <button type="button" className="secondary" onClick={() => open({ type: 'add_days' }, t('Add days'))}><Timer /> {t('Add days')}</button>
            <button type="button" className="secondary" onClick={() => open({ type: 'message' }, t('Message customers'))}><MessageSquare /> {t('Message')}</button>
            <button type="button" className="danger outline" onClick={() => open({ type: 'delete' }, t('Delete services'))}><Trash2 /> {t('Delete')}</button>
          </div>
        </div>
      )}

      {d.state === 'error' && <Notice kind="error" retry={reload}>{t(d.error)}</Notice>}
      {d.state === 'loading' && !data && <Skeleton rows={6} />}
      {data && items.length === 0 && <Empty title={t('No service found')} />}
      {items.length > 0 && (
        <section className="card pad-0">
          <label className="pick-all">
            <input type="checkbox" checked={allOnPage} onChange={() => setPicked(allOnPage ? new Set() : new Set(items.map((s) => s.id)))} />
            <span>{t('Select this page')}</span>
          </label>
          <ServiceRows items={items} showUser selected={picked} onToggle={toggle} />
        </section>
      )}
      {data && pages > 1 && (
        <nav className="pager" aria-label={t('Pages')}>
          <button type="button" className="secondary" disabled={page <= 1} onClick={() => setPage(page - 1)}><ChevronRight className="flip-ltr" /> {t('Previous')}</button>
          <span className="num">{t('Page {a} of {b}', { a: n(page), b: n(pages) })}</span>
          <button type="button" className="secondary" disabled={page >= pages} onClick={() => setPage(page + 1)}>{t('Next')} <ChevronLeft className="flip-ltr" /></button>
        </nav>
      )}

      <BulkDialog bulk={bulk} selection={selection} count={count} onClose={() => setBulk(null)} onDone={() => { setBulk(null); setPicked(new Set()); setAllMatching(false); reload() }} />
      <ImportDialog open={importing} onClose={() => setImporting(false)} onDone={() => reload()} />
    </div>
  )
}
