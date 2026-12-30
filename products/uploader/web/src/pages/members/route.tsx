import { Users } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { MembersPage } from './Members'

const route: PageRoute = {
  path: '/members',
  nav: { label: 'Members', icon: Users, order: 30, group: 'audience', phone: true },
  element: () => <MembersPage />,
}

export default route
