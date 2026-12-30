import { Tags } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { ChatTagsPage } from './ChatTags'

const route: PageRoute = {
  path: '/chat-tags',
  perm: 'channels',
  nav: { label: 'Channel tags', icon: Tags, order: 31, phone: false, group: 'banners', hint: 'Group channels in a tree to aim campaigns at them' },
  element: () => <ChatTagsPage />,
}
export default route
