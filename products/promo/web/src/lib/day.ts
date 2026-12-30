// Calendar days as «YYYY-MM-DD» in Tehran, shown as Jalali dates. Pure: the clock is a parameter.
import { JALALI_MONTHS, toJalali } from '@kit/jalali'
import { n } from '@kit/lib'
import { DAY_NAME, tehranClock } from './schedule'

type T = (key: string, params?: Record<string, string | number>) => string

const pad = (x: number) => String(x).padStart(2, '0')
const fromUtc = (d: Date) => `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
const parts = (day: string) => day.split('-').map(Number) as [number, number, number]

/** Today in Tehran. */
export function today(nowMs: number): string {
  return fromUtc(new Date(tehranClock(nowMs).dayStartMs + 210 * 60000))
}

/** The day `delta` days away. */
export function shiftDay(day: string, delta: number): string {
  const [y, m, d] = parts(day)
  return fromUtc(new Date(Date.UTC(y, m - 1, d + delta)))
}

/** «شنبه ۲۱ آذر ۱۴۰۵». */
export function dayLabel(day: string, t: T): string {
  const [y, m, d] = parts(day)
  const [jy, jm, jd] = toJalali(y, m, d)
  const weekday = new Date(Date.UTC(y, m - 1, d)).getUTCDay()
  return `${t(DAY_NAME[weekday] ?? '')} ${n(jd)} ${JALALI_MONTHS[jm - 1] ?? ''} ${n(jy, { useGrouping: false })}`
}

/** Minutes after the start of `day` (Tehran) at which unix ms `ms` falls; may be outside 0..1440. */
export function minuteOf(day: string, ms: number): number {
  const [y, m, d] = parts(day)
  return (ms - (Date.UTC(y, m - 1, d) - 210 * 60000)) / 60000
}

/** The weekday (Sunday = 0) of a day. */
export function weekdayOf(day: string): number {
  const [y, m, d] = parts(day)
  return new Date(Date.UTC(y, m - 1, d)).getUTCDay()
}
