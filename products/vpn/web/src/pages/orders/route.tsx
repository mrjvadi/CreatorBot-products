import { ShoppingCart } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { OrdersPage } from './Orders'

const route: PageRoute = {
  path: '/orders',
  perm: 'payments',
  nav: { label: 'Orders', icon: ShoppingCart, order: 40, phone: false, group: 'sales', hint: 'Every purchase and its result' },
  element: () => <OrdersPage />,
}
export default route
