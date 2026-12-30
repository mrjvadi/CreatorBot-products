import { KeyRound } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { ServiceDetailPage } from './ServiceDetail'
import { ServicesPage } from './Services'

const routes: PageRoute[] = [
  {
    path: '/services',
    perm: 'users',
    nav: { label: 'Services', icon: KeyRound, order: 30, phone: true, group: 'sales', hint: 'Every sold config', active: (r) => r === '/services' || r.startsWith('/services/') },
    element: () => <ServicesPage />,
  },
  { match: /^\/services\/(\d+)$/, perm: 'users', element: ([id]) => <ServiceDetailPage id={Number(id)} /> },
]
export default routes
