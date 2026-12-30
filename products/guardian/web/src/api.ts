// The guardian's own API (internal/web) and the two things the OWNER'S BROWSER
// does with other bots on the same origin: the hub's list of the owner's bots
// and the uploader's own API (/bots/<instance>/api/...). The containers never
// talk to each other; the browser writes the pairing to both sides.

import { createApi } from '@kit/api'
import { LINK_ERRORS } from '@kit/features'
import { createLocksApi, LOCK_ERRORS } from '@kit/forcejoin/api'

export { ApiError } from '@kit/api'

// Server error codes → English sentences (dictionary keys, translated in i18n).
const CODES: Record<string, string> = {
  ...LINK_ERRORS,
  not_found: 'Not found',
  conflict: 'This already exists',
  invalid: 'The value is not valid',
  no_key: 'The host has no encryption key, so uploaders cannot be connected yet',
  already_connected: 'This bot is already connected',
  cannot_ban_admin: 'An admin cannot be banned',
  cannot_grant: 'You can only give permissions you hold yourself',
  owner_fixed: 'The owner cannot be changed',
  not_yourself: 'You cannot remove yourself',
  ...LOCK_ERRORS,
  forbidden: 'You do not have permission for this',
  internal: 'Something went wrong',
}

export const { call } = createApi({ codes: CODES })

// ── types ──────────────────────────────────────────────────────────────────

export type Perms = { targets: boolean; locks: boolean; texts: boolean; users: boolean; admins: boolean; stats: boolean }
export type Me = { telegram_id: number; owner: boolean; perms: Perms; instance: string; bot_username: string; bot_lang: string }
export type Admin = { telegram_id: number; owner: boolean; perms: Perms }

export type Target = {
  id: number
  kind: 'uploader' | 'external'
  label: string
  bot_username: string
  uploader_instance?: string
  connected: boolean
  connected_at?: string
  enabled: boolean
  key_id?: number
  codes: number
  /** Where forced-channel membership is checked: exactly one place. */
  membership: 'guardian' | 'uploader'
}
export type Pairing = { guardian_username: string; key_id: number; key: string; code: string; check_locks: boolean }

export type GCode = {
  id: number
  code: string
  link: string
  target_id: number
  slug: string
  title: string
  entered: number
  sent: number
  created_at: string
  updated_at: string
  created?: boolean
}

export type Setting = { key: string; kind: 'toggle' | 'number'; default: string; value: string; max: number; min: number; fa: string; en: string }


export type GUser = { telegram_id: number; first_seen: string; last_seen: string; verified: boolean; banned: boolean; ban_reason?: string }

export type Day = { day: string; entered: number; sent: number; refused: number; reasons?: Record<string, number> }
export type Totals = { entered: number; sent: number; refused: number; reasons: Record<string, number> }
export type Stats = { days: Day[]; last7: Totals; last14: Totals; users: { total: number; banned: number; active7: number }; off?: boolean }

export type StatusInfo = {
  snapshot?: { signal: boolean; version: string; uptime_s: number; rss_bytes: number; updates_last_minute: number; rate_limited: boolean; last_error: string }
  deps: { name: string; ok: boolean }[]
}

const enc = encodeURIComponent

