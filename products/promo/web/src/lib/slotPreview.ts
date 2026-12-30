// A rough picture of one day of a campaign from its settings, for the editor's
// preview only. It follows the planner's rules (window, interval, rotation,
// cycle length, cut at the window's end) but not the live state of a channel;
// the server's timeline is the truth. Pure.
import type { Window } from '../api'
import type { Order } from '../bannerApi'
import { DAY_MINUTES, segmentsOn } from './schedule'

export type PreviewInput = {
  windows: Window[]
  weekday: number
  intervalMinutes: number
  order: Order
  rotationMinutes: number
  deleteAfterMinutes: number
  /** For each chosen banner in order: minutes its replies take (0: it has none). */
  bannerMinutes: number[]
  /** Minute of the day at which the campaign ends, or null. */
  endMinute: number | null
}

/** index is the banner's place in the campaign; null when the order is random and so unknown. */
export type PreviewSlot = { start: number; end: number; index: number | null; cut: boolean }

const MAX_SLOTS = 64

function cycleMinutes(natural: number, deleteAfter: number): number {
  return deleteAfter > 0 && (natural === 0 || deleteAfter < natural) ? deleteAfter : natural
}

/** The sends of one weekday, in order. */
export function previewDay(p: PreviewInput): PreviewSlot[] {
  const count = p.bannerMinutes.length
  const interval = Math.max(1, p.intervalMinutes || 60)
  if (count === 0) return []
  const average = Math.round(p.bannerMinutes.reduce((a, b) => a + b, 0) / count)
  const out: PreviewSlot[] = []
  for (const seg of segmentsOn(p.windows, p.weekday)) {
    const stop = Math.min(seg.to, p.endMinute ?? DAY_MINUTES)
    for (let at = seg.from; at < stop && out.length < MAX_SLOTS; ) {
      const index = p.order === 'random' ? null : p.rotationMinutes > 0 ? Math.floor((at - seg.from) / p.rotationMinutes) % count : 0
      const natural = cycleMinutes(index === null ? average : (p.bannerMinutes[index] ?? 0), p.deleteAfterMinutes)
      const cut = natural > 0 && at + natural > stop
      const end = natural > 0 ? Math.min(at + natural, stop) : Math.min(at + interval, stop)
      out.push({ start: at, end, index, cut })
      at = Math.max(at + interval, natural > 0 ? at + natural : 0)
    }
  }
  return out
}
