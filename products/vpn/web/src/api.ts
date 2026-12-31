// The VPN bot's API client. Shapes mirror the Go side (internal/web).
import type { ServiceSub } from './pages/subs/api'
import { ApiError, createApi } from '@kit/api'
import { LINK_ERRORS } from '@kit/features'
import { LOCK_ERRORS } from '@kit/forcejoin/api'

export { ApiError }

// The server answers a refusal in Persian already; show that text. These
// codes cover only what has no text of its own.
const CODES: Record<string, string> = {
  ...LINK_ERRORS,
  ...LOCK_ERRORS,
  not_found: 'Not found',
  forbidden: 'You do not have permission for this',
  internal: 'Something went wrong',
}

export const { call } = createApi({ codes: CODES, showServerText: true })

/** The bot’s own web address, and whether its subscription page is served there. */
export type OwnAddress = { public_url?: string; page_on?: boolean; page_off?: boolean }
/** The outgoing server panels are reached through; off: they are reached directly. */
export type Outgoing = { on: boolean; address: string; stay: boolean; up: boolean; plain: string[] }
export type Perms = { panels: boolean; catalog: boolean; users: boolean; payments: boolean; stats: boolean; settings: boolean; admins: boolean; read_only?: boolean }
export type Me = { telegram_id: number; owner: boolean; perms: Perms; instance: string; bot_username: string; bot_lang: string }
export type Money = Record<string, number>

export type Summary = { services: Record<string, number>; waiting_receipts: number; sales_today: Money; sales_7d: Money; wallet_held: Money }

export type PanelKind = 'marzban' | 'marzneshin' | 'xui' | 'hiddify' | 'pasarguard' | 'manual'
export type Panel = {
  id: number
  name: string
  kind: PanelKind
  host: string
  inbounds: string[]
  sub_base_url: string
  insecure_tls: boolean
  cert_pinned: boolean
  plain_http: boolean
  enabled: boolean
  health: string
  health_error: string
  health_checked_at: string | null
  fail_streak: number
  has_credentials: boolean
  link_host: string
  link_from: string
  /** Sales from this panel carry no subscription link. */
  no_links: boolean
  stock: { free: number; held: number; retired: number } | null
}
export type PanelBody = {
  name: string
  kind?: PanelKind
  base_url?: string
  username?: string
  password?: string
  token?: string
  web_base_path?: string
  sub_base_url: string
  insecure_tls: boolean
  enabled: boolean
  link_host?: string
  link_from?: string
}
/** What «تست اتصال» found: a code to act on, a Persian sentence, and the panel's inbounds (3x-ui). */
export type XuiInbound = { id: number; remark: string; protocol: string; port: number; enable: boolean; clients: number }
export type ConnectResult = {
  code: string
  message: string
  inbounds: XuiInbound[]
  /** 3x-ui only: what the panel reports about its subscription address. */
  sub_state?: 'ok' | 'off' | 'unknown'
  sub_url?: string
  sub_domain?: boolean
  configs?: boolean
}
export type StockResult = { added: number; duplicates: number; skipped: number; stock: { free: number; held: number; retired: number } }

export type Location = { id: number; label: string; sort: number; visible: boolean; panel_ids: number[] }
// the panels of a location follow from its configs
export type LocationBody = Omit<Location, 'id' | 'panel_ids'>
export type Category = { id: number; title: string; sort: number; visible: boolean }
export type CategoryBody = Omit<Category, 'id'>
export type Product = {
  id: number
  category_id: number | null
  title: string
  volume_gb: number | null
  days: number
  price_minor: number
  currency: string
  user_limit: number
  visible: boolean
  sort: number
  location_ids: number[]
}
export type ProductBody = Omit<Product, 'id'>

