// The banner editor's form and its conversion to the API. Pure.
import type { Banner, BannerInput, ButtonRows, Reply, ReplyMode } from '../bannerApi'
import { cleanRows, rowsProblem } from './buttonRows'

export const MAX_NAME = 64
export const MAX_REPLY_MINUTES = 10080
export const MAX_REPEAT_MINUTES = 1440
/** One chat takes about 18 calls a minute and a repeat of n replies costs 2n, so the bot gives repeats 12 of them: the period is at least n/6 minutes. */
export const minRepeatEvery = (replies: number): number => Math.max(1, Math.ceil(replies / 6))

export type ReplyDraft = { message_id: number; minutes: string }
export type BannerForm = {
  name: string
  keepAsLast: boolean
  pin: boolean
  deletePrevious: boolean
  rows: ButtonRows
  replies: ReplyDraft[]
  /** Stays until the cycle ends; otherwise `lifetime` minutes. */
  stayFull: boolean
  lifetime: string
  replyMode: ReplyMode
  repeatEvery: string
  /** Empty: each repeat stays until the next one replaces it. */
  repeatDelete: string
  premium: boolean
}

export const formFromBanner = (b: Banner): BannerForm => ({
  name: b.name,
  keepAsLast: b.keep_as_last,
  pin: b.pin,
  deletePrevious: b.delete_previous,
  rows: b.buttons,
  replies: b.replies.map((r) => ({ message_id: r.message_id, minutes: String(r.minutes) })),
  stayFull: b.stay_full_cycle,
  lifetime: b.lifetime_minutes > 0 ? String(b.lifetime_minutes) : '',
  replyMode: b.reply_mode,
  repeatEvery: b.repeat_every_minutes > 0 ? String(b.repeat_every_minutes) : '5',
  repeatDelete: b.repeat_delete_minutes > 0 ? String(b.repeat_delete_minutes) : '',
  premium: b.premium,
})

const whole = (s: string): number => Math.trunc(Number(s))
const minutesOf = (r: ReplyDraft) => whole(r.minutes)

export function toInput(f: BannerForm, version: number): BannerInput {
  const replies: Reply[] = f.replies.map((r) => ({ message_id: r.message_id, minutes: minutesOf(r) }))
  const repeat = f.replyMode === 'repeat'
  return {
    name: f.name.trim(), keep_as_last: f.keepAsLast, pin: f.pin, delete_previous: f.deletePrevious, buttons: cleanRows(f.rows), replies, version,
    stay_full_cycle: f.stayFull, lifetime_minutes: f.stayFull ? 0 : whole(f.lifetime),
    reply_mode: f.replyMode, repeat_every_minutes: repeat ? whole(f.repeatEvery) : 0, repeat_delete_minutes: repeat ? whole(f.repeatDelete) || 0 : 0,
    premium: f.premium,
  }
}

/** Field → English sentence; the field names are the server's. */
export type Problems = Partial<Record<string, string>>

export function problemsOf(f: BannerForm): Problems {
  const p: Problems = {}
  const name = f.name.trim()
  if (name === '' || [...name].length > MAX_NAME) p.name = 'Give the banner a name of up to 64 characters'
  const rows = rowsProblem(f.rows)
  if (rows) p.buttons = rows
  if (f.replies.some((r) => !(minutesOf(r) >= 1 && minutesOf(r) <= MAX_REPLY_MINUTES))) p.replies = 'Each reply stays between 1 and 10080 minutes'
  Object.assign(p, modeProblems(f))
  return p
}

function modeProblems(f: BannerForm): Problems {
  const p: Problems = {}
  if (!f.stayFull && !(whole(f.lifetime) >= 1 && whole(f.lifetime) <= MAX_REPLY_MINUTES)) p.lifetime_minutes = 'The banner stays between 1 and 10080 minutes'
  if (f.replyMode !== 'repeat') return p
  const every = whole(f.repeatEvery)
  if (!(every >= 1 && every <= MAX_REPEAT_MINUTES)) p.repeat_every_minutes = 'The replies repeat every 1 to 1440 minutes'
  else if (every < minRepeatEvery(f.replies.length)) p.repeat_every_minutes = 'Too many replies for such a short period; make it longer'
  if (f.repeatDelete !== '' && !(whole(f.repeatDelete) >= 1 && whole(f.repeatDelete) <= MAX_REPLY_MINUTES)) p.repeat_delete_minutes = 'Delete after 1 to 10080 minutes, or leave it empty'
  return p
}

/** The most one send of the banner can last in minutes, 0 when nothing ends it: its own stay if it has one, else the replies one after another (a repeat has no such sum). */
export function stayMinutes(b: Pick<Banner, 'stay_full_cycle' | 'lifetime_minutes' | 'reply_mode' | 'replies'>): number {
  if (!b.stay_full_cycle) return b.lifetime_minutes
  return b.reply_mode === 'repeat' ? 0 : replyMinutesTotal(b.replies)
}

/** Minutes the replies take one after another: how long one send of the banner lasts. */
export const replyMinutesTotal = (replies: { minutes: number | string }[]): number => replies.reduce((a, r) => a + (Math.trunc(Number(r.minutes)) || 0), 0)

/** What each field the server can refuse means to the person editing it. */
export const FIELD_TEXT: Record<string, string> = {
  name: 'Give the banner a name of up to 64 characters',
  buttons: 'The buttons are not valid: at most five rows of three, https links only',
  replies: 'Each reply stays between 1 and 10080 minutes',
  lifetime_minutes: 'The banner stays between 1 and 10080 minutes, and no longer than the cycle of a campaign that shows it',
  reply_mode: 'The value is not valid',
  repeat_every_minutes: 'The replies repeat every 1 to 1440 minutes; many replies need a longer period',
  repeat_delete_minutes: 'Delete after 1 to 10080 minutes, or leave it empty',
}
