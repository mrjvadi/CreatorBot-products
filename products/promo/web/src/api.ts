// The promo bot's API client. Shapes mirror the Go side (internal/web).
import { createApi } from '@kit/api'
import { createPairing } from '@kit/pairing'

export { ApiError } from '@kit/api'

// Server error codes → English sentences (dictionary keys, translated in i18n/errors.ts).
const CODES: Record<string, string> = {
  not_found: 'Not found',
  invalid: 'The value is not valid',
  stale: 'This ad was just changed by someone else',
  ended: 'This ad has ended and cannot be changed',
  bad_state: 'That change does not apply to this ad’s state',
  expired: 'The end date has already passed',
  exists: 'This person is already an admin',
  conflict: 'Someone changed this at the same time. Reload and try again.',
  cannot_change: 'You may only give or take what you hold yourself',
  owner_fixed: 'The owner cannot be changed',
  not_yourself: 'You cannot remove yourself',
  forbidden: 'You do not have permission for this',
  channel_unusable: 'The bot can not post and delete in that channel; pick another one',
  telegram: 'Telegram did not answer. Try again in a moment.',
  unavailable: 'This is not available right now',
  feature_off: 'This part is switched off',
  internal: 'Something went wrong',
  preview_failed: 'The bot could not send you the preview. Press start in the bot, then try again.',
  replies_elsewhere: 'This banner has replies another admin sent, so only they can change its post',
  banner_needs_content: 'This banner has no saved post yet. Write its post here first.',
  poster_off: 'Sending with helper bots is switched off',
  poster_bad_key: 'This bot is not connected to the helper service yet. Try again in a moment.',
  poster_instance_stopped: 'This bot is stopped, so helpers do not post for it',
  poster_owner_not_admin: 'You are not an admin of that chat',
  poster_no_helper: 'No helper is free right now. Try again later.',
  poster_helper_not_in_chat: 'The helper is not in that chat. Add it, then check again.',
  poster_not_your_post: 'That post was not made for your bot',
  poster_rate_limited: 'Too many posts. Wait a moment.',
  poster_busy: 'The helper is still posting. Check again in a moment.',
  poster_uncertain: 'It may have been posted. Look in the chat before trying again.',
  poster_media_missing: 'The file has to be sent again. Try once more.',
  poster_bad_identity: 'Your login has expired; reload the page to sign in again.',
  poster_telegram_refused: 'Telegram refused this post. Check the helper’s rights and the buttons.',
}

export const { call } = createApi({ codes: CODES })
export const pairing = createPairing(call)

export type Perms = { ads: boolean; banners: boolean; channels: boolean; bots: boolean; stats: boolean; admins: boolean; settings: boolean }
export type Me = { telegram_id: number; owner: boolean; perms: Perms; instance: string; bot_username: string; bus: boolean; timezone: string; bot_lang: string }

/** Days is a weekday mask (bit 0 = Sunday); From and To are minutes after midnight in Tehran. */
export type Window = { days: number; from: number; to: number }
export type TargetKind = 'all' | 'tags' | 'bots'
export type Target = { kind: TargetKind; tags: number[]; bots: string[] }
export type Style = 'default' | 'primary' | 'success'
export type AdState = 'draft' | 'active' | 'paused' | 'ended'
export type EndReason = '' | 'date' | 'joins' | 'views' | 'manual'

/** An ad as the panel reads it. Dates are unix milliseconds, 0 for none. */
export type Ad = {
  id: number
  chat_id: number
  title: string
  url: string
  label: string
  style: Style
  mandatory: boolean
  target: Target
  windows: Window[]
  starts_at: number
  ends_at: number
  priority: number
  stop_after_joins: number
  stop_after_views: number
  state: AdState
  ended_reason: EndReason
  version: number
  joins: number
  shown_now: boolean
  reach: number
}
/** What an editor sends; version is the one it saw (0 for a new ad). */
export type AdInput = Omit<Ad, 'id' | 'state' | 'ended_reason' | 'joins' | 'shown_now' | 'reach'>
export type AdChange = { ad: Ad; effective_within_seconds: number }
export type StateAction = 'pause' | 'resume' | 'end'

