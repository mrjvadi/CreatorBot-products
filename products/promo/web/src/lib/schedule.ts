// When an ad is shown, in Tehran time. Pure: the clock is always a parameter.
// A window's day bit is the day it STARTS on; one that crosses midnight
// continues into the next day (the same rule as kit/schedule on the server).
import { n } from '@kit/lib'
import type { Window } from '../api'

type T = (key: string, params?: Record<string, string | number>) => string

export const ALL_DAYS = 127
export const DAY_MINUTES = 1440
const TEHRAN_OFFSET_MIN = 210 // +03:30, no daylight saving

/** Weekday numbers (Sunday = 0) in the order an Iranian week is read. */
export const WEEK: number[] = [6, 0, 1, 2, 3, 4, 5]
export const DAY_NAME: Record<number, string> = { 6: 'Saturday', 0: 'Sunday', 1: 'Monday', 2: 'Tuesday', 3: 'Wednesday', 4: 'Thursday', 5: 'Friday' }
export const DAY_SHORT: Record<number, string> = { 6: 'Sat', 0: 'Sun', 1: 'Mon', 2: 'Tue', 3: 'Wed', 4: 'Thu', 5: 'Fri' }

export type Segment = { from: number; to: number }

/** Minutes after midnight as «۰۸:۰۰». */
export function clock(minutes: number): string {
  const m = ((minutes % DAY_MINUTES) + DAY_MINUTES) % DAY_MINUTES
  const two = { minimumIntegerDigits: 2, useGrouping: false }
  return `${n(Math.floor(m / 60), two)}:${n(m % 60, two)}`
}

/** "HH:mm" (a time input) to minutes; null when it is not a time. */
export function parseTime(v: string): number | null {
  const m = /^(\d{1,2}):(\d{2})$/.exec(v)
  if (!m) return null
  const h = Number(m[1]), min = Number(m[2])
  return h > 23 || min > 59 ? null : h * 60 + min
}

export function formatTime(minutes: number): string {
  const pad = (x: number) => String(x).padStart(2, '0')
  return `${pad(Math.floor(minutes / 60))}:${pad(minutes % 60)}`
}

/** Tehran's weekday, minute of the day and the unix ms at which its day began. */
export function tehranClock(nowMs: number): { weekday: number; minute: number; dayStartMs: number } {
  const shifted = new Date(nowMs + TEHRAN_OFFSET_MIN * 60000)
  const minute = shifted.getUTCHours() * 60 + shifted.getUTCMinutes()
  const dayStartMs = Date.UTC(shifted.getUTCFullYear(), shifted.getUTCMonth(), shifted.getUTCDate()) - TEHRAN_OFFSET_MIN * 60000
  return { weekday: shifted.getUTCDay(), minute, dayStartMs }
}

function merge(list: Segment[]): Segment[] {
  const sorted = [...list].filter((s) => s.to > s.from).sort((a, b) => a.from - b.from)
  const out: Segment[] = []
  for (const s of sorted) {
    const last = out[out.length - 1]
    if (last && s.from <= last.to) last.to = Math.max(last.to, s.to)
    else out.push({ ...s })
  }
  return out
}

/** The stretches of one weekday during which the windows show the ad. No windows means all day. */
export function segmentsOn(windows: Window[], weekday: number): Segment[] {
  if (windows.length === 0) return [{ from: 0, to: DAY_MINUTES }]
  const yesterday = (weekday + 6) % 7
  const out: Segment[] = []
  for (const w of windows) {
    const crosses = w.to < w.from
    if (w.days & (1 << weekday)) out.push(w.from === w.to ? { from: 0, to: DAY_MINUTES } : { from: w.from, to: crosses ? DAY_MINUTES : w.to })
    if (crosses && w.days & (1 << yesterday)) out.push({ from: 0, to: w.to })
  }
  return merge(out)
}

/** Cuts a day's stretches to the ad's start and end dates (unix ms, 0 = no bound). */
export function withinDates(segs: Segment[], dayStartMs: number, startsAt: number, endsAt: number): Segment[] {
  const lo = startsAt > 0 ? Math.max(0, (startsAt - dayStartMs) / 60000) : 0
  const hi = endsAt > 0 ? Math.min(DAY_MINUTES, (endsAt - dayStartMs) / 60000) : DAY_MINUTES
  return merge(segs.map((s) => ({ from: Math.max(s.from, lo), to: Math.min(s.to, hi) })))
}

/** The days of a window in words: «هر روز» or the day names. */
export function daysText(mask: number, t: T): string {
  if ((mask & ALL_DAYS) === ALL_DAYS) return t('Every day')
  return WEEK.filter((d) => mask & (1 << d)).map((d) => t(DAY_NAME[d] ?? '')).join(t(', '))
}

/** One window in words, e.g. «از ۲۲:۰۰ تا ۰۲:۰۰ روز بعد». */
export function rangeText(w: Pick<Window, 'from' | 'to'>, t: T): string {
  if (w.from === w.to) return t('All day')
  if (w.to === 0) return t('From {a} until midnight', { a: clock(w.from) })
  if (w.to < w.from) return t('From {a} to {b} the next day', { a: clock(w.from), b: clock(w.to) })
  return t('From {a} to {b}', { a: clock(w.from), b: clock(w.to) })
}

export function crossesMidnight(w: Pick<Window, 'from' | 'to'>): boolean {
  return w.to < w.from && w.to > 0
}

/** All of an ad's windows in words; none means always. */
export function whenText(windows: Window[], t: T): string {
  if (windows.length === 0) return t('Always')
  return windows.map((w) => `${daysText(w.days, t)}${t(', ')}${rangeText(w, t)}`).join(t('; '))
}

/** The segments of one day as words for the phone and for screen readers, e.g. «۰۸:۰۰ تا ۲۰:۰۰». */
export function segmentsText(segs: Segment[], t: T): string {
  if (segs.length === 0) return t('Not shown')
  if (segs.length === 1 && segs[0]?.from === 0 && segs[0].to === DAY_MINUTES) return t('All day')
  return segs.map((s) => t('{a} to {b}', { a: clock(s.from), b: s.to >= DAY_MINUTES ? t('midnight') : clock(s.to) })).join(t(', '))
}
