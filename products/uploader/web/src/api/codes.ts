// Code authoring API (Lane A). Mirrors internal/web/codes_edit.go.

import type { Code, LockStats } from '../api'
import { call } from './core'

const enc = encodeURIComponent
const base = (slug: string) => `api/codes/${enc(slug)}`

export type CodePageResult = { items: Code[]; next: string; total: number }

export type AttachResult = {
  waiting: boolean
  /** false: the bot could not message the admin; they must open it and press Start */
  notified: boolean
  /** false: this deployment cannot take files from the panel */
  available: boolean
}

export type AttachStatus = { waiting: boolean; available: boolean; items: number; updated_at: string }

export type SendMeResult = { sent: number; skipped: number; failed: number }

export type CodeNumbers = {
  total: number
  unique_users: number
  last_24h: number
  last_7d: number
  last_30d: number
  first_at: string | null
  last_at: string | null
  daily: { day: string; count: number }[]
  locks: { chat_id: number; title: string; url: string; stats?: LockStats }[]
}

export const codesApi = {
  list: (q: string, after: string, limit = 30) => {
    const p = new URLSearchParams()
    if (q) p.set('q', q)
    if (after) p.set('after', after)
    p.set('limit', String(limit))
    return call<CodePageResult>('GET', `api/codes?${p}`)
  },
  create: (body: { slug?: string; title?: string; attach?: boolean; folder_id?: string }) => call<Code & { attach?: AttachResult }>('POST', 'api/codes', body),
  prefix: () => call<{ prefix: string }>('GET', 'api/settings/code-prefix'),
  setPrefix: (prefix: string) => call<{ prefix: string }>('PUT', 'api/settings/code-prefix', { prefix }),

  attachRequest: (slug: string) => call<AttachResult>('POST', `${base(slug)}/items/attach-request`),
  attachCancel: (slug: string) => call<void>('DELETE', `${base(slug)}/items/attach-request`),
  attachStatus: (slug: string) => call<AttachStatus>('GET', `${base(slug)}/attach-status`),

  reorder: (slug: string, order: number[]) => call<Code>('PUT', `${base(slug)}/items/order`, { order }),
  setCaption: (slug: string, position: number, caption: string) => call<Code>('PUT', `${base(slug)}/items/${position}`, { caption }),
  addLink: (slug: string, body: { url: string; text?: string; caption?: string }) => call<Code>('POST', `${base(slug)}/items/link`, body),
  removeItem: (slug: string, position: number) => call<Code>('DELETE', `${base(slug)}/items/${position}`),

  rename: (slug: string, to: string) => call<Code>('PUT', `${base(slug)}/slug`, { slug: to }),
  sendMe: (slug: string) => call<SendMeResult>('POST', `${base(slug)}/send-me`),
  stats: (slug: string) => call<CodeNumbers>('GET', `${base(slug)}/stats`),
}

/** The t.me link that opens the bot with the code filled in; '' without a bot name. */
export function deepLink(botUsername: string, slug: string): string {
  const u = botUsername.replace(/^@/, '')
  return u ? `https://t.me/${u}?start=${enc(slug)}` : ''
}
