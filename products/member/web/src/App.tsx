import { Megaphone, UsersRound } from 'lucide-react'
import { createApp } from '@kit/app'
import type { PaletteRecord } from '@kit/shell'
import { api, type Me, type Perms } from './api'
import { useAlerts } from './alerts'
import { DashboardPage } from './pages/dashboard/Dashboard'
import { allowed, findRoute, navActive, navRoutes, routes } from './routes'

export const { App, useMe } = createApp<Me, keyof Perms>({
  name: 'Member bot', // dictionary key: shown in the brand and the document title
  brandIcon: UsersRound,
  storageKey: 'member', // localStorage prefix; unique per product
  loadMe: () => api.me(),
  routes: { routes, navRoutes, findRoute, navActive, allowed },
  Dashboard: DashboardPage,
  groups: [],
  useAlerts,
  loadRecords: async (t) => {
    const out: PaletteRecord[] = []
    for (const c of (await api.channels()).items) out.push({ id: 'c' + c.chat_id, group: t('Channels'), label: c.title || String(c.chat_id), sub: c.username ? '@' + c.username : undefined, icon: Megaphone, to: '/channels' })
    return out
  },
  actions: () => [],
})
