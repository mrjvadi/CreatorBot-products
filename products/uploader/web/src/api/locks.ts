// The lock library. Shapes mirror internal/web/locks.go.

import { call } from './core'

export type LockKind = 'chat' | 'link'
export type LockMode = 'mandatory' | 'optional'

export type LockStatsT = { sent: number; joined: number; inside: number; left: number }

export type LibLock = {
  id: number
  kind: LockKind
  mode: LockMode
  chat_id?: number
  title: string
  url: string
  /** 0: no cap. */
  member_cap: number
  /** People who joined since the lock was added (or the count was reset). */
  joins: number
  /** joins / cap, 0..1; 0 without a cap. */
  progress: number
  active: boolean
  /** '' (switched off by hand) or 'cap'. */
  off_reason: '' | 'cap'
  /** Codes that also require this chat on their own. */
  usage: number
  stats?: LockStatsT
  created_at: string
  /** A pending join request passes this lock. */
  join_request: boolean
  /** Join requests not seen joining; not part of joins. */
  requests: number
}

export type Library = {
  locks: LibLock[]
  leave_notice: boolean
  /** False when this build cannot verify a channel with Telegram. */
  can_check: boolean
  max_title: number
}

export type CheckedChat = { chat_id: number; type: string; title: string; url: string; auto_link: boolean }

export type AddLock = {
  kind: LockKind
  ref?: string
  mode?: LockMode
  title?: string
  url?: string
  member_cap?: number
}

export type PatchLock = {
  mode?: LockMode
  title?: string
  url?: string
  /** 0 removes the cap. */
  member_cap?: number
  active?: boolean
  reset_progress?: boolean
  join_request?: boolean
}

export const locksApi = {
  list: () => call<Library>('GET', 'api/locks'),
  check: (ref: string) => call<CheckedChat>('POST', 'api/locks/check', { ref }),
  add: (l: AddLock) => call<LibLock>('POST', 'api/locks', l),
  patch: (id: number, p: PatchLock) => call<LibLock>('PATCH', `api/locks/${id}`, p),
  remove: (id: number) => call<{ ok: boolean }>('DELETE', `api/locks/${id}`),
  setLeaveNotice: (leave_notice: boolean) => call<{ leave_notice: boolean }>('PUT', 'api/locks/settings', { leave_notice }),
}
