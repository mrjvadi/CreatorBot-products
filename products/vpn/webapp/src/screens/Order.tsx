// One order from payment to result. It follows the order while the server may
// still change it on its own.

import { useEffect, useState } from 'react'
import { useResource } from '@kit/miniapp/resource'
import type { Order } from '../api'
import { Loaded, Title } from '../components/Page'
import { OrderResult } from '../components/OrderResult'
import { OrderSummary } from '../components/OrderSummary'
import { Pay } from '../components/Pay'
import { useApp } from '../context'
import { useT } from '../i18n'
import { isMoving, isUnpaid, orderState } from '../lib/order'
import { useFollow } from '../lib/useFollow'

export function OrderScreen({ id }: { id: string }) {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(() => api.order(id), [id])
  return (
    <>
      <Title>{res.data && !isUnpaid(orderState(res.data.order)) ? t('order.title') : t('pay.title')}</Title>
      <Loaded res={res} skeleton={[150, 56, 160]}>
        {(d) => <Content order={d.order} onChange={(order) => res.set({ order })} />}
      </Loaded>
    </>
  )
}

function Content({ order, onChange }: { order: Order; onChange: (o: Order) => void }) {
  const { api } = useApp()
  const state = orderState(order)
  // Set after Telegram's invoice or a gateway page: the money may arrive without a click here.
  const [awaiting, setAwaiting] = useState(false)
  const refresh = () => api.order(String(order.id)).then((r) => onChange(r.order))
  useFollow(isMoving(state) || (awaiting && state === 'pay'), refresh)
  useEffect(() => {
    if (state !== 'pay') setAwaiting(false)
  }, [state])
  return (
    <div className="m-stack">
      {isUnpaid(state) ? (
        <>
          <OrderSummary order={order} />
          <Pay order={order} rejected={state === 'rejected'} awaiting={awaiting} onAwait={() => setAwaiting(true)} onChange={onChange} refresh={() => void refresh().catch(() => undefined)} />
        </>
      ) : (
        <>
          <OrderResult order={order} state={state} />
          <OrderSummary order={order} />
        </>
      )}
    </div>
  )
}
