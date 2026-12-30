import { LayoutDashboard } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { DashboardPage } from './Dashboard'

const route: PageRoute = {
  path: '/',
  nav: { label: 'Dashboard', icon: LayoutDashboard, order: 10, phone: true, active: (r) => r === '/' },
  element: () => <DashboardPage />,
}
export default route
