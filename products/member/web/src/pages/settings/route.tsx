import { Settings } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SettingsPage } from './Settings'

const route: PageRoute = {
  path: '/settings',
  perm: 'settings',
  nav: { label: 'Settings', icon: Settings, order: 60, phone: false, hint: 'How the bot behaves' },
  element: () => <SettingsPage />,
}
export default route
