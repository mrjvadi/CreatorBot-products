import { FolderLock, FolderTree, KeyRound, Plus, Settings, TrendingUp, Users } from 'lucide-react'
import { createApp } from '@kit/app'
import { api, type Me } from './api'
import { codesApi } from './api/codes'
import { useAlerts } from './alerts'
import { NAV_GROUPS, allowed, findRoute, navActive, navRoutes, routes, type NavGroup, type RoutePerm } from './routes'
import { DashboardPage } from './pages/dashboard/Dashboard'

const GROUP_ICONS = { content: FolderTree, audience: Users, growth: TrendingUp, settings: Settings } as const

export const { App, useMe } = createApp<Me, RoutePerm, NavGroup>({
  name: 'Uploader',
  brandIcon: FolderLock,
  storageKey: 'uploader',
  loadMe: () => api.me().then((me) => ({ ...me, perms: { ...me.perms, deposits: me.bank_sms } })),
  routes: { routes, navRoutes, findRoute, navActive, allowed },
  Dashboard: DashboardPage,
  groups: NAV_GROUPS.map((g) => ({ id: g.id, label: g.label, icon: GROUP_ICONS[g.id] })),
  useAlerts,
  loadRecords: async (t) => {
    const page = await codesApi.list('', '', 100)
    return page.items.map((c) => ({ id: c.slug, group: t('Codes'), label: c.title || c.slug, sub: c.slug, icon: KeyRound, to: `/codes/${encodeURIComponent(c.slug)}` }))
  },
  actions: (me, t) => (me?.perms.codes ? [{ id: 'new-code', label: t('New code'), icon: Plus, to: '/codes/new' }] : []),
  titles: { '/more': 'More' },
})
