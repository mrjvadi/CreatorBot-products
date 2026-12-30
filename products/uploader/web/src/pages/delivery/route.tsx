import { PackageOpen } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { DeliveryPage } from './Delivery'

const route: PageRoute = {
  path: '/delivery',
  perm: 'settings',
  nav: { label: 'Delivery', icon: PackageOpen, order: 62, group: 'settings', phone: false, hint: 'Signature, defaults, notices, previews' },
  element: () => <DeliveryPage />,
}

export default route
