import { CalendarDays } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { TimelinePage } from './Timeline'

const route: PageRoute = {
  path: '/timeline',
  perm: 'banners',
  nav: { label: 'Day plan', icon: CalendarDays, order: 34, phone: false, group: 'banners', hint: 'Every send of a day, by channel' },
  element: () => <TimelinePage />,
}
export default route