export type User = {
  telegram_id: number
  username: string
  joined_at: string
  blocked: boolean
  service_count: number
  last_seen_at: string | null
  bot_blocked: boolean
  invited_by: number
  inviter_name: string
}
export type Ledger = { id: number; currency: string; delta: number; balance_after: number; reason: string; actor: number; note: string; at: string }
export type Service = {
  id: number
  user_id: number
  user_name: string
  product_title: string
  price_minor: number
  currency: string
  panel_id: number
  location: string
  username: string
  status: string
  volume_bytes: number
  used_bytes: number
  expires_at: string | null
  synced_at: string | null
  created_at: string
  note: string
  online_at: string | null
  online: boolean
  device_limit: number | null
  trial: boolean
}
/** What a panel software can do (Go: panel.Caps); the pages hide what is false. */
export type Caps = { online: boolean; last_seen: boolean; connected_ips: boolean; clear_ips: boolean; device_limit: boolean; on_hold: boolean; revoke_sub: boolean }
export type SvcPanel = { id: number; name: string; kind: PanelKind; caps: Caps }
export type SvcState = '' | 'active' | 'expired' | 'out_of_data' | 'ending_soon' | 'disabled' | 'online' | 'never_connected' | 'on_hold' | 'removed'
export type SvcSort = 'newest' | 'oldest' | 'expiry' | 'usage' | 'name' | 'seen'
export type SvcQuery = { state: SvcState; q: string; sort: SvcSort; panel: number; page: number; per: number }
export type SvcList = { items: Service[]; total: number; page: number; per: number; panels: SvcPanel[]; counts: Record<string, number> }
export type Live = { ok: boolean; code: string; status: string; used_bytes: number; online_at: string | null; online: boolean; ips: string[]; device_limit: number }
export type Activity = AuditEntry
export type SvcDetail = { service: Service; sub_url: string; configs: string[]; page_url?: string; has_qr: boolean; panel: SvcPanel; activity: Activity[]; revoked_at: string | null; live: Live | null; sub?: ServiceSub }
export type ActionType = 'enable' | 'disable' | 'add_gb' | 'reduce_gb' | 'add_days' | 'reset_usage' | 'revoke_sub' | 'clear_ips' | 'device_limit' | 'note' | 'delete' | 'message' | 'renew'
export type Action = { type: ActionType; key?: string; gb?: number; days?: number; limit?: number; note?: string; text?: string; on_panel?: boolean; product_id?: number }
export type ActionResult = { id: number; name: string; ok: boolean; changed: boolean; code: string; message: string }
export type BulkSelect = { ids: number[] } | { match: { state: SvcState; q: string; panel: number } }
export type BulkResult = { total: number; done: number; skipped: number; failed: number; more: boolean; items: ActionResult[] }
export type BulkPreview = { count: number; more: boolean; sample: string[] }
export type ImportRow = { line: number; username: string; telegram_id: number; panel_id: number; volume_gb: number; expires_at: string | null; note: string; action: string; ok: boolean; applied?: boolean }
export type ImportResult = { rows: ImportRow[]; summary: { create: number; adopt: number; refused: number }; applied?: number; failed?: number }
export type Order = {
  id: number
  user_id: number
  user_name: string
  kind: string
  status: string
  amount_minor: number
  currency: string
  product: string
  service_id: number
  fail_reason: string
  created_at: string
  base_minor: number
  discount_minor: number
  discount_code: string
}
export type Payment = {
  id: number
  /** the tracking code the customer was given */
  code: string
  order_id: number
  user_id: number
  user_name: string
  order_kind: string
  method: string
  status: string
  amount_minor: number
  currency: string
  stars: number
  has_receipt: boolean
  decided_by: number
  decided_at: string | null
  created_at: string
}
export type PageLook = 'light' | 'glass' | 'night' | 'custom'
export type PageStyle = { brand: string; look: PageLook; accent: string; background: string; foreground: string; support_url: string }
export type SubPageInfo = { style: PageStyle; has_logo: boolean; looks: PageLook[]; enabled: boolean; public_url: string; max_logo_bytes: number; apps: string[] }
export type PreviewStatus = 'active' | 'expired' | 'limited'
export type Page<T> = { items: T[]; next: number | string | null }
export type Setting = { key: string; fa: string; default: string; min?: number; max?: number; number: boolean; text?: boolean; value: string }
export type AuditEntry = { id: number; at: string; actor: number; action: string; target: string; detail: Record<string, unknown> | null }
export type Admin = { telegram_id: number; owner: boolean; perms: Perms }

