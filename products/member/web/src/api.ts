// The member bot's API client. Shapes mirror the Go side (internal/web).
import { createApi } from '@kit/api'
import { LINK_ERRORS, type Source } from '@kit/features'
import { createPairing } from '@kit/pairing'

export { ApiError } from '@kit/api'

// Server error codes → English sentences (dictionary keys, translated in i18n/errors.ts).
const CODES: Record<string, string> = {
  ...LINK_ERRORS,
  not_found: 'Not found',
  invalid: 'The value is not valid',
  exists: 'This person is already an admin',
  cannot_change: 'You may only give or take what you hold yourself',
  owner_fixed: 'The owner cannot be changed',
  not_yourself: 'You cannot remove yourself',
  telegram_unavailable: 'Telegram did not answer. Try again in a moment.',
  conflict: 'Someone changed this at the same time. Reload and try again.',
  no_key: 'The bot has no encryption key set, so it cannot keep pairing keys',
  forbidden: 'You do not have permission for this',
  internal: 'Something went wrong',
}

export const { call } = createApi({ codes: CODES })
export const pairing = createPairing(call)

export type Perms = { channels: boolean; bots: boolean; stats: boolean; admins: boolean; settings: boolean }
export type Me = { telegram_id: number; owner: boolean; perms: Perms; instance: string; bot_username: string; bus: boolean; bot_lang: string }

export type Day = { day?: string; joined: number; left: number; requested: number }
export type Channel = {
  chat_id: number
  title: string
  username: string
  invite_url: string
  /** Who provides the join link; `link_url` is the stored one, empty when there is none. */
  link_source: Source
  link_url: string
  state: 'ok' | 'lost'
  reason: string
  accept_requests: boolean
  rights: { invite_users: boolean; post_messages: boolean; edit_messages: boolean; delete_messages: boolean }
  today: Day
  lost_at: string | null
  created_at: string
}
export type ChannelList = { items: Channel[]; stats_off: boolean }
export type ChannelChange = { accept_requests?: boolean; link_source?: Source; link_url?: string; renew_link?: boolean }
/** `public` is set when the bot could not invite and the public address was stored. */
export type ChannelSaved = { channel: Channel; public: boolean }
export type Attention =
  | { kind: 'channel_lost'; chat_id: number; title: string; reason: string }
  | { kind: 'link_error'; username: string; code: string }
export type Dashboard = {
  channels: { total: number; ok: number; lost: number }
  bots_connected: number
  bus: boolean
  today: Day
  days: Day[]
  attention: Attention[]
  /** Statistics are switched off: the numbers above are empty on purpose. */
  stats_off?: boolean
}
export type Stats = { days: Required<Day>[]; totals: Day; links: { chat_id: number; name: string; joined: number }[]; off?: boolean }
export type Admin = { telegram_id: number; owner: boolean; perms: Perms }
export type Setting = { key: string; default: boolean; value: string; on: boolean }

const id = (chatID: number) => encodeURIComponent(String(chatID))

export const api = {
  me: () => call<Me>('GET', 'api/me'),
  dashboard: () => call<Dashboard>('GET', 'api/dashboard').then((d) => ({ ...d, days: d.days ?? [], attention: d.attention ?? [] })),
  stats: (days: number, chat: number | null) => call<Stats>('GET', `api/stats?days=${days}` + (chat === null ? '' : `&chat=${id(chat)}`)).then((r) => ({ ...r, days: r.days ?? [], links: r.links ?? [] })),

  channels: () => call<ChannelList>('GET', 'api/channels').then((r) => ({ items: r.items ?? [], stats_off: r.stats_off === true })),
  patchChannel: (chat: number, change: ChannelChange) => call<ChannelSaved>('PATCH', `api/channels/${id(chat)}`, change),
  recheck: (chat: number) => call<{ channel: Channel }>('POST', `api/channels/${id(chat)}/recheck`).then((r) => r.channel),

  admins: () => call<{ items: Admin[] }>('GET', 'api/admins').then((r) => r.items ?? []),
  addAdmin: (telegramID: number, perms: Perms) => call<{ admin: Admin }>('POST', 'api/admins', { telegram_id: telegramID, perms }),
  patchAdmin: (telegramID: number, perms: Partial<Perms>) => call<{ admin: Admin }>('PATCH', `api/admins/${telegramID}`, { perms }),
  removeAdmin: (telegramID: number) => call<{ ok: boolean }>('DELETE', `api/admins/${telegramID}`),

  settings: () => call<{ items: Setting[] }>('GET', 'api/settings').then((r) => r.items ?? []),
  saveSettings: (values: Record<string, string>) => call<{ items: Setting[] }>('PUT', 'api/settings', { values }).then((r) => r.items ?? []),
}
