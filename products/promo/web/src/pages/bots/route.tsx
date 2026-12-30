import { Plug } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BotsPage } from './Bots'

const route: PageRoute = {
  path: '/bots',
  perm: 'bots',
  nav: { label: 'Bots and tags', icon: Plug, order: 30, phone: true, hint: 'Connect your bots and group them with tags' },
  element: () => <BotsPage />,
}
export default route
