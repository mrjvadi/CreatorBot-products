// How an ad's state reads to its owner. Pure; labels are dictionary keys.
import type { Ad, EndReason } from '../api'

export type Tone = 'ok' | 'warn' | 'off' | 'info' | ''
export type Standing = { tone: Tone; label: string }

const ENDED: Record<EndReason, string> = {
  '': 'Ended',
  date: 'Ended: its end date came',
  joins: 'Ended: it reached its joins limit',
  views: 'Ended: it reached its viewers limit',
  manual: 'Ended by an admin',
}

export function standingOf(ad: Pick<Ad, 'state' | 'shown_now' | 'ended_reason'>): Standing {
  switch (ad.state) {
    case 'active':
      return ad.shown_now ? { tone: 'ok', label: 'Showing now' } : { tone: 'info', label: 'Running, waiting for its hours' }
    case 'paused':
      return { tone: 'warn', label: 'Paused' }
    case 'draft':
      return { tone: '', label: 'Draft' }
    default:
      return { tone: 'off', label: ENDED[ad.ended_reason] ?? 'Ended' }
  }
}

export type StateFilter = 'all' | 'active' | 'waiting' | 'ended'

export function matches(ad: Pick<Ad, 'state'>, f: StateFilter): boolean {
  if (f === 'all') return true
  if (f === 'waiting') return ad.state === 'paused' || ad.state === 'draft'
  return ad.state === f
}
