import { Wrench } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { ToolsPage } from './Tools'

const route: PageRoute = {
  path: '/tools',
  perm: 'codes',
  nav: { label: 'Bulk tools', icon: Wrench, order: 28, group: 'content', phone: false, hint: 'Change every code at once' },
  element: () => <ToolsPage />,
}

export default route
