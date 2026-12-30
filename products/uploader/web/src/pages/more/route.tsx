import type { PageRoute } from '../../routes'
import { MorePage } from './More'

// The phone's overflow page. Not in the navigation: the tab bar links to it.
const route: PageRoute = {
  path: '/more',
  element: () => <MorePage />,
}

export default route
