import { Megaphone } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { CampaignEditPage } from './CampaignEdit'
import { CampaignsPage } from './Campaigns'

const routes: PageRoute[] = [
  {
    path: '/campaigns',
    perm: 'banners',
    nav: { label: 'Campaigns', icon: Megaphone, order: 33, phone: false, group: 'banners', hint: 'When and where banners are sent', active: (r) => r === '/campaigns' || r.startsWith('/campaigns/') },
    element: () => <CampaignsPage />,
  },
  { path: '/campaigns/new', perm: 'banners', element: () => <CampaignEditPage id={null} /> },
  { match: /^\/campaigns\/(\d+)$/, perm: 'banners', element: ([id]) => <CampaignEditPage id={Number(id)} /> },
]
export default routes
