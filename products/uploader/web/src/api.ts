// The API client. Every URL is relative ("api/…"), so the app works under
// whatever prefix the hub mounts this instance at; nothing here knows the
// instance id or the hub's address. Shapes mirror internal/web/web.go — a
// field added on one side is added on the other.

import type { EmojiSpan } from '@kit/emoji'

export type Perms = {
  codes: boolean
  settings: boolean
  admins: boolean
  users: boolean
  broadcast: boolean
  stats: boolean
}

export type Admin = {
  telegram_id: number
  owner: boolean
  perms: Perms
}

export type Me = Admin & { instance: string; bot_username: string; bank_sms: boolean }

// LockStats is how a lock performed: people sent to the chat, people who
// joined, people still inside, and (by subtraction) who left.
export type LockStats = { sent: number; joined: number; inside: number; left: number }

export type Lock = {
  chat_id: number
  title: string
  url: string
  stats?: LockStats
}

export type Item = {
  position: number
  kind: string
  caption: string
  /** The custom emoji inside caption. */
  emoji?: EmojiSpan[]
  stale: boolean
  /** link items: the address and the button text */
  url?: string
  button_text?: string
}

// PlatformSeat is a membership button the platform rents on this bot: always
// shown to users, never editable here. A reserved seat has no channel yet.
export type PlatformSeat = {
  chat_id?: number
  title: string
  url?: string
  main: boolean
  reserved: boolean
  offered: boolean // a seat the renter granted in settings (paid bots: all of them)
  stats?: LockStats
}

export type Code = {
  slug: string
  title: string
  enabled: boolean
  items: number
  has_password: boolean
  limit: number
  auto_delete_seconds?: number
  auto_delete_minutes?: number
  expires_at: string | null
  entitlement: string
  lock_count: number
  created_at: string
  updated_at: string
  // detail only
  locks?: Lock[]
  item_list?: Item[]
  platform: PlatformSeat[]
  stale: boolean
  /** The code's own link is closed; only named links work. */
  named_links_only?: boolean
}

export type CodeUpdate = {
  title: string
  enabled: boolean
  limit: number
  auto_delete_seconds?: number
  auto_delete_minutes?: number
  expires_at: string | null
  locks: Lock[]
  password?: string
  remove_password?: boolean
}

export type Slot = {
  chat_id: number
  join_url: string
  title: string
  sold: boolean
}

export type Settings = {
  welcome: string
  offered: number
  max_offered: number
  sold: Slot[]
  platform: PlatformSeat[]
  free: boolean
}

import { call } from './api/core'

// A code that arrives with null seats still renders.
const seats = (c: Code): Code => ({ ...c, platform: c.platform ?? [] })

export const api = {
  me: () => call<Me>('GET', 'api/me'),
  codes: () => call<Code[]>('GET', 'api/codes').then((l) => (l ?? []).map(seats)),
  code: (slug: string) => call<Code>('GET', `api/codes/${encodeURIComponent(slug)}`).then(seats),
  saveCode: (slug: string, u: CodeUpdate) => call<Code>('PUT', `api/codes/${encodeURIComponent(slug)}`, u),
  deleteCode: (slug: string) => call<void>('DELETE', `api/codes/${encodeURIComponent(slug)}`),
  settings: () => call<Settings>('GET', 'api/settings'),
  saveSettings: (u: { welcome?: string; offered?: number }) => call<Settings>('PUT', 'api/settings', u),
  admins: () => call<Admin[]>('GET', 'api/admins').then((l) => l ?? []),
  saveAdmin: (id: number, perms: Perms) => call<Admin[]>('PUT', `api/admins/${id}`, { perms }),
  removeAdmin: (id: number) => call<void>('DELETE', `api/admins/${id}`),
}

// The pieces other lanes build on, and the insights API, are re-exported so
// existing imports keep working. A lane adds api/<lane>.ts next to these and
// imports it directly; it never edits this file.
export { ApiError, call } from './api/core'
export * from './api/insights'
