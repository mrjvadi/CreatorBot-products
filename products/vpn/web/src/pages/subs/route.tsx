import { ListOrdered } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SubsPage } from './Subs'

const route: PageRoute = {
  path: '/subs',
  perm: 'panels',
  nav: { label: 'Sub groups', icon: ListOrdered, order: 32, phone: false, group: 'catalog', hint: 'Which configs a customer’s link shows' },
  element: () => <SubsPage />,
}
export default route
