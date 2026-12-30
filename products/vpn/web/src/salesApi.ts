// The sales screens' calls: plan templates, custom plan, trial and broadcasts (codes and invitations: @kit).
import { call, type Order } from './api'

export type Template = { gb: number; days: number; title: string }
export type ImportTemplates = { gb: number[]; category_id: number | null; location_ids: number[]; price_per_gb_minor: number; currency: string }
export type CustomPlan = { enabled: boolean; gb_price_minor: number; day_price_minor: number; gb_min: number; gb_max: number; days_min: number; days_max: number }
export type Trial = { enabled: boolean; mb: number; hours: number; per_user: number; location_id: number }
export type Active<T> = T & { active: boolean }
export type Audience = 'all' | 'active' | 'expired' | 'never'
export type Message = { text: string; button_title: string; button_url: string }
export type BroadcastOptions = { pin: boolean; parse_html: boolean; auto_delete_minutes: number }
export type Broadcast = Message & {
  id: number
  kind: 'text' | 'copy' | 'forward'
  pin: boolean
  auto_delete_minutes: number
  messages: number
  deleted: number
  delete_requested_at: string | null
  audience: Audience
  status: 'awaiting' | 'ready' | 'running' | 'paused' | 'done' | 'cancelled' | 'failed'
  reason: string
  wait_until: string | null
  created_at: string
  finished_at: string | null
  total: number
  left: number
  sent: number
  failed: number
  blocked: number
  unknown: number
}
export type Broadcasts = { items: Broadcast[]; audiences: Record<Audience, number> }
export type Move = 'pause' | 'resume' | 'cancel' | 'confirm' | 'delete-messages'

export const sales = {
  templates: () => call<{ items: Template[] }>('GET', 'api/plan-templates').then((r) => r.items),
  importTemplates: (b: ImportTemplates) => call<{ created: number[]; skipped: string[] }>('POST', 'api/plan-templates/import', b),

  custom: () => call<Active<CustomPlan>>('GET', 'api/sales/custom'),
  saveCustom: (b: CustomPlan) => call<Active<CustomPlan>>('PUT', 'api/sales/custom', b),
  trial: () => call<Active<Trial>>('GET', 'api/sales/trial'),
  saveTrial: (b: Trial) => call<Active<Trial>>('PUT', 'api/sales/trial', b),
  orderQueue: () => call<{ items: Order[] }>('GET', 'api/orders?queue=1&limit=50').then((r) => r.items),

  broadcasts: () => call<Broadcasts>('GET', 'api/broadcasts'),
  preview: (m: Message) => call<{ ok: boolean }>('POST', 'api/broadcasts/preview', m),
  startBroadcast: (b: Message & BroadcastOptions & { key: string; audience: Audience }) => call<{ broadcast: Broadcast }>('POST', 'api/broadcasts', b),
  draftBroadcast: (b: Message & BroadcastOptions & { kind: 'copy' | 'forward'; audience: Audience }) =>
    call<{ broadcast: Broadcast }>('POST', 'api/broadcasts/draft', b),
  moveBroadcast: (id: number, to: Move) => call<{ broadcast: Broadcast }>('POST', `api/broadcasts/${id}/${to}`),
}
