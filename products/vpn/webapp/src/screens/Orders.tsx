import { useState } from 'react'
import { ReceiptText } from 'lucide-react'
import { useAction, useResource } from '@kit/miniapp/resource'
import { Alert, Button, Message } from '@kit/miniapp/ui'
import type { Order } from '../api'
import { OrderRow } from '../components/OrderRow'
import { Loaded, Title } from '../components/Page'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'

export function Orders() {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(() => api.orders(0), [])
  return (
    <>
      <Title>{t('orders.title')}</Title>
      <Loaded res={res} skeleton={[64, 64, 64]}>
        {(page) => <List first={page.orders} firstNext={page.next_before} />}
      </Loaded>
    </>
  )
}

function List({ first, firstNext }: { first: Order[]; firstNext: number }) {
  const { api } = useApp()
  const { t } = useT()
  const text = useErrorText()
  const [orders, setOrders] = useState(first)
  const [next, setNext] = useState(firstNext)
  const more = useAction(async () => {
    const page = await api.orders(next)
    setOrders((o) => [...o, ...page.orders])
    setNext(page.next_before)
  })
  if (orders.length === 0) return <Message icon={ReceiptText} title={t('orders.none')}><p>{t('orders.none_text')}</p></Message>
  return (
    <div className="m-stack">
      <div className="m-card m-list">{orders.map((o) => <OrderRow key={o.id} order={o} />)}</div>
      {more.error && <Alert>{text(more.error)}</Alert>}
      {next > 0 && <Button variant="quiet" wide busy={more.pending} onClick={() => void more.run()}>{t('more')}</Button>}
    </div>
  )
}
