import { Settings } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SettingsPage } from './Settings'

const route: PageRoute = { path: '/settings', nav: { label: 'Settings', icon: Settings, order: 80, phone: false, hint: 'Checks and bot status' }, element: () => <SettingsPage /> }
export default route
