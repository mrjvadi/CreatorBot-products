import { FileUp } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { UploadsPage } from './Uploads'

const route: PageRoute = {
  path: '/uploads',
  // The queue needs codes, the switch and limits need settings, bans need users:
  // the page shows each section only to an admin who holds its permission.
  anyPerm: ['codes', 'settings', 'users'],
  nav: { label: 'User uploads', icon: FileUp, order: 28, group: 'content', phone: false, hint: 'Files users send, waiting for your approval' },
  element: () => <UploadsPage />,
}

export default route
