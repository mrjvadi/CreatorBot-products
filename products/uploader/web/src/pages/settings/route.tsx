import { Settings2 } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SettingsPage } from './Settings'

const route: PageRoute = {
  path: '/settings',
  perm: 'settings',
  nav: { label: 'Welcome and ad slots', icon: Settings2, order: 60, group: 'settings', phone: false, hint: 'Welcome and ad slots' },
  element: () => <SettingsPage />,
}

export default route
