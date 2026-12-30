import { Layers, MapPin, Settings, ShoppingBag, Shield, type LucideIcon } from 'lucide-react'
import { createApp } from '@kit/app'
import { type Me, type Perms } from './api'
import { api } from './api'
import { useAlerts } from './alerts'
import { DashboardPage } from './pages/dashboard/Dashboard'
import { NAV_GROUPS, allowed, findRoute, navActive, navRoutes, routes, type NavGroup } from './routes'

const GROUP_ICONS: Record<NavGroup, LucideIcon> = { sales: ShoppingBag, catalog: Layers, system: Settings }

export const { App, useMe } = createApp<Me, keyof Perms, NavGroup>({
  name: 'VPN bot', // dictionary key: shown in the brand and the document title
  brandIcon: Shield,
  storageKey: 'vpn', // localStorage prefix; unique per product
  loadMe: () => api.me(),
  routes: { routes, navRoutes, findRoute, navActive, allowed },
  Dashboard: DashboardPage,
  groups: NAV_GROUPS.map((g) => ({ id: g.id, label: g.label, icon: GROUP_ICONS[g.id] })),
  useAlerts,
  loadRecords: async (t) => {
    const locs = await api.locations()
    return locs.map((l) => ({ id: 'l' + l.id, group: t('Locations'), label: l.label, icon: MapPin, to: '/locations' }))
  },
  actions: () => [],
})
