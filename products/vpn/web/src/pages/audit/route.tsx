import { ScrollText } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { AuditPage } from './Audit'

const route: PageRoute = {
  path: '/audit',
  perm: 'stats',
  nav: { label: 'Audit log', icon: ScrollText, order: 80, phone: false, group: 'system', hint: 'Who changed what' },
  element: () => <AuditPage />,
}
export default route
