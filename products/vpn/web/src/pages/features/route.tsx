import { ToggleRight } from 'lucide-react'
import { FeaturesPage } from '@kit/features'
import { call } from '../../api'
import type { PageRoute } from '../../routes'

const route: PageRoute = {
  path: '/features',
  perm: 'settings',
  nav: { label: 'Features', icon: ToggleRight, order: 54, phone: false, group: 'system', hint: 'Switch capabilities on and off' },
  element: () => <FeaturesPage call={call} />,
}
export default route
