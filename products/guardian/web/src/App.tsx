import { Bot, Link2, Plus, ShieldCheck } from 'lucide-react'
import { createApp } from '@kit/app'
import type { PaletteRecord } from '@kit/shell'
import { api, type Me, type Perms } from './api'
import type { NavGroup } from './routes'
import { useAlerts } from './alerts'
import { allowed, findRoute, navActive, navRoutes, routes } from './routes'
import { DashboardPage } from './pages/dashboard/Dashboard'

export const { App, useMe } = createApp<Me, keyof Perms, NavGroup>({
  name: 'Guardian',
  brandIcon: ShieldCheck,
  storageKey: 'guardian',
  loadMe: () => api.me(),
  routes: { routes, navRoutes, findRoute, navActive, allowed },
  Dashboard: DashboardPage,
  groups: [],
  useAlerts,
  loadRecords: async (t) => {
    const [codes, bots] = await Promise.allSettled([api.codes({ limit: 100 }), api.targets()])
    const out: PaletteRecord[] = []
    if (codes.status === 'fulfilled') for (const c of codes.value.items) out.push({ id: 'c' + c.id, group: t('Links'), label: c.title || c.slug, sub: c.code, icon: Link2, to: '/codes' })
    if (bots.status === 'fulfilled') for (const b of bots.value) out.push({ id: 'b' + b.id, group: t('Bots'), label: b.label || b.bot_username, sub: '@' + b.bot_username, icon: Bot, to: '/bots' })
    return out
  },
  actions: (me, t) => (me?.perms.targets ? [{ id: 'new-link', label: t('New link'), icon: Plus, to: '/codes/new' }] : []),
})