export const api = {
  me: () => call<Me>('GET', 'api/me'),
  stats: (days = 14) => call<Stats>('GET', `api/stats?days=${days}`),
  status: () => call<StatusInfo>('GET', 'api/status'),

  targets: () => call<{ items: Target[]; guardian: string }>('GET', 'api/targets').then((r) => r.items ?? []),
  addUploader: (body: { label: string; bot_username: string; instance: string }) =>
    call<{ target: Target; pairing: Pairing }>('POST', 'api/targets', { kind: 'uploader', ...body }),
  addExternal: (body: { label: string; bot_username: string }) => call<{ target: Target }>('POST', 'api/targets', { kind: 'external', ...body }),
  patchTarget: (id: number, body: { label?: string; enabled?: boolean; membership?: 'guardian' | 'uploader' }) => call<{ target: Target }>('PATCH', `api/targets/${id}`, body),
  deleteTarget: (id: number) => call<{ ok: boolean }>('DELETE', `api/targets/${id}`),
  pairing: (id: number) => call<{ target: Target; pairing: Pairing }>('POST', `api/targets/${id}/pairing`),
  rotate: (id: number) => call<{ target: Target; pairing: Pairing }>('POST', `api/targets/${id}/rotate`),
  connected: (id: number) => call<{ target: Target }>('POST', `api/targets/${id}/connected`),

  codes: (p: { q?: string; target?: number; limit?: number; offset?: number }) => {
    const u = new URLSearchParams()
    if (p.q) u.set('q', p.q)
    if (p.target) u.set('target', String(p.target))
    u.set('limit', String(p.limit ?? 50))
    u.set('offset', String(p.offset ?? 0))
    return call<{ items: GCode[]; total: number }>('GET', `api/codes?${u}`)
  },
  addCodes: (target_id: number, items: { slug: string; title: string }[], code?: string) =>
    call<{ items: GCode[] }>('POST', 'api/codes', { target_id, items, ...(code ? { code } : {}) }),
  patchCode: (id: number, body: { target_id?: number; slug?: string; title?: string }) => call<{ code: GCode }>('PATCH', `api/codes/${id}`, body),
  deleteCode: (id: number) => call<{ ok: boolean }>('DELETE', `api/codes/${id}`),

  /** `off`: the lock feature is switched off, so nobody is checked. */
  locks: createLocksApi(call).locks,


  settings: () => call<{ items: Setting[] }>('GET', 'api/settings').then((r) => r.items ?? []),
  saveSettings: (values: Record<string, string>) => call<{ items: Setting[] }>('PUT', 'api/settings', { values }).then((r) => r.items ?? []),

  users: (p: { q?: string; banned?: boolean; offset?: number }) => {
    const u = new URLSearchParams({ limit: '30', offset: String(p.offset ?? 0) })
    if (p.q) u.set('q', p.q)
    if (p.banned) u.set('banned', '1')
    return call<{ items: GUser[]; total: number }>('GET', `api/users?${u}`)
  },
  ban: (id: number, reason: string) => call<{ ok: boolean }>('POST', `api/users/${id}/ban`, { reason }),
  unban: (id: number) => call<{ ok: boolean }>('POST', `api/users/${id}/unban`),

  admins: () => call<{ items: Admin[] }>('GET', 'api/admins').then((r) => r.items ?? []),
  saveAdmin: (id: number, perms: Perms) => call<{ admin: Admin }>('PUT', `api/admins/${id}`, { perms }),
  removeAdmin: (id: number) => call<{ ok: boolean }>('DELETE', `api/admins/${id}`),
}

// ── the owner's other bots (same origin, through the hub) ──────────────────

// Where the hub is mounted: everything before "/bots/<instance>" in the URL.
export function hubPrefix(path = window.location.pathname): string {
  const m = path.match(/^(.*?)\/bots\/[^/]+/)
  return m ? (m[1] ?? '') : ''
}

export type HubBot = { instance: string; product: string; title: string }

/** The uploader's own API, as the PRODUCT contract for guardian pairing needs it. */
export type UploaderCode = { slug: string; title: string; enabled?: boolean; items?: number }
export type UploaderFolder = { id: string; title: string; parent_id: string; codes: number }
export type GuardianLink = { guardian_username: string; key_id: number; key: string; mode?: 'guardian_only' | 'both'; check_locks?: boolean }

const up = (instance: string, path: string) => `${hubPrefix()}/bots/${enc(instance)}/api/${path}`

export const hub = {
  bots: () => call<HubBot[]>('GET', `${hubPrefix()}/api/bots`),
  uploaderMe: (instance: string) => call<{ bot_username: string }>('GET', up(instance, 'me')),
  uploaderCodes: (instance: string, q: string, after: string, limit = 50) => {
    const u = new URLSearchParams({ limit: String(limit) })
    if (q) u.set('q', q)
    if (after) u.set('after', after)
    return call<{ items: UploaderCode[]; next: string; total: number }>('GET', up(instance, `codes?${u}`))
  },
  uploaderFolders: (instance: string) => call<{ folders: UploaderFolder[]; root_codes: number }>('GET', up(instance, 'folders')),
  uploaderFolderCodes: (instance: string, id: string) => call<UploaderCode[]>('GET', up(instance, `folders/${id ? enc(id) : 'root'}/codes`)),
  // NEW uploader endpoint (specified in products/guardian/README.md): the
  // guardian's key goes to the uploader from the owner's browser.
  putGuardian: (instance: string, body: GuardianLink) => call<{ guardian_username: string; key_id: number }>('PUT', up(instance, 'guardian'), body),
  /** The uploader's view of its guardian connections (never a key). */
  getGuardians: (instance: string) => call<{ connections: { guardian_username: string; key_id: number; mode: string; check_locks: boolean }[]; bot_username: string }>('GET', up(instance, 'guardian')),
  /** Change only mode / check_locks of an existing connection. */
  patchGuardian: (instance: string, guardian: string, body: { mode?: 'both' | 'guardian_only'; check_locks?: boolean }) =>
    call<{ guardian_username: string; check_locks: boolean }>('PATCH', up(instance, `guardian/${enc(guardian)}`), body),
  deleteGuardian: (instance: string, guardian: string) => call<void>('DELETE', up(instance, `guardian/${enc(guardian)}`)),
}
