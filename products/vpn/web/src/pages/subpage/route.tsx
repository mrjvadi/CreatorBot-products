import { Palette } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SubPageDesigner } from './SubPage'

const route: PageRoute = {
  path: '/subpage',
  perm: 'settings',
  nav: { label: 'Subscription page', icon: Palette, order: 65, phone: false, group: 'system', hint: 'The branded page customers open from their link' },
  element: () => <SubPageDesigner />,
}
export default route
