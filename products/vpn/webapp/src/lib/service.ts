import type { Service } from '../api'

export type ServiceTone = 'ok' | 'warn' | 'danger' | 'muted'

/** How worried to look: over, nearly over, fine, or not running. */
export function toneOf(s: Pick<Service, 'status' | 'percent' | 'days_left'>): ServiceTone {
  if (s.status === 'expired' || s.status === 'limited') return 'danger'
  if (s.status === 'disabled') return 'muted'
  if ((s.percent ?? 0) >= 85 || (s.days_left !== null && s.days_left <= 3)) return 'warn'
  return 'ok'
}
