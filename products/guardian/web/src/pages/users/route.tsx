import { Users } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { UsersPage } from './Users'

const route: PageRoute = { path: '/users', perm: 'users', nav: { label: 'Users', icon: Users, order: 60, phone: false, hint: 'Search and ban' }, element: () => <UsersPage /> }
export default route
