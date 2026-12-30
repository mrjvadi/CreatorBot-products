// Members, stats, status and broadcasts. Shapes mirror internal/web/{stats,members,broadcast,ops}.go.

import { call } from './core'

export type UserStats = { total: number; active_7d: number; active_30d: number; new_today: number; blocked: number; banned: number }
export type DeliveryStats = { today: number; d7: number; d30: number; total: number }
export type CodeStats = { total: number; enabled: number; files: number }

export type Stats = {
  users: UserStats
  deliveries: DeliveryStats
  codes: CodeStats
  daily: { day: string; count: number }[]
  top_codes: { slug: string; title: string; count: number }[]
  open_broadcasts: number
  // Lane H: files users sent that wait for approval (0 unless the admin holds `codes`).
  pending_uploads: number
  uploads_on: boolean
}

export type Member = {
  telegram_id: number
  first_seen_at: string
  last_seen_at: string
  blocked: boolean
  banned: boolean
  banned_at: string | null
  banned_by?: number
  ban_reason?: string
  downloads: number
}

export type MemberFilter = '' | 'banned' | 'blocked'

export type BotStatus = {
  bot: {
    signal: boolean
    version: string
    host: string
    pid: number
    started_at: string
    seen_at: string
    uptime_s: number
    in_flight: number
    handled: number
    last_update: string
    updates_last_minute: number
    updates_last_hour: number
    rate_limited: boolean
    retry_until: string
    limits_last_hour: number
    limits_total: number
    last_error: string
    last_error_at: string
    cpu_percent: number
    rss_bytes: number
    goroutines: number
    go_version: string
  }
  paused: boolean
  deps: { name: string; ok: boolean; latency_ms: number; error?: string }[]
  queues: { auto_deletes: number; broadcast_deletes: number; open_broadcasts: number }
  now: string
}

export type MembersPage = {
  items: Member[]
  total: number
  page: number
  pages: number
  per_page: number
  stats: UserStats
}

export type Broadcast = {
  id: number
  text: string
  button_title: string
  button_url: string
  auto_delete_minutes: number
  status: 'queued' | 'running' | 'done' | 'cancelled'
  created_by: number
  created_at: string
  started_at: string | null
  finished_at: string | null
  total: number
  sent: number
  failed: number
  blocked: number
}

export type BroadcastCreate = {
  text: string
  button_title: string
  button_url: string
  auto_delete_minutes: number
}

export const insights = {
  stats: () => call<Stats>('GET', 'api/stats'),
  members: (q: string, filter: MemberFilter, page: number) =>
    call<MembersPage>('GET', `api/users?q=${encodeURIComponent(q)}&filter=${filter}&page=${page}`),
  member: (id: number) => call<Member>('GET', `api/users/${id}`),
  ban: (id: number, reason: string) => call<Member>('POST', `api/users/${id}/ban`, { reason }),
  unban: (id: number) => call<Member>('POST', `api/users/${id}/unban`),
  message: (id: number, text: string) => call<void>('POST', `api/users/${id}/message`, { text }),
  status: () => call<BotStatus>('GET', 'api/status'),
  pause: (paused: boolean) => call<{ paused: boolean }>('POST', 'api/status/pause', { paused }),
  broadcasts: () => call<Broadcast[]>('GET', 'api/broadcasts'),
  createBroadcast: (b: BroadcastCreate) => call<Broadcast>('POST', 'api/broadcasts', b),
  cancelBroadcast: (id: number) => call<Broadcast[]>('POST', `api/broadcasts/${id}/cancel`),
}
