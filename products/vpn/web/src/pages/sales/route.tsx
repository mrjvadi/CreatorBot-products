import { ShoppingBag } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SalesPage } from './Sales'

const routes: PageRoute[] = [
  {
    path: '/sales',
    anyPerm: ['catalog', 'settings'],
    nav: { label: 'Plans and sales', icon: ShoppingBag, order: 30, phone: true, group: 'sales', hint: 'Plans, discount codes, free trial, referral and payment' },
    element: () => <SalesPage tab="" />,
  },
  { match: /^\/sales\/(\w+)$/, anyPerm: ['catalog', 'settings'], element: ([tab]) => <SalesPage tab={tab ?? ''} /> },
  { path: '/products', perm: 'catalog', element: () => <SalesPage tab="plans" /> },
]
export default routes
