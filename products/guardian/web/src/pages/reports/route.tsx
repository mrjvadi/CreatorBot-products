import { BarChart3 } from 'lucide-react'
import { ReportPage, ReportsPage } from '@kit/report'
import { call } from '../../api'
import type { PageRoute } from '../../routes'

const routes: PageRoute[] = [
  { path: '/reports', perm: 'locks', nav: { label: 'Reports', icon: BarChart3, order: 45, phone: false, hint: 'Who saw a lock, joined and left' }, element: () => <ReportsPage call={call} /> },
  { match: /^\/reports\/([^/]+)$/, perm: 'locks', element: ([id]) => <ReportPage call={call} id={id ?? ''} /> },
]
export default routes
