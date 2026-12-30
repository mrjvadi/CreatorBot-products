// How a send's state reads on the day plan: a word, an icon and a look. The
// look is never colour alone: each state also has its own fill and its own icon. Pure.
import { CalendarClock, CircleAlert, CircleCheck, CircleDashed, CircleHelp, Radio, Scissors, type LucideIcon } from 'lucide-react'
import type { TimelineEntry } from '../bannerApi'

export type SlotLook = { key: string; label: string; icon: LucideIcon; about: string }

/** In legend order. Labels and `about` are dictionary keys. */
export const SLOT_LOOKS: SlotLook[] = [
  { key: 'projected', label: 'Expected', icon: CircleDashed, about: 'Worked out from the campaigns; not planned yet' },
  { key: 'planned', label: 'Planned', icon: CalendarClock, about: 'Planned and waiting for its time' },
  { key: 'live', label: 'On the channel now', icon: Radio, about: 'The banner is in the channel right now' },
  { key: 'done', label: 'Sent', icon: CircleCheck, about: 'Sent and finished' },
  { key: 'cut', label: 'Cut short', icon: Scissors, about: 'Ended early at the end of the hours' },
  { key: 'uncertain', label: 'Not confirmed', icon: CircleHelp, about: 'Telegram never confirmed it; check the channel' },
  { key: 'failed', label: 'Failed', icon: CircleAlert, about: 'It could not be sent' },
]

const ALIAS: Record<string, string> = { sent: 'done' }
const UNKNOWN: SlotLook = { key: 'unknown', label: 'Unknown state', icon: CircleHelp, about: 'A state this page does not know' }

export function lookOf(state: string): SlotLook {
  const key = ALIAS[state] ?? state
  return SLOT_LOOKS.find((l) => l.key === key) ?? UNKNOWN
}

export type ChannelGroup = { chatId: number; title: string; items: TimelineEntry[] }

/** The day's sends grouped by channel (by title), each group in time order. */
export function groupByChannel(items: TimelineEntry[]): ChannelGroup[] {
  const groups = new Map<number, ChannelGroup>()
  for (const e of [...items].sort((a, b) => a.at - b.at)) {
    const g = groups.get(e.channel.chat_id) ?? { chatId: e.channel.chat_id, title: e.channel.title, items: [] }
    g.items.push(e)
    groups.set(e.channel.chat_id, g)
  }
  return [...groups.values()].sort((a, b) => a.title.localeCompare(b.title, 'fa'))
}

/** How many sends are in each state, for the legend. */
export function countByState(items: TimelineEntry[]): Map<string, number> {
  const out = new Map<string, number>()
  for (const e of items) out.set(lookOf(e.state).key, (out.get(lookOf(e.state).key) ?? 0) + 1)
  return out
}
