// A host as the form holds it: lists are typed as one comma-separated text.
import type { Host } from './api'

export const blankHost = (): Host => ({
  id: 0, remark: '', address: [], port: 0, sni: [], host_header: [], path: '', security: '', alpn: [], fingerprint: '',
  allow_insecure: false, sni_as_host: false, enabled: true, status: [],
})

export type Draft = Omit<Host, 'address' | 'sni' | 'host_header' | 'port'> & { address: string; sni: string; host_header: string; port: string }

export const toDraft = (h: Host): Draft => ({ ...h, address: h.address.join(', '), sni: h.sni.join(', '), host_header: h.host_header.join(', '), port: h.port ? String(h.port) : '' })

const list = (s: string) => s.split(/[,،\s]+/).filter(Boolean)

export const toHost = (d: Draft): Host => ({ ...d, address: list(d.address), sni: list(d.sni), host_header: list(d.host_header), port: Number(d.port) || 0 })
