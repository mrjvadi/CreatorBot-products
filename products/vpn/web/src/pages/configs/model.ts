// What the page works out from the data: filtering and the places nothing is sold.
import type { Config, ConfigsData } from './api'

export type Filter = { q: string; panel: number; location: number; category: number; state: 'all' | 'unassigned' | 'off' }
export const NO_FILTER: Filter = { q: '', panel: 0, location: 0, category: 0, state: 'all' }

export function matches(c: Config, f: Filter): boolean {
  if (f.panel && c.panel_id !== f.panel) return false
  if (f.location && !c.location_ids.includes(f.location)) return false
  if (f.category && c.category_ids.length > 0 && !c.category_ids.includes(f.category)) return false
  if (f.state === 'unassigned' && c.location_ids.length > 0) return false
  if (f.state === 'off' && c.enabled) return false
  const q = f.q.trim().toLowerCase()
  if (!q) return true
  return [c.title, c.detail, c.protocol, c.network, c.ref, String(c.port || '')].some((x) => x.toLowerCase().includes(q))
}

export type Gap = { product: string; location: string }

/** Where a shown product is offered but no switched-on config can serve it. */
export function gaps(data: ConfigsData): Gap[] {
  const on = new Set(data.panels.filter((p) => p.enabled).map((p) => p.id))
  const live = data.configs.filter((c) => c.enabled && !c.missing && on.has(c.panel_id))
  const out: Gap[] = []
  for (const p of data.products.filter((x) => x.visible)) {
    for (const id of p.location_ids) {
      const location = data.locations.find((l) => l.id === id)
      if (!location?.visible) continue
      const served = live.some((c) => c.location_ids.includes(id) && (c.category_ids.length === 0 || (p.category_id !== null && c.category_ids.includes(p.category_id))))
      if (!served) out.push({ product: p.title, location: location.label })
    }
  }
  return out
}
