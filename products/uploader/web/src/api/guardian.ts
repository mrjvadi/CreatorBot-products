// The guardian bot connection. Shapes mirror internal/web/guardian.go.
// The key is written by the guardian's panel; this app never sees it.

import { call } from './core'

export type GuardianMode = 'both' | 'guardian_only'

export type GuardianConn = {
  guardian_username: string
  key_id: number
  mode: GuardianMode
  /** true: this bot checks its own forced-join locks for a ticket too. */
  check_locks: boolean
  /** The @name of this bot the tickets are signed for. */
  target_username: string
  connected_at: string
}

export type GuardianList = { connections: GuardianConn[]; bot_username: string }

export const guardianApi = {
  list: () => call<GuardianList>('GET', 'api/guardian'),
  patch: (username: string, p: { mode?: GuardianMode; check_locks?: boolean }) => call<GuardianConn>('PATCH', `api/guardian/${encodeURIComponent(username)}`, p),
  remove: (username: string) => call<void>('DELETE', `api/guardian/${encodeURIComponent(username)}`),
}
