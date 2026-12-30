import { useState } from 'react'
import { api, type Order } from '../../api'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { LoadMore } from '../../components/bits'
import { sales } from '../../salesApi'
import { usePaged } from '../../lib/paged'
import { OrderRow } from './OrderRow'

const FILTERS = ['', 'pending', 'paid', 'fulfilled', 'failed', 'refunded', 'cancelled']
const LABEL: Record<string, string> = { '': 'All', pending: 'Waiting', paid: 'Paid', fulfilled: 'Done', failed: 'Failed', refunded: 'Refunded', cancelled: 'Cancelled' }

export function OrdersPage() {
  const { t } = useT()
  const [status, setStatus] = useState('')
  const list = usePaged((cursor) => api.orders(status, cursor), [status])
  const [queue] = useLoad(sales.orderQueue, [])
  const waiting: Order[] = status === '' && queue.state === 'ok' ? queue.data : []
  const rest = list.items.filter((o) => !waiting.some((w) => w.id === o.id))
  return (
    <div className="page-stack">
      <PageHead title={t('Orders')} />
      <div className="chips" role="group" aria-label={t('State')}>
        {FILTERS.map((f) => <Chip key={f} pressed={status === f} onClick={() => setStatus(f)}>{t(LABEL[f] ?? f)}</Chip>)}
      </div>
      {waiting.length > 0 && (
        <section className="card pad-0 queue" aria-label={t('Waiting for action')}>
          <div className="card-head pad"><h2>{t('Waiting for action')} <span className="badge">{n(waiting.length)}</span></h2></div>
          <div className="list">{waiting.map((o) => <OrderRow key={o.id} o={o} waiting />)}</div>
        </section>
      )}
      {list.error && <Notice kind="error" retry={list.reload}>{t(list.error)}</Notice>}
      {list.loading && list.items.length === 0 && <Skeleton rows={6} />}
      {!list.loading && !list.error && list.items.length === 0 && <Empty title={t('No order found')} />}
      {rest.length > 0 && (
        <section className="card pad-0">
          {waiting.length > 0 && <div className="card-head pad"><h2>{t('Other orders')}</h2></div>}
          <div className="list">{rest.map((o) => <OrderRow key={o.id} o={o} />)}</div>
        </section>
      )}
      <LoadMore more={list.more} loading={list.loading} onClick={list.loadMore} />
    </div>
  )
}
