import { Lock } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { LocksPage } from './Locks'

const route: PageRoute = {
  path: '/locks',
  perm: 'settings',
  nav: { label: 'Lock library', icon: Lock, order: 50, group: 'growth', phone: false, hint: 'Channels every code asks for' },
  element: () => <LocksPage />,
}

export default route
