// Turns ads into timeline rows. Pure.
import type { Ad } from '../api'
import type { TimelineRow } from '../components/DayTimeline'
import { segmentsOn, tehranClock, withinDates, WEEK, DAY_NAME } from './schedule'

type T = (key: string, params?: Record<string, string | number>) => string

/** Today's rows (Tehran) for the ads that can still show: running first, paused and drafts dimmed. */
export function todayRows(ads: Ad[], nowMs: number, t: T, num: (v: number) => string): TimelineRow[] {
  const { weekday, dayStartMs } = tehranClock(nowMs)
  return ads
    .filter((a) => a.state !== 'ended')
    .sort((a, b) => Number(b.state === 'active') - Number(a.state === 'active') || a.id - b.id)
    .map((a, i) => ({
      key: a.id,
      label: a.label || a.title,
      sub: t('On {n} bots', { n: num(a.reach) }),
      segments: withinDates(segmentsOn(a.windows, weekday), dayStartMs, a.starts_at, a.ends_at),
      tone: i % 4,
      dim: a.state !== 'active',
    }))
}

/** One row per weekday for a single ad, Saturday first. */
export function weekRows(windows: Ad['windows'], label: string, t: T): TimelineRow[] {
  return WEEK.map((d) => ({ key: d, label: t(DAY_NAME[d] ?? ''), segments: segmentsOn(windows, d), tone: 0, bar: label }))
}
