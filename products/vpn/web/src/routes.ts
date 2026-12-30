// The page registry: every pages/*/route.tsx registers itself (see webkit/src/routes.ts).
import { createRoutes, type PageRoute as KitPageRoute } from '@kit/routes'
import type { Perms } from './api'

/** Sidebar and "More" groups, in display order. Labels are dictionary keys. */
export const NAV_GROUPS = [
  { id: 'sales', label: 'Sales' },
  { id: 'catalog', label: 'Catalog' },
  { id: 'system', label: 'System' },
] as const
export type NavGroup = (typeof NAV_GROUPS)[number]['id']

export type PageRoute = KitPageRoute<keyof Perms, NavGroup>

const modules = import.meta.glob<PageRoute | PageRoute[]>('./pages/*/route.tsx', { eager: true, import: 'default' })
export const { routes, navRoutes, findRoute, navActive, allowed } = createRoutes<keyof Perms, NavGroup>(modules)
