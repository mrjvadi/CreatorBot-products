import { Users } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { UsersPage } from './Users'

const route: PageRoute = {
  path: '/users',
  nav: { label: 'Users', icon: Users, order: 20, phone: true },
  element: () => <UsersPage />,
}
export default route
