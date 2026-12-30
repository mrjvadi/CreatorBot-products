// The routes of API.md (webapp/API.md) as typed calls.

import { createClient, ApiError, type Client, type Session } from '@kit/miniapp/client'
import { initData, launchLanguage } from '@kit/miniapp/telegram'

export type Money = { amount: number; currency: string }
export type ServiceStatus = 'active' | 'disabled' | 'expired' | 'limited' | 'on_hold'
export type Service = { id: number; title: string; location: string; status: ServiceStatus; used_bytes: number; total_bytes: number; percent: number | null; expires_at: string | null; days_left: number | null; trial: boolean }
export type Action = 'connect' | 'renew' | 'volume' | 'days' | 'move'
export type Extras = { currency: string; gb_price: number; day_price: number; move_fee: number; volume_options: number[]; day_options: number[] }
export type ServiceDetail = Service & { account: string; actions: Action[]; renew: Money | null; extras: Extras; move_locations: { id: number; label: string }[] }
export type ConnectApp = { id: string; name: string; platform: string; steps: string[]; link: string }
export type Connect = { kind: 'page' | 'subscription' | 'configs' | 'none'; link?: string; last_resort: boolean; configs: { name: string; link: string }[]; apps: ConnectApp[] }

export type OrderStatus = 'pending' | 'paid' | 'fulfilled' | 'refunded' | 'failed' | 'cancelled'
/** One way to pay, as the server offers it. `id` is opaque. */
export type Method = { id: string; kind: string; label: string; note: string }
export type Payment = { id: number; code: string; method: string; status: 'pending' | 'approved' | 'rejected' | 'refunded'; has_receipt: boolean; stars: number }
export type Order = { id: number; code: string; kind: string; title: string; amount: number; base_amount: number; discount: number; discount_code: string; currency: string; status: OrderStatus; service_id: number | null; created_at: string; balance: number; code_offered: boolean; methods: Method[]; payment: Payment | null }
export type Card = { payment_id: number; code: string; number: string; holder: string; bank: string; amount: number; currency: string; deadline: string | null }
export type Address = { payment_id: number; code: string; method: string; address: string; amount: number; currency: string }
export type PayResult =
  | { type: 'done'; order: Order; result: 'done' | 'waiting' | 'refunded' | 'already' | 'held' }
  | { type: 'card'; order: Order; card: Card }
  | { type: 'invoice_url'; order: Order; payment_id: number; invoice_url: string }
  | { type: 'page_url'; order: Order; payment_id: number; page_url: string }
  | { type: 'address'; order: Order; address: Address }

export type Home = { balances: Money[]; services: Service[]; orders: Order[]; announcement: string; trial: boolean }
export type Product = { id: number; title: string; volume_gb: number | null; days: number; user_limit: number; price: number; currency: string }
export type Location = { id: number; label: string; custom: boolean; products: Product[] }
export type CustomPlan = { gb_min: number; gb_max: number; days_min: number; days_max: number; gb_price: number; day_price: number; currency: string }
export type Catalog = { currency: string; discounts: boolean; locations: Location[]; custom: CustomPlan | null }
export type LedgerRow = { id: number; delta: number; currency: string; balance_after: number; label: string; at: string }
export type Wallet = { balances: Money[]; currency: string; topup: boolean; min_topup: number; rows: LedgerRow[]; next_before: number }

export type Me = { me: { id: number; first_name: string; username: string }; bot: { username: string; title: string }; lang: string; features: { discounts: boolean }; currency: string; currency_label: string; currency_labels: Record<string, string> }

export type NewOrder =
  | { kind: 'buy'; location_id: number; product_id: number }
  | { kind: 'custom'; location_id: number; gb: number; days: number }
  | { kind: 'renew'; service_id: number }
  | { kind: 'volume'; service_id: number; gb: number }
  | { kind: 'days'; service_id: number; days: number }
  | { kind: 'move'; service_id: number; location_id: number }
  | { kind: 'topup'; amount: number }

// Refusals that stop the whole app, wherever they come from.
const GATES = new Set(['blocked', 'join', 'bad_init_data', 'off'])

export function createApi(onGate: (e: ApiError) => void) {
  const client: Client<Me> = createClient<Me>({ base: '/app/api', initData, language: () => document.documentElement.lang || launchLanguage() || 'fa' })
  const watch = <T>(p: Promise<T>) =>
    p.catch((e: unknown) => {
      if (e instanceof ApiError && GATES.has(e.code)) onGate(e)
      throw e
    })
  const get = <T>(path: string) => watch(client.get<T>(path))
  const post = <T>(path: string, body?: unknown) => watch(client.post<T>(path, body))
  const page = (before: number) => (before ? `?before=${before}` : '')
  return {
    session: (): Promise<Session<Me>> => watch(client.session()),
    home: () => get<Home>('/home'),
    services: () => get<{ services: Service[] }>('/services'),
    service: (id: string) => get<ServiceDetail>(`/services/${id}`),
    connect: (id: string) => get<Connect>(`/services/${id}/connect`),
    catalog: () => get<Catalog>('/catalog'),
    newOrder: (key: string, order: NewOrder) => post<{ order: Order }>('/orders', { key, ...order }),
    orders: (before: number) => get<{ orders: Order[]; next_before: number }>(`/orders${page(before)}`),
    order: (id: string) => get<{ order: Order }>(`/orders/${id}`),
    discount: (id: number, code: string) => post<{ order: Order }>(`/orders/${id}/code`, { code }),
    pay: (id: number, method: string) => post<PayResult>(`/orders/${id}/pay`, { method_id: method }),
    receipt: (paymentId: number, file: Blob) => watch(client.upload<{ order: Order }>(`/payments/${paymentId}/receipt`, file)),
    check: (paymentId: number) => post<{ order: Order }>(`/payments/${paymentId}/check`),
    hash: (paymentId: number, hash: string) => post<{ order: Order }>(`/payments/${paymentId}/hash`, { hash }),
    cancel: (id: number) => post<{ order: Order }>(`/orders/${id}/cancel`),
    wallet: (before: number) => get<Wallet>(`/wallet${page(before)}`),
    trial: () => post<{ service: Service }>('/trial'),
  }
}

export type Api = ReturnType<typeof createApi>
