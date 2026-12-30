import { Bot, LayoutGrid } from 'lucide-react'
import { createApp } from '@kit/app'
import { api, type Me } from './api'
import { useAlerts } from './alerts'
import { OverviewPage } from './pages/overview/Overview'
import { allowed, findRoute, navActive, navRoutes, routes } from './routes'

export const { App, useMe } = createApp<Me, never>({
  name: 'Platform bot',
  brandIcon: Bot,
  storageKey: 'platformbots',
  loadMe: () => api.me(),
  routes: { routes, navRoutes, findRoute, navActive, allowed },
  Dashboard: OverviewPage,
  groups: [],
  useAlerts,
  loadRecords: async () => [],
  actions: (_me, t) => [{ id: 'platform', label: t('Platform bots'), icon: LayoutGrid, run: () => (window.location.href = '/#/admin/platform-bots') }],
})
