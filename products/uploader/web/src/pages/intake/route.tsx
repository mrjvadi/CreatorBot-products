import { FolderInput } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { IntakePage } from './Intake'

const route: PageRoute = {
  path: '/intake',
  anyPerm: ['codes', 'settings'],
  nav: { label: 'Bring in files', icon: FolderInput, order: 25, group: 'content', phone: false, hint: 'Import from a channel, group arriving files' },
  element: () => <IntakePage />,
}

export default route
