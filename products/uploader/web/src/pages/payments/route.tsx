import { CreditCard, Landmark, MessageSquareText } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { PaymentsPage } from './Payments'
import { DepositsRoute, MethodsRoute } from './Shared'

const routes: PageRoute[] = [
  {
    path: '/payments',
    anyPerm: ['users', 'settings', 'codes'],
    nav: { label: 'Payments', icon: CreditCard, order: 55, group: 'growth', phone: false, hint: 'Plans, payments and subscribers' },
    element: () => <PaymentsPage />,
  },
  {
    path: '/payment-methods',
    anyPerm: ['users', 'settings'],
    nav: { label: 'Payment methods', icon: Landmark, order: 56, group: 'growth', phone: false, hint: 'What customers can pay with' },
    element: () => <MethodsRoute />,
  },
  {
    match: /^\/payment-methods\/([a-z0-9_]+)$/,
    anyPerm: ['users', 'settings'],
    element: ([kind]) => <MethodsRoute kind={kind} />,
  },
  {
    path: '/payment-deposits',
    perm: 'deposits',
    anyPerm: ['users', 'settings'],
    nav: { label: 'Bank SMS deposits', icon: MessageSquareText, order: 57, group: 'growth', phone: false, hint: 'Deposits your phone reported' },
    element: () => <DepositsRoute />,
  },
]

export default routes
