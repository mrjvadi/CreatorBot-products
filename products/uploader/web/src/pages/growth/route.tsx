import { TicketPercent } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { GrowthPage } from './Growth'

const routes: PageRoute[] = [
  {
    path: '/growth',
    perm: 'settings',
    nav: { label: 'Discounts and invitations', icon: TicketPercent, order: 29, group: 'growth', phone: false, hint: 'Discount codes and rewards for inviting friends' },
    element: () => <GrowthPage tab="" />,
  },
  { match: /^\/growth\/(\w+)$/, perm: 'settings', element: ([tab]) => <GrowthPage tab={tab ?? ''} /> },
]
export default routes
