import { FolderTree } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { FoldersPage } from './Folders'

const route: PageRoute = {
  path: '/folders',
  perm: 'codes',
  nav: { label: 'Folders', icon: FolderTree, order: 25, group: 'content', phone: false, hint: 'Group codes' },
  element: () => <FoldersPage />,
}

export default route
