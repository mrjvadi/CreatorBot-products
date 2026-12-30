import { Keyboard } from 'lucide-react'
import { BotButtons } from '@kit/bottext'
import { call } from '../../api'
import type { PageRoute } from '../../routes'

const route: PageRoute = {
  path: '/buttons',
  nav: { label: 'Buttons', icon: Keyboard, order: 22, phone: false, hint: 'Move, rename or add buttons' },
  element: () => <BotButtons call={call} />,
}
export default route
