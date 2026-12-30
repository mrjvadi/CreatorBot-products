// Dates and times as the owner reads them: Tehran time, Jalali calendar in Persian.
import { currentLocale } from '@kit/i18n'

const stamp = (ms: number, opts: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(currentLocale, { timeZone: 'Asia/Tehran', ...opts }).format(new Date(ms))

/** «شنبه ۱۵ آذر، ۲۰:۰۰» */
export function tehranStamp(ms: number): string {
  return stamp(ms, { weekday: 'long', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
}

/** «۱۵ آذر ۱۴۰۵» */
export function tehranDate(ms: number): string {
  return stamp(ms, { year: 'numeric', day: 'numeric', month: 'long' })
}

/** «۱۵ آذر» from "YYYY-MM-DD" (the day the server counted). */
export function dayLabel(iso: string): string {
  const d = new Date(iso + 'T00:00:00Z')
  return isNaN(d.getTime()) ? iso : new Intl.DateTimeFormat(currentLocale, { timeZone: 'UTC', month: 'short', day: 'numeric' }).format(d)
}
