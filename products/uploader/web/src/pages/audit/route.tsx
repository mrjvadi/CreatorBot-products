import { ScrollText } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { AuditPage } from './Audit'

const route: PageRoute = {
  path: '/audit',
  perm: 'admins',
  nav: { label: 'Audit log', icon: ScrollText, order: 72, group: 'settings', phone: false, hint: 'Who did what' },
  element: () => <AuditPage />,
}

export default route
