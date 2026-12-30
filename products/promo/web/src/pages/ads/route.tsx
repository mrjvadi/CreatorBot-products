import { Link2 } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { AdEditPage } from './AdEdit'
import { AdsPage } from './Ads'

const routes: PageRoute[] = [
  {
    path: '/ads',
    perm: 'ads',
    nav: { label: 'Buttons', icon: Link2, order: 20, phone: true, hint: 'The join buttons shown on your bots', active: (r) => r === '/ads' || r.startsWith('/ads/') },
    element: () => <AdsPage />,
  },
  { path: '/ads/new', perm: 'ads', element: () => <AdEditPage id={null} /> },
  { match: /^\/ads\/(\d+)$/, perm: 'ads', element: ([id]) => <AdEditPage id={Number(id)} /> },
]
export default routes
