// Lane G: the storage channel, backup and restore. Shapes mirror
// internal/web/backup.go's wire views exactly (storageSettingsView,
// restoreView, backupRunView, restoreRunView — see docs/lane-g.md "Panel
// API" for the routes). The backup file itself (GET /api/backup) is not JSON
// a page reads; it is a download, linked directly as `api/backup`.

import { ApiError, call } from './core'

export type StorageStats = {
  items: number
  with_copy: number
  without_copy: number
  foreign_without_copy: number
  foreign_with_copy: number
  other_chat: number
  // References a delivery could not read last time; kept, never deleted by delivery.
  missing_copy: number
}

export type StorageView = {
  chat: number
  stats: StorageStats
  can_check_rights: boolean
  can_sync: boolean
}

export type StorageSetResult = { chat: number; title?: string; copies: number; copies_unused: number }

export type StorageSyncResult = {
  copied: number
  failed: number
  remaining: boolean
  // 0 when Telegram did not ask to slow down.
  retry_after_seconds: number
}

export type RestoreProblem = { kind: string; ref: string; reason: string }

// RestoreView is backup.go's restoreView (= store.RestoreResult).
export type RestoreView = {
  applied: boolean
  run_id?: number
  file_instance: string
  file_fingerprint: string
  token_match: boolean
  same_instance: boolean
  format: string
  file_codes: number
  codes_created: number
  codes_skipped: number
  codes_overwritten: number
  codes_invalid: number
  items: number
  items_stale: number
  items_via_storage: number
  refs_dropped: number
  // References kept that point outside this storage channel (inactive until it is set to that chat).
  refs_elsewhere: number
  storage_adopted: boolean
  folders_created: number
  locks_added: number
  plans_added: number
  discounts_set: number
  invitations_added: number
  settings_set: number
  admins_set: number
  problems: RestoreProblem[]
}

export type BackupRun = {
  id: number
  source: 'panel' | 'bot'
  codes: number
  items: number
  bytes: number
  created_by: number
  created_at: string
}

export type RestoreRun = {
  id: number
  taken_from: string
  token_match: boolean
  policy: 'skip' | 'overwrite'
  source: 'panel' | 'bot'
  codes_created: number
  codes_skipped: number
  codes_overwritten: number
  items_stale: number
  items_via_storage: number
  created_by: number
  created_at: string
}

export type BackupHistory = { backups: BackupRun[]; restores: RestoreRun[] }

// postFile sends a backup file as multipart/form-data. This is the only
// upload in the app and core.ts's call() speaks JSON bodies only, so it goes
// through fetch directly — with the same error handling, so a refusal reads
// the same here as everywhere else (backup.go's `error` sentence).
async function postFile<T>(path: string, file: File, fields?: Record<string, string>): Promise<T> {
  const form = new FormData()
  form.append('file', file)
  if (fields) for (const [k, v] of Object.entries(fields)) form.append(k, v)
  const res = await fetch(path, { method: 'POST', body: form, credentials: 'same-origin' })
  const text = await res.text()
  let data: unknown = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    // A non-JSON body is the hub or a proxy speaking, not the API.
  }
  if (!res.ok) {
    const obj = data && typeof data === 'object' ? (data as Record<string, unknown>) : null
    throw new ApiError(res.status, typeof obj?.error === 'string' ? obj.error : `Error (${res.status})`)
  }
  return data as T
}

export const backupApi = {
  storage: () => call<StorageView>('GET', 'api/settings/storage'),

  // setStorage(0) turns the channel off, no rights check needed (mirrors the
  // bot's /storage off). Turning it on can be refused, and call() already
  // surfaces the `error` sentence backup.go writes for each reason — it is
  // phrased for a renter to act on ("add it there and make it an admin
  // first"), so there is nothing to translate from `reason` here.
  setStorage: (chat: number) => call<StorageSetResult>('PUT', 'api/settings/storage', { chat }),

  forgetMissing: () => call<{ forgotten: number }>('POST', 'api/settings/storage/forget-missing'),

  sync: () => call<StorageSyncResult>('POST', 'api/settings/storage/sync'),

  // The preview is a dry run of a specific policy choice: items/items_stale/
  // items_via_storage only cover codes the restore creates or overwrites, so
  // a skip-policy preview says nothing about the items of a code that
  // already exists — exactly what "replace" is about to touch. The panel
  // calls this twice (skip and overwrite) so each confirm button states what
  // actually happens if it is pressed.
  previewRestore: (file: File, policy: 'skip' | 'overwrite') => postFile<RestoreView>('api/restore/preview', file, { policy }),
  applyRestore: (file: File, policy: 'skip' | 'overwrite', admins: boolean) =>
    postFile<RestoreView>('api/restore', file, { policy, admins: admins ? '1' : '0' }),

  history: () => call<BackupHistory>('GET', 'api/backup/history'),
}
