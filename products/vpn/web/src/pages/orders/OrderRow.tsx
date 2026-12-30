import { useT } from '@kit/i18n'
import { n, when } from '@kit/lib'
import type { Order } from '../../api'
import { Row, StatusPill } from '../../components/bits'
import { handle, money } from '../../lib/fmt'
import { KIND_LABEL } from './kinds'

/** One order; a waiting one says what it waits for and leads there. */
export function OrderRow({ o, waiting }: { o: Order; waiting?: boolean }) {
  const { t } = useT()
  const receipt = waiting && o.status === 'pending'
  return (
    <Row
      to={receipt ? '/payments' : `/users/${o.user_id}`}
      title={<>{t(KIND_LABEL[o.kind] ?? o.kind)}{o.product && <span className="muted"> · {o.product}</span>}</>}
      meta={<>
        <span>#{n(o.id)}</span><span>{handle(o.user_name || o.user_id)}</span><span>{when(o.created_at)}</span>
        {o.discount_minor > 0 && <span className="discount">{t('Code {code}: {off} off {base}', { code: o.discount_code, off: money(o.discount_minor, o.currency, t), base: money(o.base_minor, o.currency, t) })}</span>}
        {o.fail_reason && <span className="warn-text">{o.fail_reason}</span>}
      </>}
      end={<><b>{money(o.amount_minor, o.currency, t)}</b> {receipt ? <span className="pill warn">{t('Receipt to check')}</span> : <StatusPill status={o.status} />}</>}
    />
  )
}
