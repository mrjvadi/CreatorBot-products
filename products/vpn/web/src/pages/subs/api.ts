// Shapes of internal/web/api_subs.go.
import { call } from '../../api'

export type InfoLine = { text: string; enabled: boolean }
export type InfoPreview = { name: string; error: string }
// uid tells display lines apart while editing; it is never sent.
export type SubItem = { config_id: number; inbound: string; host_id: number | null; info?: InfoLine; uid?: number }
export type Sub = { id: number; name: string; enabled: boolean; items: SubItem[]; product_ids: number[]; services: number }
export type SubChoice = SubItem & { panel_id: number; panel: string; inbound_name: string; remark: string; address: string; protocol: string; off: boolean; one_only: boolean }
export type SubProduct = { id: number; title: string; sub_id: number }
export type SubsData = { subs: Sub[]; choices: SubChoice[]; products: SubProduct[]; on: boolean; info_on: boolean }
export type SubBody = { name: string; enabled: boolean; items: SubItem[]; product_ids: number[] }

export type AccountState = 'ok' | 'pending' | 'off' | 'error'
export type SubAccount = { panel_id: number; panel: string; username: string; state: AccountState; used_bytes: number; error: string }
export type ServiceSub = { choice: number | null; options: { id: number; name: string }[]; accounts: SubAccount[] }

export const MAX_LINES = 50

export const MAX_INFO = 10

export const lineKey = (i: SubItem) => (i.info ? `info|${i.uid}` : `${i.config_id}|${i.inbound}|${i.host_id ?? ''}`)

let uid = 0
export const infoItem = (info: InfoLine): SubItem => ({ config_id: 0, inbound: '', host_id: null, info, uid: ++uid })
export const withUids = (items: SubItem[]) => items.map((i) => (i.info ? infoItem(i.info) : i))
export const panelCount = (items: SubItem[]) => items.filter((i) => !i.info).length

export const subsApi = {
  list: () => call<SubsData>('GET', 'api/subs'),
  preview: (texts: string[]) => call<{ lines: InfoPreview[] }>('POST', 'api/subs/info', { texts }),
  save: (id: number | null, b: SubBody) => call<SubsData>(id ? 'PUT' : 'POST', id ? `api/subs/${id}` : 'api/subs', { ...b, items: b.items.map(({ uid: _, ...item }) => item) }),
  remove: (id: number) => call<SubsData>('DELETE', `api/subs/${id}`),
  setForService: (serviceId: number, subId: number | null) => call<ServiceSub>('PUT', `api/services/${serviceId}/sub`, { sub_id: subId }),
}
