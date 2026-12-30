import { Activity } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { StatusPage } from './Status'

const route: PageRoute = {
  path: '/status',
  perm: 'stats',
  nav: { label: 'Live status', icon: Activity, order: 80, phone: false, group: 'system', hint: 'Panels right now' },
  element: () => <StatusPage />,
}
export default route
