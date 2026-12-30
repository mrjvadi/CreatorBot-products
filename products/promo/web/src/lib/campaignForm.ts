// The campaign editor's form and its conversion to the API. Pure.
import { fromLocalInput, toLocalInput } from '@kit/lib'
import type { Campaign, CampaignInput, CampaignTemplate, Order } from '../bannerApi'
import { MAX_WINDOWS, newWindow, windowsOf, type WindowDraft } from './adForm'
import { formatTime } from './schedule'

export const MAX_MINUTES = 10080
export const MAX_NAME = 64
export { MAX_WINDOWS }

export type CampaignForm = {
  name: string
  banners: number[]
  tags: number[]
  chats: number[]
  minMembers: string
  timed: boolean
  windows: WindowDraft[]
  interval: string
  order: Order
  rotation: string
  deleteAfter: string
  /** Local "YYYY-MM-DDTHH:mm", or "". */
  ends: string
  starts: string
  maxSends: string
}

export const emptyCampaign = (window: WindowDraft = newWindow()): CampaignForm => ({
  name: '', banners: [], tags: [], chats: [], minMembers: '0', timed: true, windows: [window],
  interval: '60', order: 'rotate', rotation: '60', deleteAfter: '0', ends: '', starts: '', maxSends: '0',
})

const msToLocal = (ms: number) => (ms > 0 ? toLocalInput(new Date(ms).toISOString()) : '')
const localToMs = (v: string) => {
  const iso = fromLocalInput(v)
  return iso ? Date.parse(iso) : 0
}
const whole = (s: string) => Math.max(0, Math.trunc(Number(s)) || 0)

export function formFromCampaign(c: Campaign): CampaignForm {
  return {
    name: c.name, banners: c.banners, tags: c.tags, chats: c.chats, minMembers: String(c.min_member_count),
    timed: c.windows.length > 0, windows: c.windows.map((w) => ({ days: w.days, from: formatTime(w.from), to: formatTime(w.to) })),
    interval: String(c.interval_minutes), order: c.order, rotation: String(c.rotation_minutes), deleteAfter: String(c.delete_after_minutes), ends: msToLocal(c.end_at), starts: msToLocal(c.start_at), maxSends: String(c.max_sends),
  }
}

/** The timing a template keeps, put on a form (name, banners and targets stay). */
export function applyTemplate(f: CampaignForm, t: CampaignTemplate): CampaignForm {
  return {
    ...f, minMembers: String(t.min_member_count), timed: t.windows.length > 0,
    windows: t.windows.map((w) => ({ days: w.days, from: formatTime(w.from), to: formatTime(w.to) })),
    interval: String(t.interval_minutes), order: t.order, rotation: String(t.rotation_minutes), deleteAfter: String(t.delete_after_minutes),
  }
}

export function timingOf(f: CampaignForm): CampaignTemplate {
  return {
    windows: windowsOf(f), interval_minutes: whole(f.interval), order: f.order, rotation_minutes: whole(f.rotation),
    delete_after_minutes: whole(f.deleteAfter), min_member_count: whole(f.minMembers),
  }
}

export const toInput = (f: CampaignForm, version: number): CampaignInput => ({
  name: f.name.trim(), banners: f.banners, tags: f.tags, chats: f.chats, end_at: localToMs(f.ends), start_at: localToMs(f.starts), max_sends: whole(f.maxSends), version, ...timingOf(f),
})

export type Problems = Partial<Record<string, string>>

const outOfRange = (s: string, min: number) => !(Number(s) >= min && Number(s) <= MAX_MINUTES && Number.isInteger(Number(s)))

/** What can be said before asking the server. */
export function problemsOf(f: CampaignForm): Problems {
  const p: Problems = {}
  const name = f.name.trim()
  if (name === '' || [...name].length > MAX_NAME) p.name = 'Give the campaign a name of up to 64 characters'
  if (f.banners.length === 0) p.banners = 'Choose at least one banner'
  if (f.tags.length === 0 && f.chats.length === 0) p.target = 'Choose at least one tag or channel'
  if (f.timed && (f.windows.length === 0 || windowsOf(f).length !== f.windows.length)) p.windows = 'Each window needs days and two times'
  if (outOfRange(f.interval, 1)) p.interval_minutes = 'The interval is between 1 and 10080 minutes'
  if (outOfRange(f.rotation, 0)) p.rotation_minutes = 'The rotation is between 0 and 10080 minutes'
  if (outOfRange(f.deleteAfter, 0)) p.delete_after_minutes = 'Deleting after is between 0 and 10080 minutes'
  if (!(Number(f.minMembers) >= 0 && Number.isInteger(Number(f.minMembers)))) p.min_member_count = 'The member count is 0 or more'
  if (!(Number(f.maxSends) >= 0 && Number.isInteger(Number(f.maxSends)))) p.max_sends = 'The number of sends is 0 or more'
  const starts = localToMs(f.starts)
  const ends = localToMs(f.ends)
  if (starts > 0 && ends > 0 && ends <= starts) p.start_at = 'The start is before the end date'
  return p
}

/** What each field the server can refuse means to the person editing it. */
export const FIELD_TEXT: Record<string, string> = {
  name: 'Give the campaign a name of up to 64 characters',
  banners: 'Choose at least one banner',
  windows: 'The days or times are out of range',
  interval_minutes: 'The interval is between 1 and 10080 minutes',
  rotation_minutes: 'The rotation is between 0 and 10080 minutes',
  delete_after_minutes: 'Deleting after is between 0 and 10080 minutes',
  min_member_count: 'The member count is 0 or more',
  max_sends: 'The number of sends is 0 or more',
  start_at: 'The start is before the end date',
  order: 'Choose rotate or random',
  tags: 'Choose at least one tag or channel',
  chats: 'Choose at least one tag or channel',
}
