import { Users } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { UserPage } from './User'
import { UsersPage } from './Users'

const routes: PageRoute[] = [
  {
    path: '/users',
    perm: 'users',
    nav: { label: 'Users', icon: Users, order: 20, phone: true, group: 'sales', hint: 'Customers, wallets and services', active: (r) => r === '/users' || r.startsWith('/users/') },
    element: () => <UsersPage />,
  },
  { match: /^\/users\/(\d+)$/, perm: 'users', element: ([id]) => <UserPage id={Number(id)} /> },
]
export default routes
