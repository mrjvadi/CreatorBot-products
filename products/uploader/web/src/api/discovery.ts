// Texts, bulk tools, reports, audit log and per-person deliveries (Lane D).
// Shapes mirror internal/web/{texts,tools,reports}.go.

import { call } from './core'

export type TextKind = 'text' | 'label' | 'toggle' | 'number' | 'lines'
export type TextItem = {
  key: string
  group: 'messages' | 'menu' | 'start' | 'features'
  /** The menu button a label or switch belongs to. */
  sub?: string
  label: string
  hint?: string
  kind: TextKind
  default: string
  override: string
  overridden: boolean
  max?: number
}
export type TextsView = { items: TextItem[] }

export type ToolsView = {
  codes: number
  counted_deliveries: number
  phrases: Record<'protect' | 'autodelete' | 'delete_all' | 'reset_downloads', string>
  max_autodelete_seconds: number
}

export type ReportItem = {
  id: number
  slug: string
  reporter: number
  created_at: string
  open: boolean
  action?: string
  handled_by?: number
  handled_at?: string
}
export type ReportAction = 'dismiss' | 'delete_code' | 'ban_reporter'

export type AuditRow = { id: number; actor: number; action: string; target: string; detail: string; at: string }

export type UserDelivery = { slug: string; title: string; counted: number; total: number; last: string }

export const menuApi = {
  list: () => call<TextsView>('GET', 'api/menu'),
  save: (values: Record<string, string>) => call<TextsView>('PUT', 'api/menu', { values }),
  reset: (key: string) => call<TextsView>('DELETE', `api/menu/${encodeURIComponent(key)}`),
}

export const toolsApi = {
  get: () => call<ToolsView>('GET', 'api/tools'),
  protect: (on: boolean, confirm: string) => call<{ changed: number }>('POST', 'api/tools/protect', { on, confirm }),
  autodelete: (seconds: number, confirm: string) => call<{ changed: number }>('POST', 'api/tools/autodelete', { seconds, confirm }),
  deleteAll: (confirm: string) => call<{ changed: number }>('POST', 'api/tools/delete-all', { confirm }),
  resetDownloads: (confirm: string) => call<{ changed: number }>('POST', 'api/tools/reset-downloads', { confirm }),
}

export const reportsApi = {
  list: (all: boolean) => call<{ reports: ReportItem[] }>('GET', `api/reports?status=${all ? 'all' : 'open'}`),
  handle: (id: number, action: ReportAction) => call<ReportItem>('POST', `api/reports/${id}/handle`, { action }),
}

export const auditApi = {
  list: (before = 0) => call<{ rows: AuditRow[] }>('GET', `api/audit?limit=50${before ? `&before=${before}` : ''}`),
}

export const userDeliveriesApi = {
  list: (id: number) => call<{ deliveries: UserDelivery[] }>('GET', `api/users/${id}/deliveries`),
  reset: (id: number, slug?: string) => call<{ changed: number }>('POST', `api/users/${id}/reset-downloads`, slug ? { slug } : {}),
}
