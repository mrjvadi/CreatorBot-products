import { Activity } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { StatusPage } from './Status'

const route: PageRoute = {
  path: '/status',
  nav: { label: 'Status', icon: Activity, order: 80, group: 'settings', phone: false, hint: 'Live: processing, limits, CPU and memory' },
  element: () => <StatusPage />,
}

export default route
