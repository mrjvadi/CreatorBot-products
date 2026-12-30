import { ShieldCheck } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { GuardianPage } from './Guardian'

const route: PageRoute = {
  path: '/guardian',
  perm: 'settings',
  nav: { label: 'Guardian bot', icon: ShieldCheck, order: 65, group: 'settings', phone: false, hint: 'Send users through a guardian bot first' },
  element: () => <GuardianPage />,
}

export default route
