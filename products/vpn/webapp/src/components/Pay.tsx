// Choosing how to pay, and acting on what the server answers.

import { useState } from 'react'
import { Plus } from 'lucide-react'
import { useAction } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { haptic, openInvoice, openLink } from '@kit/miniapp/telegram'
import { Alert, Button } from '@kit/miniapp/ui'
import type { Address, Card, Order, PayResult } from '../api'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { CancelOrder } from './CancelOrder'
import { CardPayment } from './CardPayment'
import { Choices } from './Choices'
import { Discount } from './Discount'
import { ActionBar } from './Page'
import { AddressPayment, CheckPaid } from './ProviderPayment'

type Props = { order: Order; rejected: boolean; awaiting: boolean; onAwait: () => void; onChange: (o: Order) => void; /** Reads the order again after a failed write. */ refresh: () => void }

export function Pay({ order, rejected, awaiting, onAwait, onChange, refresh }: Props) {
  const { cards } = useApp()
  const { t } = useT()
  const [card, setCard] = useState<Card | null>(() => (rejected ? null : (cards.get(order.id) ?? null)))
  const keepCard = (c: Card | null) => {
    if (c) cards.set(order.id, c)
    else cards.delete(order.id)
    setCard(c)
  }

  const [address, setAddress] = useState<Address | null>(null)
  // a gateway's payment still open can be asked about
  const open = order.payment
  const provider = open && open.status === 'pending' && !open.has_receipt && !['wallet', 'card', 'stars', 'ton', 'tron'].includes(open.method)

  if (address) return <AddressPayment to={address} onSent={(o) => { setAddress(null); onChange(o) }} onOther={() => setAddress(null)} onFailed={refresh} />
  if (card) return <CardPayment card={card} onSent={(o) => { keepCard(null); onChange(o) }} onOther={() => keepCard(null)} onFailed={refresh} />
  return (
    <>
      {rejected && <Alert>{t('pay.rejected')}</Alert>}
      {awaiting && <Alert tone="info">{t('pay.awaiting')}</Alert>}
      {provider && <CheckPaid paymentId={open.id} onChange={onChange} />}
      {order.code_offered && <Discount order={order} />}
      <Methods order={order} onAddress={setAddress} onCard={keepCard} onAwait={onAwait} onChange={onChange} refresh={refresh} />
      <CancelOrder order={order} onChange={onChange} onFailed={refresh} />
    </>
  )
}

function Methods({ order, onCard, onAddress, onAwait, onChange, refresh }: { order: Order; onCard: (c: Card) => void; onAddress: (a: Address) => void; onAwait: () => void; onChange: (o: Order) => void; refresh: () => void }) {
  const { api } = useApp()
  const { t } = useT()
  const { money } = useFormat()
  const { push } = useRouter()
  const text = useErrorText()
  const previous = order.methods.find((m) => m.kind === order.payment?.method)
  const [picked, setPicked] = useState('')
  const method = order.methods.find((m) => m.id === picked) ?? previous ?? order.methods[0]

  async function follow(r: PayResult) {
    onChange(r.order)
    if (r.type === 'card') onCard(r.card)
    else if (r.type === 'address') onAddress(r.address)
    else if (r.type === 'done') haptic(r.result === 'refunded' ? 'warning' : 'success')
    else if (r.type === 'page_url') {
      openLink(r.page_url)
      onAwait()
    } else {
      const status = await openInvoice(r.invoice_url)
      if (status === 'paid' || status === 'pending') onAwait()
      if (status === 'paid') haptic('success')
    }
  }
  const pay = useAction(async (id: string) => {
    try {
      await follow(await api.pay(order.id, id))
    } catch (e) {
      refresh()
      throw e
    }
  })

  const short = order.kind !== 'topup' && order.amount > order.balance && !order.methods.some((m) => m.kind === 'wallet')
  return (
    <>
      {short && (
        <>
          <Alert tone="warn">{t('pay.short', { balance: money(order.balance, order.currency) })}</Alert>
          <Button variant="secondary" icon={Plus} onClick={() => push('topup')}>{t('wallet.topup_long')}</Button>
        </>
      )}
      {order.methods.length === 0 ? (
        <Alert tone="warn">{t('pay.none')}</Alert>
      ) : (
        <Choices
          name="method"
          value={method?.id ?? ''}
          onChange={setPicked}
          items={order.methods.map((m) => ({ value: m.id, title: m.label, sub: m.kind === 'wallet' ? t('wallet.has', { balance: money(order.balance, order.currency) }) : m.note || undefined }))}
        />
      )}
      {pay.error && <Alert>{text(pay.error)}</Alert>}
      {method && (
        <ActionBar>
          <Button wide busy={pay.pending} onClick={() => void pay.run(method.id)}>
            {order.amount === 0 ? t('pay.confirm') : t('pay.now', { price: money(order.amount, order.currency) })}
          </Button>
        </ActionBar>
      )}
    </>
  )
}
