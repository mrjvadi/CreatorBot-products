import { Film } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { MediaPage } from './Media'

const routes: PageRoute[] = [
  {
    path: '/media',
    perm: 'codes',
    nav: { label: 'Film and series', icon: Film, order: 26, group: 'content', phone: false },
    element: () => <MediaPage />,
  },
  {
    match: /^\/media\/([^/]+)$/,
    perm: 'codes',
    element: ([folder]) => <MediaPage folder={folder} />,
  },
]

export default routes
