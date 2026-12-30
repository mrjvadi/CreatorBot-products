import { KeyRound } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { CodePage } from './Code'
import { CodesPage } from './Codes'
import { NewCodePage } from './NewCode'

// One directory, two routes: the list (in the navigation) and one code. A lane
// that adds a page under /codes (e.g. /codes/new) registers its own exact path
// in its own route.tsx; exact paths win over this pattern.
const routes: PageRoute[] = [
  {
    path: '/codes',
    nav: { label: 'Codes', icon: KeyRound, order: 20, group: 'content', phone: true },
    element: () => <CodesPage />,
  },
  {
    path: '/codes/new',
    perm: 'codes',
    element: () => <NewCodePage />,
  },
  {
    match: /^\/codes\/new\/([^/]+)$/,
    perm: 'codes',
    element: ([folder]) => <NewCodePage key={folder} folder={folder} />,
  },
  {
    match: /^\/codes\/([^/]+)$/,
    element: ([slug]) => <CodePage slug={slug ?? ''} />,
  },
]

export default routes
