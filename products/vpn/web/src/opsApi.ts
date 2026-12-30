// The API of security and operations (Go: internal/web/api_tokens.go, api_ops.go).
import { ApiError, call } from './api'

export type ApiToken = {
  id: number
  name: string
  prefix: string
  perms: string[]
  read_only: boolean
  created_by: number
  created_at: string
  expires_at: string | null
  last_used_at: string | null
}
export type Endpoint = { method: string; path: string; perm: string; fa: string; en: string; example: string }
export type TokenInfo = { items: ApiToken[]; base_url: string; scopes: string[]; endpoints: Endpoint[] }
export type NewToken = { name: string; perms: string[]; read_only: boolean; days: number }
export type Backup = { has_passphrase: boolean; every_hours: number; last_sent_at: string | null; last_error: '' | 'build' | 'too_big' | 'send' | 'interrupted' | 'stopped' }
export type PanelNow = {
  id: number
  name: string
  kind: string
  enabled: boolean
  up: boolean
  error: string
  millis: number
  accounts: number
  online: number | null
  used_bytes: number
}
export type ShareAlert = { service_id: number; account: string; user_id: number; addresses: number; at: string }
export type Monitor = { at: string; panels: PanelNow[]; alerts: ShareAlert[] }
export type Setup = { done: boolean; steps: { panel: boolean; location: boolean; product: boolean; payment: boolean; purchase: boolean } }
export type Announcement = { on: boolean; text: string; until: string | null; shown?: boolean }

export const ops = {
  tokens: () => call<TokenInfo>('GET', 'api/tokens'),
  createToken: (b: NewToken) => call<{ token: ApiToken; secret: string }>('POST', 'api/tokens', b),
  revokeToken: (id: number) => call<{ ok: boolean }>('DELETE', `api/tokens/${id}`),
  backup: () => call<Backup>('GET', 'api/backup'),
  saveBackup: (every_hours: number, passphrase: string) => call<Backup>('PUT', 'api/backup', { every_hours, passphrase }),
  /** The file comes as a binary body, so it does not go through `call`. */
  downloadBackup: async (): Promise<{ name: string; blob: Blob }> => {
    const res = await fetch('api/backup/download', { method: 'POST', credentials: 'same-origin' })
    if (!res.ok) {
      const data = (await res.json().catch(() => null)) as { error?: string } | null
      throw new ApiError(res.status, data?.error ?? 'Something went wrong')
    }
    const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? 'vpn-backup.age'
    return { name, blob: await res.blob() }
  },
  monitor: () => call<Monitor>('GET', 'api/monitor'),
  setup: () => call<Setup>('GET', 'api/setup'),
  announcement: () => call<Announcement>('GET', 'api/announcement'),
  saveAnnouncement: (b: Announcement) => call<Announcement>('PUT', 'api/announcement', { on: b.on, text: b.text, until: b.until }),
}
