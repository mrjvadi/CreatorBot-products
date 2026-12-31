// Day series for the charts and tables. Pure.
import { currentLocale } from '@kit/i18n'
import type { AreaPoint } from '@kit/chart'
import type { Day } from '../api'

export type Metric = 'joined' | 'left' | 'requested'

/** A short local date ("۱۵ آذر" in Persian: Intl uses the Jalali calendar for fa-IR). */
export function dayLabel(iso: string | undefined): string {
  const d = new Date((iso ?? '') + 'T00:00:00')
  return isNaN(d.getTime()) ? (iso ?? '') : new Intl.DateTimeFormat(currentLocale, { month: 'short', day: 'numeric', numberingSystem: 'latn' }).format(d)
}

export function points(days: Day[], metric: Metric): AreaPoint[] {
  return days.map((d) => ({ label: dayLabel(d.day), value: d[metric] }))
}

export function sum(days: Day[], metric: Metric): number {
  return days.reduce((a, d) => a + d[metric], 0)
}
