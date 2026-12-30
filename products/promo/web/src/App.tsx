import { Link2, Megaphone, Plus, Presentation } from 'lucide-react'
import { createApp } from '@kit/app'
import type { PaletteAction, PaletteRecord } from '@kit/shell'
import { api, type Me, type Perms } from './api'
import { useAlerts } from './alerts'
import { DashboardPage } from './pages/dashboard/Dashboard'
import { allowed, findRoute, NAV_GROUPS, navActive, navRoutes, routes, type NavGroup } from './routes'

export const { App, useMe } = createApp<Me, keyof Perms, NavGroup>({
  name: 'Ad bot', // dictionary key: shown in the brand and the document title
  brandIcon: Megaphone,
  storageKey: 'promo', // localStorage prefix; unique per product
  loadMe: () => api.me(),
  routes: { routes, navRoutes, findRoute, navActive, allowed },
  Dashboard: DashboardPage,
  groups: NAV_GROUPS.map((g) => ({ id: g.id, label: g.label, icon: Presentation })),
  useAlerts,
  loadRecords: async (t) => {
    const out: PaletteRecord[] = []
    for (const a of await api.ads().catch(() => [])) out.push({ id: 'a' + a.id, group: t('Buttons'), label: a.title, sub: a.label, icon: Link2, to: `/ads/${a.id}` })
    return out
  },
  actions: (me, t): PaletteAction[] => (me?.perms.ads ? [{ id: 'new-ad', label: t('New button'), icon: Plus, to: '/ads/new' }] : []),
})
