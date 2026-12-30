import { Megaphone } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { AnnouncementPage } from './Announcement'

const route: PageRoute = {
  path: '/announcement',
  perm: 'settings',
  nav: { label: 'Announcement', icon: Megaphone, order: 75, phone: false, group: 'system', hint: 'A banner in the bot and on the subscription page' },
  element: () => <AnnouncementPage />,
}
export default route
