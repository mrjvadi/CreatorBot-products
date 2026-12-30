import { Cable } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { ConfigsPage } from './Configs'

const route: PageRoute = {
  path: '/configs',
  perm: 'panels',
  nav: { label: 'Configs', icon: Cable, order: 31, phone: true, group: 'catalog', hint: 'Inbounds, their locations and hosts' },
  element: () => <ConfigsPage />,
}
export default route
