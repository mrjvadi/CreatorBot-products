import { useMemo, useState } from 'react'
import { api, type AuditEntry } from '../../api'
import { useT } from '@kit/i18n'
import { n, useLoad, when } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { Row, SearchBox } from '../../components/bits'

// The action names the server writes, in words.
const ACTION: Record<string, string> = {
  'panel.create': 'Panel added', 'panel.update': 'Panel changed', 'panel.delete': 'Panel deleted', 'stock.import': 'Configs pasted',
  'location.create': 'Location added', 'location.update': 'Location changed', 'location.delete': 'Location deleted',
  'category.create': 'Category added', 'category.update': 'Category changed', 'category.delete': 'Category deleted',
  'product.create': 'Product added', 'product.update': 'Product changed', 'product.delete': 'Product deleted',
  'user.block': 'User blocked or unblocked', 'wallet.adjust': 'Wallet changed by hand', 'payment.approve': 'Payment approved', 'payment.reject': 'Payment rejected',
  'settings.update': 'Settings changed', 'admin.add': 'Admin added', 'admin.change': 'Admin permissions changed', 'admin.remove': 'Admin removed',
}

const detail = (d: AuditEntry['detail']): string =>
  Object.entries(d ?? {})
    .map(([k, v]) => `${k}: ${Array.isArray(v) ? v.join(', ') : String(v)}`)
    .join(' · ')

export function AuditPage() {
  const { t } = useT()
  const [list, reload] = useLoad(() => api.audit(), [])
  const [query, setQuery] = useState('')
  const items = list.state === 'ok' ? list.data : []
  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return q ? items.filter((e) => [e.action, e.target, String(e.actor), t(ACTION[e.action] ?? e.action)].some((v) => v.toLowerCase().includes(q))) : items
  }, [items, query, t])
  return (
    <div className="page-stack">
      <PageHead title={t('Audit log')} sub={t('Every change to money, catalog and settings, with who made it. It can only grow.')} />
      <div className="toolbar">
        <SearchBox value={query} onChange={setQuery} placeholder={t('Search the log')} />
        <span className="total">{t('{n} entries', { n: n(shown.length) })}</span>
      </div>
      {list.state === 'loading' && <Skeleton rows={6} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && shown.length === 0 && <Empty title={t('Nothing in the log')} />}
      {shown.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {shown.map((e) => (
              <Row key={e.id} title={t(ACTION[e.action] ?? e.action)}
                meta={<><bdi dir="ltr">{e.target}</bdi><span>{t('By {id}', { id: e.actor })}</span><span>{when(e.at)}</span>{detail(e.detail) && <bdi dir="ltr" className="detail">{detail(e.detail)}</bdi>}</>} />
            ))}
          </div>
        </section>
      )}
    </div>
  )
}
