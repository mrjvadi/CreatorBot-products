import { Megaphone } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BroadcastPage } from './Broadcast'

const route: PageRoute = {
  path: '/broadcast',
  perm: 'broadcast',
  nav: { label: 'Broadcast', icon: Megaphone, order: 40, group: 'audience', phone: true },
  element: () => <BroadcastPage />,
}

export default route
