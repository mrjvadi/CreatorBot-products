import { BarChart3 } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { StatsPage } from './Stats'

const route: PageRoute = {
  path: '/stats',
  perm: 'stats',
  nav: { label: 'Statistics', icon: BarChart3, order: 40, phone: true, hint: 'Joins and leaves day by day' },
  element: () => <StatsPage />,
}
export default route
