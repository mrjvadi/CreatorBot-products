// Bringing files in. Shapes mirror internal/web/intake.go.

import { call } from './core'

export type ImportMode = 'one' | 'each'
export type ImportState = 'running' | 'done' | 'cancelled' | 'failed'
export type ImportReason =
  | ''
  | 'not_a_channel'
  | 'bot_not_admin'
  | 'user_not_admin'
  | 'protected'
  | 'lost_access'
  | 'unreachable'
  | 'no_permission'

export type ImportJob = {
  id: number
  state: ImportState
  reason: ImportReason
  source: string
  /** Empty until the bot has checked the channel. */
  title: string
  mode: ImportMode
  first: number
  last: number
  total: number
  read: number
  found: number
  imported: number
  skipped: number
  failed: number
  codes: number
  created_at: string
}

export type Grouping = { on: boolean; window: number; min_window: number; max_window: number }
export type Intake = { grouping: Grouping; job: ImportJob | null }

export const intakeApi = {
  get: () => call<Intake>('GET', 'api/intake'),
  saveGrouping: (on: boolean, window: number) => call<Grouping>('PUT', 'api/intake/grouping', { on, window }),
  start: (first: string, last: string, mode: ImportMode) => call<ImportJob>('POST', 'api/intake/import', { first, last, mode }),
  cancel: (id: number) => call<void>('POST', `api/intake/import/${id}/cancel`),
}
