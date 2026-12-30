import { DatabaseBackup } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BackupPage } from './Backup'

const route: PageRoute = {
  path: '/backup',
  perm: 'admins',
  nav: { label: 'Backup', icon: DatabaseBackup, order: 92, phone: false, group: 'system', hint: 'An encrypted copy of your shop' },
  element: () => <BackupPage />,
}
export default route
