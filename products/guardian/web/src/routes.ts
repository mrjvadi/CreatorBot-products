// The page registry (see webkit/src/routes.ts for how a page registers itself).
import { createRoutes, type PageRoute as KitPageRoute } from '@kit/routes'
import type { Perms } from './api'

export type PageRoute = KitPageRoute<keyof Perms>

/** No groups: the sidebar is flat; pages with phone:false live under "More". */
export const NAV_GROUPS = [] as const
export type NavGroup = never

const modules = import.meta.glob<PageRoute | PageRoute[]>('./pages/*/route.tsx', { eager: true, import: 'default' })
export const { routes, navRoutes, findRoute, navActive, allowed } = createRoutes<keyof Perms>(modules)
