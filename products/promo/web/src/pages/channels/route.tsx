import { RadioTower } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { ChannelsPage } from './Channels'

const route: PageRoute = {
  path: '/channels',
  perm: 'channels',
  nav: { label: 'Channels', icon: RadioTower, order: 30, phone: false, group: 'banners', hint: 'Where the bot is an admin, and the buttons under posts' },
  element: () => <ChannelsPage />,
}
export default route
