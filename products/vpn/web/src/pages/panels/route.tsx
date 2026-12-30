import { Server } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { PanelsPage } from './Panels'

const route: PageRoute = {
  path: '/panels',
  perm: 'panels',
  nav: { label: 'Panels', icon: Server, order: 30, phone: true, group: 'catalog', hint: 'The servers configs are made on' },
  element: () => <PanelsPage />,
}
export default route
