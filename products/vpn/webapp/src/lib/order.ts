import type { Tone } from '@kit/miniapp/ui'
import type { Order } from '../api'

/** What an order looks like to the person who made it. */
export type OrderState = 'pay' | 'rejected' | 'checking' | 'making' | 'done' | 'refunded' | 'failed' | 'cancelled'

export function orderState(o: Order): OrderState {
  if (o.status === 'paid') return 'making'
  if (o.status === 'fulfilled') return 'done'
  if (o.status !== 'pending') return o.status
  if (o.payment?.status === 'rejected') return 'rejected'
  if (o.payment?.status === 'pending' && o.payment.has_receipt) return 'checking'
  return 'pay'
}

export const STATE_TONE: Record<OrderState, Tone> = { pay: 'warn', rejected: 'danger', checking: 'info', making: 'info', done: 'ok', refunded: 'warn', failed: 'danger', cancelled: 'muted' }

/** Whether the server may still change it without the person doing anything. */
export const isMoving = (s: OrderState) => s === 'checking' || s === 'making'

/** Still waiting for the person to pay. */
export const isUnpaid = (s: OrderState): s is 'pay' | 'rejected' => s === 'pay' || s === 'rejected'
