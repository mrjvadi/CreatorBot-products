import { Link2 } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { CodesPage } from './Codes'
import { NewCodePage } from './NewCode'

const routes: PageRoute[] = [
  { path: '/codes', perm: 'targets', nav: { label: 'Links', icon: Link2, order: 20, phone: true }, element: () => <CodesPage /> },
  { path: '/codes/new', perm: 'targets', element: () => <NewCodePage /> },
]
export default routes
