// Payments and subscriptions (Lane P). Shapes mirror internal/web/payments.go.
// Payment methods and the payments list are the shared pages (@kit/payments).

import { call } from './core'
import type { Code } from '../api'

export type Currency = 'IRT' | 'TON' | 'TRON' | 'XTR'

export type Plan = {
  id: number
  title: string
  /** Decimal string in the major unit ("1.5"). */
  price: string
  price_minor: number
  currency: Currency
  /** 0 means a lifetime plan that never ends. */
  duration_days: number
  lifetime?: boolean
  active: boolean
  sort_order: number
}
export type PlanIn = { title: string; price: string; currency: Currency; duration_days: number; active: boolean; sort_order: number }

export type Subscriber = { telegram_id: number; plan_id: number; plan_title: string; starts_at: string; expires_at: string; lifetime?: boolean; active: boolean }

export const paymentsApi = {
  plans: () => call<{ plans: Plan[] }>('GET', 'api/plans'),
  createPlan: (p: PlanIn) => call<Plan>('POST', 'api/plans', p),
  updatePlan: (id: number, p: PlanIn) => call<Plan>('PUT', `api/plans/${id}`, p),
  deletePlan: (id: number) => call<{ ok: boolean }>('DELETE', `api/plans/${id}`),
  refundStars: (id: number) => call<{ changed: boolean }>('POST', `api/payments/${id}/refund`),
  subscribers: (active: boolean) => call<{ subscribers: Subscriber[] }>('GET', 'api/subscribers' + (active ? '?active=1' : '')),
  grant: (telegram_id: number, plan_id: number) => call<{ id: number }>('POST', 'api/subscribers', { telegram_id, plan_id }),
  revoke: (user: number, plan: number) => call<{ ok: boolean }>('DELETE', `api/subscribers/${user}/${plan}`),
  freeQuota: () => call<{ free_quota: number }>('GET', 'api/settings/free-quota'),
  saveFreeQuota: (free_quota: number) => call<{ free_quota: number }>('PUT', 'api/settings/free-quota', { free_quota }),
  setPaywall: (slug: string, entitlement: string) => call<Code>('PUT', `api/codes/${encodeURIComponent(slug)}/paywall`, { entitlement }),
  setAllPaywall: (entitlement: string) => call<{ changed: number }>('PUT', 'api/paywall', { entitlement }),
}
