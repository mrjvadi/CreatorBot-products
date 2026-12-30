import { MessageSquareText } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { TextsPage } from './Texts'

const route: PageRoute = { path: '/texts', perm: 'texts', nav: { label: 'Texts and buttons', icon: MessageSquareText, order: 50, phone: false, hint: 'What the bot says and its buttons' }, element: () => <TextsPage /> }
export default route
