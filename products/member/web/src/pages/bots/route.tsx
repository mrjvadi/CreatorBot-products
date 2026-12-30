import { Plug } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BotsPage } from './Bots'

const route: PageRoute = {
  path: '/bots',
  perm: 'bots',
  nav: { label: 'Connected bots', icon: Plug, order: 30, phone: true, hint: 'Your bots that use this one' },
  element: () => <BotsPage />,
}
export default route
