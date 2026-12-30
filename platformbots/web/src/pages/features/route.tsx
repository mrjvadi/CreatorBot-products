import { ToggleRight } from 'lucide-react'
import { FeaturesPage } from '@kit/features'
import { call } from '../../api'
import type { PageRoute } from '../../routes'

const route: PageRoute = {
  path: '/features',
  nav: { label: 'Features', icon: ToggleRight, order: 30, phone: true },
  element: () => <FeaturesPage call={call} />,
}
export default route
