import { MessageSquareText } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { TextsPage } from './Texts'

const route: PageRoute = {
  path: '/texts',
  perm: 'settings',
  nav: { label: 'Texts and buttons', icon: MessageSquareText, order: 55, phone: false, hint: 'What the bot writes to people' },
  element: () => <TextsPage />,
}
export default route
