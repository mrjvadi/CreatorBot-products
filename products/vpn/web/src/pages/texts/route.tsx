import { MessageSquareText } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { TextsPage } from './Texts'

const route: PageRoute = {
  path: '/texts',
  perm: 'settings',
  nav: { label: 'Texts and buttons', icon: MessageSquareText, order: 68, group: 'system', phone: false, hint: 'What the bot says and the buttons under it' },
  element: () => <TextsPage />,
}

export default route
