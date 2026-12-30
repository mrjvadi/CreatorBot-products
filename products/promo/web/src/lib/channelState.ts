// What a channel's standing means for the admin, in words. Pure.
import type { Chat } from '../bannerApi'

export type Standing = { ok: boolean; title: string; fixes: string[] }

/** Server reason → English sentence (dictionary key). */
const REASON: Record<string, string> = {
  removed: 'The bot was removed from this channel',
  not_admin: 'The bot is not an admin of this channel',
  no_post_right: 'The bot may not post messages here',
  no_edit_right: 'The bot may not edit messages here',
  no_delete_right: 'The bot may not delete messages here',
}

const RIGHT: Record<string, string> = {
  no_post_right: 'send messages',
  no_edit_right: 'edit messages',
  no_delete_right: 'delete messages',
}

/** The sentence for the channel's state, and what to change when it is not fine. Keys are dictionary keys. */
export function standingOf(c: Chat): Standing {
  if (c.ok) return { ok: true, title: 'The bot has every right it needs', fixes: [] }
  const missing = c.missing.map((m) => RIGHT[m]).filter((x): x is string => x !== undefined)
  const title = c.missing.length > 0 ? REASON[c.missing[0] ?? ''] : REASON[c.reason]
  return { ok: false, title: title ?? 'The bot cannot work in this channel', fixes: missing }
}

/** Banners cannot run in a channel that is not fine, and neither can the buttons under its posts. */
export const canServe = (c: Chat): boolean => c.ok

/** The link that opens Telegram's «add as admin» sheet with the three rights ticked. */
export const addAsAdminLink = (botUsername: string): string =>
  `https://t.me/${botUsername}?startchannel&admin=post_messages+edit_messages+delete_messages`
