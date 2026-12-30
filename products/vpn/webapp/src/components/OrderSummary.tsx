import { dateTime } from '@kit/miniapp/format'
import { Badge, Card, CopyButton } from '@kit/miniapp/ui'
import type { Order } from '../api'
import { useT } from '../i18n'
import { orderState, STATE_TONE } from '../lib/order'
import { useFormat } from '../lib/useFormat'

export function OrderSummary({ order }: { order: Order }) {
  const { t, lang } = useT()
  const { money } = useFormat()
  const state = orderState(order)
  return (
    <Card>
      <div className="summary-top">
        <strong className="order-title">{order.title}</strong>
        <Badge tone={STATE_TONE[state]}>{t(`state.${state}`)}</Badge>
      </div>
      <dl className="lines">
        {order.discount > 0 && (
          <>
            <div><dt>{t('order.price')}</dt><dd><s>{money(order.base_amount, order.currency)}</s></dd></div>
            <div className="ok"><dt>{t('order.discount')} {order.discount_code && <span className="m-ltr">{order.discount_code}</span>}</dt><dd>{money(order.discount, order.currency)}</dd></div>
          </>
        )}
        <div className="total"><dt>{t('order.amount')}</dt><dd>{money(order.amount, order.currency)}</dd></div>
        <div><dt>{t('order.date')}</dt><dd>{dateTime(order.created_at, lang)}</dd></div>
        {order.code && (
          <div>
            <dt>{t('order.code')}</dt>
            <dd className="code-line"><strong className="m-ltr">{order.code}</strong><CopyButton compact text={order.code} label={t('order.copy_code')} done={t('copied')} /></dd>
          </div>
        )}
      </dl>
    </Card>
  )
}
