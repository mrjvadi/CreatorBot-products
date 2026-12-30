import { Megaphone } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { ChannelsPage } from './Channels'

const route: PageRoute = {
  path: '/channels',
  nav: { label: 'Channels', icon: Megaphone, order: 20, phone: true, hint: 'The channels this bot checks' },
  element: () => <ChannelsPage />,
}
export default route