const q = (params: Record<string, string | number | null | undefined>) => {
  const s = Object.entries(params)
    .filter(([, v]) => v !== undefined && v !== null && v !== '')
    .map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`)
    .join('&')
  return s ? '?' + s : ''
}

const page = <T,>(r: { items: T[] | null; next?: number | string | null }): Page<T> => ({ items: r.items ?? [], next: r.next ?? null })

export const api = {
  me: () => call<Me>('GET', 'api/me'),
  summary: () => call<Summary>('GET', 'api/summary'),

  outgoing: () => call<Outgoing>('GET', 'api/outgoing'),
  setStay: (stay: boolean) => call<Outgoing>('PUT', 'api/outgoing', { stay }),
  panels: () => call<{ items: Panel[] }>('GET', 'api/panels').then((r) => r.items ?? []),
  ownAddress: () => call<OwnAddress>('GET', 'api/panels'),
  createPanel: (b: PanelBody) => call<{ panel: Panel }>('POST', 'api/panels', b).then((r) => r.panel),
  updatePanel: (id: number, b: PanelBody) => call<{ panel: Panel }>('PUT', `api/panels/${id}`, b).then((r) => r.panel),
  testPanel: (b: PanelBody & { panel_id?: number }) => call<ConnectResult>('POST', 'api/panels/test', b),
  deletePanel: (id: number) => call<{ ok: boolean }>('DELETE', `api/panels/${id}`),
  importStock: (id: number, text: string) => call<StockResult>('POST', `api/panels/${id}/stock`, { text }),

  locations: () => call<{ items: Location[] }>('GET', 'api/locations').then((r) => r.items ?? []),
  saveLocation: (id: number | null, b: LocationBody) => call<{ location: Location }>(id ? 'PUT' : 'POST', id ? `api/locations/${id}` : 'api/locations', b).then((r) => r.location),
  deleteLocation: (id: number) => call<{ ok: boolean }>('DELETE', `api/locations/${id}`),
  categories: () => call<{ items: Category[] }>('GET', 'api/categories').then((r) => r.items ?? []),
  saveCategory: (id: number | null, b: CategoryBody) => call<{ category: Category }>(id ? 'PUT' : 'POST', id ? `api/categories/${id}` : 'api/categories', b).then((r) => r.category),
  deleteCategory: (id: number) => call<{ ok: boolean }>('DELETE', `api/categories/${id}`),
  products: () => call<{ items: Product[] }>('GET', 'api/products').then((r) => r.items ?? []),
  saveProduct: (id: number | null, b: ProductBody) => call<{ product: Product }>(id ? 'PUT' : 'POST', id ? `api/products/${id}` : 'api/products', b).then((r) => r.product),
  deleteProduct: (id: number) => call<{ ok: boolean }>('DELETE', `api/products/${id}`),

  users: (query: string, before: string | null) => call<{ items: User[] | null; next: string | null }>('GET', 'api/users' + q({ q: query, before, limit: 30 })).then(page),
  user: (id: number) =>
    call<{ user: User; balances: Money | null; ledger: Ledger[] | null; services: Service[] | null }>('GET', `api/users/${id}`).then((r) => ({
      user: r.user,
      balances: r.balances ?? {},
      ledger: r.ledger ?? [],
      services: r.services ?? [],
    })),
  adjustWallet: (id: number, currency: string, delta: number, note: string) => call<{ ledger_id: number; balance: number }>('POST', `api/users/${id}/wallet`, { currency, delta, note }),
  setBlocked: (id: number, blocked: boolean) => call<{ blocked: boolean }>('PUT', `api/users/${id}/blocked`, { blocked }),

  services: (f: SvcQuery, counts = false) =>
    call<Partial<SvcList>>('GET', 'api/services' + q({ state: f.state, q: f.q, sort: f.sort === 'newest' ? '' : f.sort, panel: f.panel || '', page: f.page, per: f.per, counts: counts ? 1 : '' })).then(
      (r): SvcList => ({ items: r.items ?? [], total: r.total ?? 0, page: r.page ?? 1, per: r.per ?? f.per, panels: r.panels ?? [], counts: r.counts ?? {} }),
    ),
  service: (id: number) =>
    call<Omit<SvcDetail, 'activity'> & { activity: Activity[] | null }>('GET', `api/services/${id}`).then((r): SvcDetail => ({ ...r, activity: r.activity ?? [], live: r.live ?? null })),
  serviceAction: (id: number, a: Action) => call<{ result: ActionResult; service: Service }>('POST', `api/services/${id}/action`, a),
  bulkPreview: (sel: BulkSelect, action: Action) => call<BulkPreview>('POST', 'api/services/bulk', { ...sel, action, dry_run: true }).then((r) => ({ ...r, sample: r.sample ?? [] })),
  bulk: (sel: BulkSelect, action: Action) => call<BulkResult>('POST', 'api/services/bulk', { ...sel, action }).then((r) => ({ ...r, items: r.items ?? [] })),
  importServices: (format: 'csv' | 'json', text: string, apply: boolean) =>
    call<ImportResult>('POST', 'api/services/import', { format, text, apply }).then((r) => ({ ...r, rows: r.rows ?? [] })),
  exportUrl: (f: Pick<SvcQuery, 'state' | 'q' | 'sort' | 'panel'>) => 'api/services/export' + q({ state: f.state, q: f.q, sort: f.sort === 'newest' ? '' : f.sort, panel: f.panel || '' }),
  qrUrl: (id: number) => `api/services/${id}/qr`,
  grantService: (userID: number, b: { product_id: number; location_id: number; on_hold: boolean; note: string; key: string }) =>
    call<{ service: Service; created: boolean }>('POST', `api/users/${userID}/services`, b),
  orders: (status: string, before: number | string | null) => call<{ items: Order[] | null; next: number | null }>('GET', 'api/orders' + q({ status, before, limit: 50 })).then(page),
  payments: (status: string, receipt: boolean, code: string, before: number | string | null) =>
    call<{ items: Payment[] | null; next: number | null; waiting: number }>('GET', 'api/payments' + q({ status, receipt: receipt ? 1 : '', code, before, limit: 30 })).then((r) => ({ ...page(r), waiting: r.waiting })),
  decide: (id: number, approve: boolean) => call<{ payment: Payment; changed: boolean }>('POST', `api/payments/${id}/${approve ? 'approve' : 'reject'}`),

  subPage: () => call<SubPageInfo>('GET', 'api/subpage'),
  saveSubPage: (b: PageStyle) => call<SubPageInfo>('PUT', 'api/subpage', b),
  deleteLogo: () => call<SubPageInfo>('DELETE', 'api/subpage/logo'),
  /** The picture goes as the raw request body; the server checks and re-encodes it. */
  uploadLogo: async (file: Blob): Promise<SubPageInfo> => {
    const res = await fetch('api/subpage/logo', { method: 'PUT', body: file, credentials: 'same-origin' })
    const data = (await res.json().catch(() => null)) as (SubPageInfo & { error?: string; field?: string }) | null
    if (!res.ok) throw new ApiError(res.status, data?.error ?? 'Something went wrong', '', data?.field ?? '')
    return data as SubPageInfo
  },
  previewSubPage: (b: PageStyle & { lang: 'fa' | 'en'; status: PreviewStatus }) => call<{ html: string }>('POST', 'api/subpage/preview', b).then((r) => r.html),
  rotatePageToken: (id: number) => call<{ page_url: string }>('POST', `api/services/${id}/page-token`),
  pageQrUrl: (id: number) => `api/services/${id}/page-qr`,

  settings: () => call<{ items: Setting[] }>('GET', 'api/settings').then((r) => r.items ?? []),
  saveSettings: (values: Record<string, string>) => call<{ items: Setting[] }>('PUT', 'api/settings', { values }).then((r) => r.items ?? []),
  audit: () => call<{ items: AuditEntry[] }>('GET', 'api/audit?limit=200').then((r) => r.items ?? []),

  admins: () => call<{ items: Admin[] }>('GET', 'api/admins').then((r) => r.items ?? []),
  addAdmin: (telegramID: number, perms: Perms) => call<{ admin: Admin }>('POST', 'api/admins', { telegram_id: telegramID, perms }),
  patchAdmin: (telegramID: number, perms: Partial<Perms>) => call<{ admin: Admin }>('PATCH', `api/admins/${telegramID}`, { perms }),
  removeAdmin: (telegramID: number) => call<{ ok: boolean }>('DELETE', `api/admins/${telegramID}`),
}
