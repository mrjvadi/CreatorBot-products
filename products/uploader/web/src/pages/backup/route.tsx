import { DatabaseBackup } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BackupPage } from './Backup'

const route: PageRoute = {
  path: '/backup',
  perm: 'settings',
  nav: { label: 'Backup and storage channel', icon: DatabaseBackup, order: 66, group: 'settings', phone: false, hint: 'Storage channel, backup and restore' },
  element: () => <BackupPage />,
}

export default route
