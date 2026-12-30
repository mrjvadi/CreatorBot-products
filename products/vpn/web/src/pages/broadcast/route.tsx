import { Megaphone } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BroadcastPage } from './Broadcast'

const route: PageRoute = {
  path: '/broadcast',
  perm: 'users',
  nav: { label: 'Broadcast', icon: Megaphone, order: 35, phone: false, group: 'sales', hint: 'One message to many members' },
  element: () => <BroadcastPage />,
}
export default route