export type NextChange = { ad_id: number; title: string; at: number; on: boolean }
export type Dashboard = {
  running: number
  shown_now: number
  waiting: number
  bots: number
  bus: boolean
  next_changes: NextChange[]
  joins_today: number
  joins_7d: number
}

export type MemberChannel = { chat_id: number; title: string; username: string; url: string; accepts_requests: boolean; ok: boolean; member: string }
export type MemberChannels = { enabled: boolean; channels: MemberChannel[]; unreachable: string[] }

export type Tag = { id: number; name: string }
export type Bot = { address: string; product: string; username: string; label: string; tags: number[]; last_pull_at: string | null; last_error: string; active_ads: number }

export type Group<K> = { key: K; joined: number; left: number }
export type Stats = { days: number; per_day: Group<string>[]; per_ad: Group<number>[]; per_bot: Group<string>[] }

export type Admin = { telegram_id: number; owner: boolean; perms: Perms }
export type Setting = { key: string; fa: string; default: string; min: number; max: number; value: string }

const enc = encodeURIComponent

// An ad whose windows or target lists arrive null still renders.
const ad = (a: Ad): Ad => ({ ...a, windows: a.windows ?? [], target: { ...a.target, tags: a.target?.tags ?? [], bots: a.target?.bots ?? [] } })

export const api = {
  me: () => call<Me>('GET', 'api/me'),
  dashboard: () => call<Dashboard>('GET', 'api/dashboard').then((d) => ({ ...d, next_changes: d.next_changes ?? [] })),
  stats: (days: number) => call<Stats>('GET', `api/stats?days=${days}`).then((s) => ({ ...s, per_day: s.per_day ?? [], per_ad: s.per_ad ?? [], per_bot: s.per_bot ?? [] })),

  ads: () => call<{ items: Ad[] }>('GET', 'api/ads').then((r) => (r.items ?? []).map(ad)),
  ad: (id: number) => call<{ ad: Ad }>('GET', `api/ads/${id}`).then((r) => ad(r.ad)),
  createAd: (input: AdInput) => call<AdChange>('POST', 'api/ads', input),
  updateAd: (id: number, input: AdInput) => call<AdChange>('PUT', `api/ads/${id}`, input),
  changeAd: (id: number, version: number, action: StateAction) => call<AdChange>('POST', `api/ads/${id}/${action}`, { version }),
  deleteAd: (id: number) => call<{ ok: boolean }>('DELETE', `api/ads/${id}`),
  channels: () => call<MemberChannels>('GET', 'api/channels'),

  bots: () => call<{ items: Bot[] }>('GET', 'api/bots').then((r) => (r.items ?? []).map((b) => ({ ...b, tags: b.tags ?? [] }))),
  setBotTags: (address: string, tags: number[]) => call<{ tags: number[] }>('PUT', `api/bots/${enc(address)}/tags`, { tags }),
  tags: () => call<{ items: Tag[] }>('GET', 'api/tags').then((r) => r.items ?? []),
  createTag: (name: string) => call<Tag>('POST', 'api/tags', { name }),
  renameTag: (id: number, name: string) => call<Tag>('PATCH', `api/tags/${id}`, { name }),
  deleteTag: (id: number) => call<{ ok: boolean }>('DELETE', `api/tags/${id}`),

  admins: () => call<{ items: Admin[] }>('GET', 'api/admins').then((r) => r.items ?? []),
  addAdmin: (telegramID: number, perms: Perms) => call<{ admin: Admin }>('POST', 'api/admins', { telegram_id: telegramID, perms }),
  patchAdmin: (telegramID: number, perms: Partial<Perms>) => call<{ admin: Admin }>('PATCH', `api/admins/${telegramID}`, { perms }),
  removeAdmin: (telegramID: number) => call<{ ok: boolean }>('DELETE', `api/admins/${telegramID}`),

  settings: () => call<{ items: Setting[] }>('GET', 'api/settings').then((r) => r.items ?? []),
  saveSettings: (values: Record<string, string>) => call<{ items: Setting[] }>('PUT', 'api/settings', { values }).then((r) => r.items),
}
