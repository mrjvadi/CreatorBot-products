import { CreditCard } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { PaymentsPage } from './Payments'

const route: PageRoute = {
  path: '/payments',
  perm: 'payments',
  nav: { label: 'Payments', icon: CreditCard, order: 50, phone: true, group: 'sales', hint: 'Receipts waiting for a decision' },
  element: () => <PaymentsPage />,
}
export default route
