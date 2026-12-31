// The configs page's calls. Shapes mirror internal/web/api_configs.go and api_hosts.go.
import { call, type Location, type Category, type PanelKind } from '../../api'

export type Inbound = {
  key: string
  name: string
  protocol: string
  network: string
  security: string
  port: number
  path: string
  sni: string
  host: string
  alpn: string
  fingerprint: string
  hosts: number
}
export type Config = {
  id: number
  panel_id: number
  ref: string
  title: string
  detail: string
  protocol: string
  network: string
  security: string
  port: number
  enabled: boolean
  missing: boolean
  location_ids: number[]
  category_ids: number[]
  inbounds: Inbound[]
}
export type ConfigPanel = { id: number; name: string; kind: PanelKind; health: string; enabled: boolean; one_only: boolean; synced_at: string | null }
export type SoldProduct = { id: number; title: string; category_id: number | null; location_ids: number[]; visible: boolean }
export type ConfigsData = { panels: ConfigPanel[]; configs: Config[]; locations: Location[]; categories: Category[]; products: SoldProduct[] }

export type Patch = {
  enabled?: boolean
  set_locations?: number[]
  add_locations?: number[]
  remove_locations?: number[]
  set_categories?: number[]
  add_categories?: number[]
}

export type Host = {
  id: number
  remark: string
  address: string[]
  port: number
  sni: string[]
  host_header: string[]
  path: string
  security: string
  alpn: string[]
  fingerprint: string
  allow_insecure: boolean
  sni_as_host: boolean
  enabled: boolean
  status: string[]
  display: boolean
}
export type StoredHost = Host & { inbound: string }
export type HostOptions = { securities: string[]; alpns: string[]; fingerprints: string[]; statuses: string[]; variables: string[]; info_variables: string[] }
export type Hosts = { hosts: StoredHost[]; options: HostOptions }
export type Preview = { line: string; name: string; address: string; port: number }

// The server refuses fields it does not know, so a stored host is sent without its own.
const bare = ({ inbound: _, ...host }: Host & { inbound?: string }): Host => host

export const configsApi = {
  load: () => call<ConfigsData>('GET', 'api/configs'),
  update: (ids: number[], patch: Patch) => call<ConfigsData>('POST', 'api/configs/update', { ids, ...patch }),
  sync: (panel: number) => call<ConfigsData>('POST', `api/panels/${panel}/sync`),
  hosts: (config: number) => call<Hosts>('GET', `api/configs/${config}/hosts`),
  saveHost: (config: number, inbound: string, host: Host) =>
    call<Hosts>(host.id ? 'PUT' : 'POST', `api/configs/${config}/hosts${host.id ? `/${host.id}` : ''}`, { inbound, host: bare(host) }),
  deleteHost: (config: number, host: number) => call<Hosts>('DELETE', `api/configs/${config}/hosts/${host}`),
  orderHosts: (config: number, inbound: string, ids: number[]) => call<Hosts>('POST', `api/configs/${config}/hosts/order`, { inbound, ids }),
  preview: (config: number, inbound: string, host: Host) => call<Preview>('POST', `api/configs/${config}/preview`, { inbound, host: bare(host) }),
}
