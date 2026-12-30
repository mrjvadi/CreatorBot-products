import { ShieldCheck } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { AdminsPage } from './Admins'

const route: PageRoute = {
  path: '/admins',
  perm: 'admins',
  nav: { label: 'Admins', icon: ShieldCheck, order: 90, phone: false, group: 'system', hint: 'Who can manage this bot' },
  element: () => <AdminsPage />,
}
export default route
