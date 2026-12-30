import { Bot } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BotsPage } from './Bots'

const route: PageRoute = {
  path: '/bots',
  nav: { label: 'Bots', icon: Bot, order: 30, phone: true },
  element: () => <BotsPage />,
}
export default route
