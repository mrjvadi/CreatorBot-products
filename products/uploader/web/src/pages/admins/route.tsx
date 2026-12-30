import { UserCog } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { AdminsPage } from './Admins'

const route: PageRoute = {
  path: '/admins',
  perm: 'admins',
  nav: { label: 'Admins', icon: UserCog, order: 70, group: 'settings', phone: false, hint: 'Permissions' },
  element: () => <AdminsPage />,
}

export default route
