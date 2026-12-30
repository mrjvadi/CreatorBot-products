import { Flag } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { ReportsPage } from './Reports'

const route: PageRoute = {
  path: '/reports',
  perm: 'codes',
  nav: { label: 'Reports', icon: Flag, order: 45, group: 'audience', phone: false, hint: 'Files your users reported' },
  element: () => <ReportsPage />,
}

export default route
