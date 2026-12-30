import { ChartColumn } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { StatsPage } from './Stats'

const route: PageRoute = {
  path: '/stats',
  perm: 'stats',
  nav: { label: 'Statistics', icon: ChartColumn, order: 40, phone: true, hint: 'Joins per button, per bot and per day' },
  element: () => <StatsPage />,
}
export default route
