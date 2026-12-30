// The page registry (see webkit/src/routes.ts for how a page registers itself).
import { createRoutes, type PageRoute as KitPageRoute } from '@kit/routes'
import type { Perms } from './api'

/** Sidebar and "More" groups, in display order. Labels are dictionary keys. */
export const NAV_GROUPS = [
  { id: 'content', label: 'Content' },
  { id: 'audience', label: 'Audience' },
  { id: 'growth', label: 'Growth and money' },
  { id: 'settings', label: 'Settings' },
] as const
export type NavGroup = (typeof NAV_GROUPS)[number]['id']

/** The admin's rights, plus `deposits`: the bank SMS page has a use (App.tsx). */
export type RoutePerm = keyof Perms | 'deposits'

export type PageRoute = KitPageRoute<RoutePerm, NavGroup>

const modules = import.meta.glob<PageRoute | PageRoute[]>('./pages/*/route.tsx', { eager: true, import: 'default' })
export const { routes, navRoutes, findRoute, navActive, allowed } = createRoutes<RoutePerm, NavGroup>(modules)
