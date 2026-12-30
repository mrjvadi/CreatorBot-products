import { BookmarkCheck } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { TemplatesPage } from './Templates'

const route: PageRoute = {
  path: '/templates',
  perm: 'banners',
  nav: { label: 'Templates', icon: BookmarkCheck, order: 35, phone: false, group: 'banners', hint: 'Saved options and timings to reuse' },
  element: () => <TemplatesPage />,
}
export default route
