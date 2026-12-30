import { MapPin } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { LocationsPage } from './Locations'

const route: PageRoute = {
  path: '/locations',
  perm: 'catalog',
  nav: { label: 'Locations', icon: MapPin, order: 40, phone: false, group: 'catalog', hint: 'What customers choose from' },
  element: () => <LocationsPage />,
}
export default route
