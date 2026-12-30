import { Layers } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { CategoriesPage } from './Categories'

const route: PageRoute = {
  path: '/categories',
  perm: 'catalog',
  nav: { label: 'Categories', icon: Layers, order: 50, phone: false, group: 'catalog', hint: 'Group products in the shop' },
  element: () => <CategoriesPage />,
}
export default route
