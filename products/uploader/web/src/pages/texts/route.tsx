import { MessageSquareText } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { TextsPage } from './Texts'

const route: PageRoute = {
  path: '/texts',
  perm: 'settings',
  nav: { label: 'Texts and buttons', icon: MessageSquareText, order: 64, group: 'settings', phone: false, hint: 'Messages, menu buttons and small features' },
  element: () => <TextsPage />,
}

export default route
