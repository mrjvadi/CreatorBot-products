import { Settings as Cog } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SettingsPage } from './Settings'

const route: PageRoute = {
  path: '/settings',
  perm: 'settings',
  nav: { label: 'Settings', icon: Cog, order: 60, phone: false, hint: 'How many buttons a bot shows' },
  element: () => <SettingsPage />,
}
export default route
