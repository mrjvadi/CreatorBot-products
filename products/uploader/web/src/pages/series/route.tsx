import { Clapperboard } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { SeriesListPage, SeriesPage } from './Series'

const routes: PageRoute[] = [
  {
    path: '/series',
    anyPerm: ['codes', 'users', 'settings'],
    nav: { label: 'Series', icon: Clapperboard, order: 27, group: 'growth', phone: false, hint: 'Sell a series or its episodes' },
    element: () => <SeriesListPage />,
  },
  {
    match: /^\/series\/(\d+)$/,
    anyPerm: ['codes', 'users', 'settings'],
    element: ([id]) => <SeriesPage key={id} id={Number(id)} />,
  },
]

export default routes
