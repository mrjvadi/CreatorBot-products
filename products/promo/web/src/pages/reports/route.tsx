import { BarChart3 } from 'lucide-react'
import { ReportPage, ReportsPage } from '@kit/report'
import { call } from '../../api'
import type { PageRoute } from '../../routes'
import { Archive } from './Archive'

const routes: PageRoute[] = [
  {
    path: '/reports',
    perm: 'stats',
    nav: { label: 'Reports', icon: BarChart3, order: 45, phone: false, hint: 'Each button and banner, by its ID' },
    element: () => (
      <ReportsPage call={call} sub="Each button, campaign, banner and channel has its own report and ID.">
        <Archive />
      </ReportsPage>
    ),
  },
  { match: /^\/reports\/([^/]+)$/, perm: 'stats', element: ([id]) => <ReportPage call={call} id={id ?? ''} /> },
]
export default routes
