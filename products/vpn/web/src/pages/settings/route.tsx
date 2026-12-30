import { Settings } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SettingsPage } from './Settings'

const route: PageRoute = {
  path: '/settings',
  perm: 'settings',
  nav: { label: 'Settings', icon: Settings, order: 70, phone: false, group: 'system', hint: 'Prices of extras and reminders' },
  element: () => <SettingsPage />,
}
export default route
