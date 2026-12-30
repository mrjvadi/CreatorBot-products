// Lane H: user uploads with an admin approval queue. Shapes mirror
// internal/web/uploads.go's wire views (see docs/lane-h.md "API").
//
// This page needs the stable `reason` of a refusal, and the `request` an
// `already_decided` answer carries; core.ts's call() keeps only the `error`
// sentence, so the page has this thin wrapper (same fetch conventions).

import type { EmojiSpan } from '@kit/emoji'

export type UploadStatus = 'pending' | 'approved' | 'rejected'

export type UploadRequest = {
  id: number
  telegram_id: number
  name: string
  username: string
  kind: string
  size: number
  caption: string
  /** The custom emoji inside caption. */
  emoji?: EmojiSpan[]
  status: UploadStatus
  // spam | inappropriate | duplicate | other | ''
  reason: string
  code_slug?: string
  decided_by?: number
  decided_at?: string
  created_at: string
  can_preview: boolean
  foreign_token: boolean
}

export type UploadList = {
  enabled: boolean
  status: UploadStatus
  pending_total: number
  items: UploadRequest[]
  // '' on the last page
  next: string
}

export type ApproveResult = { request: UploadRequest; code: { id: string; slug: string }; archived: boolean; archive: 'off' | 'ok' | 'failed'; notified: boolean }
export type RejectResult = { request: UploadRequest; notified: boolean }

export type UploadSettings = {
  on: boolean
  daily_cap: number
  max_mb: number
  min_daily_cap: number
  max_daily_cap: number
  min_max_mb: number
  max_max_mb: number
  queue_max: number
}

export type UploadBan = { telegram_id: number; banned_by: number; reason: string; created_at: string }

export class UploadError extends Error {
  constructor(
    public status: number,
    message: string,
    public reason: string,
    public request?: UploadRequest,
  ) {
    super(message)
  }
}

async function go<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: 'same-origin',
  })
  if (res.status === 204) return undefined as T
  const text = await res.text()
  let data: Record<string, unknown> | null = null
  try {
    const parsed: unknown = text ? JSON.parse(text) : null
    if (parsed && typeof parsed === 'object') data = parsed as Record<string, unknown>
  } catch {
    // A non-JSON body is the hub or a proxy speaking, not the API.
  }
  if (!res.ok) {
    const msg =
      typeof data?.error === 'string'
        ? data.error
        : res.status === 401
          ? 'Your login has expired; reload the page to sign in again.'
          : res.status === 403
            ? 'You do not have permission for this'
            : res.status === 502
              ? 'The bot is not reachable'
              : `Error (${res.status})`
    throw new UploadError(res.status, msg, typeof data?.reason === 'string' ? data.reason : '', data?.request as UploadRequest | undefined)
  }
  return data as T
}

export const uploadsApi = {
  list: (status: UploadStatus, cursor = '') =>
    go<UploadList>('GET', `api/uploads?status=${status}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`),
  approve: (id: number) => go<ApproveResult>('POST', `api/uploads/${id}/approve`),
  reject: (id: number, reason: string) => go<RejectResult>('POST', `api/uploads/${id}/reject`, { reason }),
  sendMe: (id: number) => go<{ sent: boolean }>('POST', `api/uploads/${id}/send-me`),

  settings: () => go<UploadSettings>('GET', 'api/uploads/settings'),
  saveSettings: (u: { on?: boolean; daily_cap?: number; max_mb?: number }) => go<UploadSettings>('PUT', 'api/uploads/settings', u),

  bans: () => go<{ bans: UploadBan[] }>('GET', 'api/uploads/bans'),
  ban: (telegram_id: number, reason: string) => go<UploadBan>('POST', 'api/uploads/bans', { telegram_id, reason: reason || undefined }),
  unban: (telegram_id: number) => go<void>('DELETE', `api/uploads/bans/${telegram_id}`),
}
