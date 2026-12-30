// What a channel's standing means to its owner: the reason in plain words and
// how to fix it. Pure; the page turns the keys into Persian with t().
import type { Channel } from '../api'

export type Tone = 'ok' | 'warn' | 'off'
export type Standing = { tone: Tone; label: string; reason: string; fix: string }

const LOST: Record<string, { reason: string; fix: string }> = {
  not_admin: {
    reason: 'The bot is not an admin of this channel.',
    fix: 'Make the bot an admin of the channel with the right to invite users, then press “Check again”.',
  },
  no_invite_right: {
    reason: 'The bot is an admin, but without the right to invite users.',
    fix: 'Open the bot’s admin rights in the channel, switch on “Invite users via link”, then press “Check again”.',
  },
  removed: {
    reason: 'The bot was removed from this channel.',
    fix: 'Add the bot to the channel again as an admin, then press “Check again”.',
  },
}
const UNKNOWN = { reason: 'The bot cannot use this channel right now.', fix: 'Check the bot’s admin rights in the channel, then press “Check again”.' }

export function standingOf(c: Pick<Channel, 'state' | 'reason'>): Standing {
  if (c.state === 'ok') return { tone: 'ok', label: 'Working', reason: '', fix: '' }
  const k = LOST[c.reason] ?? UNKNOWN
  return { tone: 'warn', label: 'Needs attention', ...k }
}

/** The admin deep link that lets the owner add the bot to a channel with the one right it needs. */
export function addToChannelURL(botUsername: string): string {
  return `https://t.me/${encodeURIComponent(botUsername)}?startchannel&admin=invite_users`
}

/** The reason of a lost channel as a dictionary key, for the dashboard list. */
export function lostReason(reason: string): string {
  return (LOST[reason] ?? UNKNOWN).reason
}
