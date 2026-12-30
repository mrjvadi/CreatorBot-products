// Day series for the statistics charts. Pure.
import type { Group } from '../api'

/** `days` consecutive UTC days ending today, each with its counts (0 where the server had none). */
export function fillDays(perDay: Group<string>[], days: number, nowMs: number): Group<string>[] {
  const by = new Map(perDay.map((g) => [g.key, g]))
  const out: Group<string>[] = []
  for (let i = days - 1; i >= 0; i--) {
    const key = new Date(nowMs - i * 86400000).toISOString().slice(0, 10)
    out.push(by.get(key) ?? { key, joined: 0, left: 0 })
  }
  return out
}

export const total = (g: { joined: number; left: number }[], k: 'joined' | 'left') => g.reduce((a, x) => a + x[k], 0)
