import { Image } from 'lucide-react'
import type { PageRoute } from '../../routes'
import { BannerEditPage } from './BannerEdit'
import { BannersPage } from './Banners'
import { EditComposePage, NewComposePage } from './compose/ComposePage'
import { SendPage } from './send/SendPage'

const routes: PageRoute[] = [
  {
    path: '/banners',
    perm: 'banners',
    nav: { label: 'Banners', icon: Image, order: 32, phone: false, group: 'banners', hint: 'The posts that go to channels, with their replies', active: (r) => r === '/banners' || r.startsWith('/banners/') },
    element: () => <BannersPage />,
  },
  { match: /^\/banners\/new$/, perm: 'banners', element: () => <NewComposePage /> },
  { match: /^\/banners\/(\d+)\/content$/, perm: 'banners', element: ([id]) => <EditComposePage id={Number(id)} /> },
  { match: /^\/banners\/(\d+)\/send$/, perm: 'banners', element: ([id]) => <SendPage id={Number(id)} /> },
  { match: /^\/banners\/(\d+)$/, perm: 'banners', element: ([id]) => <BannerEditPage id={Number(id)} /> },
]
export default routes
