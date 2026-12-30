import { LayoutDashboard } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { OverviewPage } from './Overview'

const route: PageRoute = {
  path: '/',
  nav: { label: 'Overview', icon: LayoutDashboard, order: 10, phone: true },
  element: () => <OverviewPage />,
}
export default route
