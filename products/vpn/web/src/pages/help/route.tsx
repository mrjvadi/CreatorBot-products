import { CircleHelp } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { HelpPage } from './Help'

const route: PageRoute = {
  path: '/help',
  nav: { label: 'Help', icon: CircleHelp, order: 99, phone: false, group: 'system', hint: 'Search the explanations' },
  element: () => <HelpPage />,
}
export default route
