import { CheckCircle2, Clock3, CircleDashed, RotateCcw, XCircle, type LucideIcon } from 'lucide-react'
import { useRouter } from '@kit/miniapp/router'
import { haptic } from '@kit/miniapp/telegram'
import { useEffect, useRef } from 'react'
import { Button, Message } from '@kit/miniapp/ui'
import type { Order } from '../api'
import { useT } from '../i18n'
import type { OrderState } from '../lib/order'
import { ActionBar } from './Page'

const LOOK: Record<Exclude<OrderState, 'pay' | 'rejected'>, { icon: LucideIcon; tone: 'ok' | 'warn' | 'danger' | '' }> = {
  checking: { icon: Clock3, tone: '' },
  making: { icon: CircleDashed, tone: '' },
  done: { icon: CheckCircle2, tone: 'ok' },
  refunded: { icon: RotateCcw, tone: 'warn' },
  failed: { icon: XCircle, tone: 'danger' },
  cancelled: { icon: XCircle, tone: 'danger' },
}

export function OrderResult({ order, state }: { order: Order; state: Exclude<OrderState, 'pay' | 'rejected'> }) {
  const { t } = useT()
  const { push, tab } = useRouter()
  const { icon, tone } = LOOK[state]
  const before = useRef(state)
  useEffect(() => {
    if (before.current !== state && (state === 'done' || state === 'failed')) haptic(state === 'done' ? 'success' : 'error')
    before.current = state
  }, [state])
  const toService = state === 'done' && order.service_id !== null && order.kind !== 'topup'
  return (
    <>
      <div className={state === 'making' ? 'turning' : ''}>
        <Message icon={icon} tone={tone} title={t(`result.${state}`)}>
          <p>{t(`result.${state}_text`)}</p>
        </Message>
      </div>
      <ActionBar>
        {toService ? (
          <Button wide onClick={() => push('connect', { id: String(order.service_id) })}>{t('service.connect')}</Button>
        ) : (
          <Button wide variant={state === 'done' || state === 'failed' ? 'primary' : 'secondary'} onClick={() => tab(order.kind === 'topup' ? 'wallet' : 'home')}>
            {t(order.kind === 'topup' ? 'result.to_wallet' : 'result.to_home')}
          </Button>
        )}
      </ActionBar>
    </>
  )
}
