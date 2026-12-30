import { dateTime } from '@kit/miniapp/format'
import { useRouter } from '@kit/miniapp/router'
import { Badge, Row } from '@kit/miniapp/ui'
import { ReceiptText } from 'lucide-react'
import type { Order } from '../api'
import { useT } from '../i18n'
import { orderState, STATE_TONE } from '../lib/order'
import { useFormat } from '../lib/useFormat'

export function OrderRow({ order }: { order: Order }) {
  const { t, lang } = useT()
  const { money } = useFormat()
  const { push } = useRouter()
  const state = orderState(order)
  return (
    <Row
      icon={ReceiptText}
      title={order.title}
      sub={
        <>
          {money(order.amount, order.currency)} · {order.code ? <span className="m-ltr">{order.code}</span> : dateTime(order.created_at, lang)}
        </>
      }
      extra={<Badge tone={STATE_TONE[state]}>{t(`state.${state}`)}</Badge>}
      onClick={() => push('order', { id: String(order.id) })}
    />
  )
}
